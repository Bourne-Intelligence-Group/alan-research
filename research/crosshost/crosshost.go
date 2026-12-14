// Package crosshost is the Phase 4I experiment: settling a cross-store send
// whose outcome is unknown, over TCP, through a fault-injecting proxy.
//
// It extends the Phase 4H setup (research/twostore) in three ways:
//
//   - The receiver B answers a third request, "fence": fence-if-absent. B
//     records a refused admission under the sender's key, in the same
//     UNIQUE(domain, transport_id) slot an arriving send would take, so the
//     check and the write are one SQLite transaction. After that, an arriving
//     send under the key is refused, durably. No store format or executor
//     change is needed: a refused admission (reason target_missing) is already
//     retained under its key. Since ALN-84 the server calls Store.FenceInput,
//     which writes that row to the reserved target InputFenceTarget; the
//     first version wrote it here, to the target "fence.tombstone".
//   - The sender A retries a message that was not delivered, under a fresh
//     key, up to a fixed number of attempts. Each attempt carries its attempt
//     number, so a retry is not byte-identical to the attempt it replaces (the
//     Phase 4E fence R4 refuses byte-identical retries).
//   - A settlement driver runs between A's runs, with A's store closed, and
//     applies one policy to each unknown send (see Policy).
//
// Until ALN-83 nothing here could adopt B's admission into A: the research
// executor had no profile that could (Phase 4H answer 3), so under the fence
// policy an unknown send that B admitted stays unknown and the experiment
// counts it as stuck (model F7). PolicyAdopt is the selected design (model
// F8): A's store is on the peer settlement line (format 124), and the driver
// adopts B's answer with Store.AdoptPeerAnswer.
package crosshost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/internal/executor"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

const (
	// Capability is the effect capability A's program requests.
	Capability = "peer"
	// Protocol names the wire format.
	Protocol = "alan-crosshost/v1"
	// Receiver is the subject of B's run.
	Receiver = "receiver"
	// FenceTarget is the subject a fence admission names: the executor's
	// reserved target, which no store can create, so the admission is always
	// refused with reason target_missing.
	FenceTarget = runtime.InputFenceTarget
	// Obligation is the input obligation B's run receives on.
	Obligation = "message"
	maxText    = 100
	maxLine    = 4096
)

// SenderProvision compiles A. For each text, attempt 1 sends {text, attempt:1};
// when its await does not bind a validated admission, attempt 2 sends
// {text, attempt:2}, and so on. The run fails when every attempt of one text
// failed, and succeeds when every text was admitted.
//
// With identical set, every attempt sends {text, attempt:1}: a retry is then
// byte-identical to the attempt it replaces.
func SenderProvision(texts []string, attempts int, identical bool) (runtime.Provision, error) {
	if len(texts) == 0 || attempts < 1 {
		return runtime.Provision{}, errors.New("no texts or attempts")
	}
	var steps []author.Step
	for i, text := range texts {
		steps = append(steps, attempt(i+1, text, 1, attempts, identical)...)
	}
	steps = append(steps, author.Success())
	a, err := author.Compile(author.Definition{
		Name: "crosshost sender",
		Effects: map[string]author.Effect{"deliver": {
			Capability: Capability,
			Input:      schema.Record{"text": {Kind: "string", MaxBytes: maxText}, "attempt": {Kind: "int"}},
			Output:     schema.Record{"admitted": {Kind: "bool"}},
		}},
		Steps: steps,
	})
	if err != nil {
		return runtime.Provision{}, err
	}
	p, err := (author.Application{"sender": {Artifact: a}}).Provision()
	p.UnknownRelease = true
	p.PeerSettlement = true // format 124: release and adoption
	return p, err
}

func attempt(msg int, text string, n, max int, identical bool) []author.Step {
	id := fmt.Sprintf("m%da%d", msg, n)
	retry := []author.Step{author.Failure()}
	if n < max {
		retry = attempt(msg, text, n+1, max, identical)
	}
	wire := int64(n)
	if identical {
		wire = 1
	}
	return []author.Step{
		author.Request(id, "deliver", map[string]author.Expr{"text": author.String(text), "attempt": author.Integer(wire)}, nil),
		author.Await("deliver", id, map[string]string{"admitted": "admitted_" + id, "valid": "valid_" + id, "disposition": "disposition_" + id}),
		author.IfEqual(author.Var("admitted_"+id), author.Boolean(true), nil, retry),
	}
}

// ReceiverProvision compiles B: one run that receives up to slots messages.
// It has more slots than A has texts, so a duplicate delivery is accepted and
// visible instead of being refused as target_closed.
func ReceiverProvision(slots int) (runtime.Provision, error) {
	if slots < 1 {
		return runtime.Provision{}, errors.New("no slots")
	}
	var steps []author.Step
	for i := 1; i <= slots; i++ {
		steps = append(steps, author.Receive("inbox", map[string]string{"text": fmt.Sprint("text", i), "attempt": fmt.Sprint("attempt", i)}))
	}
	steps = append(steps, author.Success())
	a, err := author.Compile(author.Definition{
		Name:  "crosshost receiver",
		Ports: map[string]author.Port{"inbox": {Local: true, Peer: "local", Obligation: Obligation, Receive: schema.Record{"text": {Kind: "string", MaxBytes: maxText}, "attempt": {Kind: "int"}}}},
		Steps: steps,
	})
	if err != nil {
		return runtime.Provision{}, err
	}
	return (author.Application{Receiver: {Artifact: a}}).Provision()
}

// Wire format: one JSON line each way.
type request struct {
	Op          string `json:"op"` // send, lookup or fence
	TransportID string `json:"transport_id"`
	Text        string `json:"text,omitempty"`
	Attempt     int64  `json:"attempt,omitempty"`
}

// State is what B holds under a key.
const (
	Admitted = "admitted" // an accepted admission of A's send
	Refused  = "refused"  // A's send arrived and B refused it (not by a fence)
	Fenced   = "fenced"   // a fence holds the key: no send can be admitted under it
	Absent   = "absent"   // nothing (lookup only; never final)
)

type reply struct {
	Admitted bool   `json:"admitted"`
	State    string `json:"state,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Peer is A's adapter. A dial error is connect_failed (nothing reached B);
// every failure after the connection opened is unknown.
type Peer struct{ Addr string }

func (p Peer) Prepare(r effects.Request) (effects.Prepared, error) {
	text, ok := r.Payload["text"]
	n, ok2 := r.Payload["attempt"]
	if !ok || !ok2 || text.Kind != "string" || n.Kind != "int" {
		return effects.Prepared{}, errors.New("text and attempt required")
	}
	wire, err := json.Marshal(request{Op: "send", TransportID: r.Key, Text: text.Text, Attempt: n.Number})
	if err != nil {
		return effects.Prepared{}, err
	}
	return effects.Prepared{Request: r, Protocol: Protocol, Endpoint: "tcp", MaxResponseBytes: maxLine, Wire: string(wire)}, nil
}

func (p Peer) Execute(ctx context.Context, prepared effects.Prepared) effects.Candidate {
	c := effects.Candidate{ID: prepared.Request.ID, Key: prepared.Request.Key}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", p.Addr)
	if err != nil {
		c.Disposition = "connect_failed"
		return c
	}
	defer conn.Close()
	r, err := exchange(ctx, conn, prepared.Wire)
	switch {
	case err != nil:
		c.Disposition = "unknown"
	case r.Error != "":
		c.Disposition = "unknown"
		c.Response = r.Error
	default:
		c.Disposition = "validated"
		c.Payload = map[string]schema.Value{"admitted": schema.Bool(r.Admitted)}
		c.Response = r.State
	}
	return c
}

func exchange(ctx context.Context, conn net.Conn, wire string) (reply, error) {
	var r reply
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if _, err := io.WriteString(conn, wire+"\n"); err != nil {
		return r, err
	}
	line, err := bufio.NewReaderSize(io.LimitReader(conn, maxLine), maxLine).ReadBytes('\n')
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(line, &r)
}

// Ask sends a lookup or fence request for key and returns B's state.
func Ask(ctx context.Context, addr, op, key string) (string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	wire, _ := json.Marshal(request{Op: op, TransportID: key})
	r, err := exchange(ctx, conn, string(wire))
	if err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", errors.New(r.Error)
	}
	return r.State, nil
}

// FenceMode selects how B implements a fence.
type FenceMode int

const (
	// FenceAdmission is the selected design: the fence is a refused admission
	// under the key, so check and write are one transaction.
	FenceAdmission FenceMode = iota
	// FenceSidecar is a rejected design: B reads its admissions, then writes
	// the fence to a separate file. An arriving send can be admitted between.
	FenceSidecar
)

// Server owns B's store and serves requests. Received is called with every
// send before admission. Hold, when set, runs before a send is admitted or a
// fence is written, and may block; it is how a test schedules a race.
type Server struct {
	Store    *runtime.Store
	Path     string
	Limits   runtime.Limits
	Mode     FenceMode
	Sidecar  string // FenceSidecar: path of the fence file
	Received func(transportID string)
	// Accepted is called after B commits an accepted admission of a send. A
	// test logs it outside the store, so a restore from backup cannot erase
	// the fact that B's run already received the message.
	Accepted func(transportID, text string)
	Hold     func(ctx context.Context, op, transportID string)

	mu sync.Mutex // serializes store access; the sidecar race is between commits
}

// Serve accepts connections until ctx ends or the listener fails.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer conn.Close()
			s.handle(ctx, conn)
		}()
	}
}

func (s *Server) handle(ctx context.Context, conn net.Conn) {
	line, err := bufio.NewReaderSize(io.LimitReader(conn, maxLine), maxLine).ReadBytes('\n')
	if err != nil {
		return
	}
	var q request
	var r reply
	if err = json.Unmarshal(line, &q); err != nil || q.TransportID == "" {
		r.Error = "malformed request"
	} else {
		switch q.Op {
		case "send":
			r, err = s.send(ctx, q)
		case "lookup":
			r.State, err = s.state(ctx, q.TransportID)
		case "fence":
			r.State, err = s.fence(ctx, q.TransportID)
		default:
			r.Error = "unknown op"
		}
	}
	if err != nil {
		r = reply{Error: err.Error()}
	}
	b, _ := json.Marshal(r)
	_, _ = conn.Write(append(b, '\n'))
}

func (s *Server) send(ctx context.Context, q request) (reply, error) {
	if s.Received != nil {
		s.Received(q.TransportID)
	}
	if s.Hold != nil {
		s.Hold(ctx, "send", q.TransportID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Mode == FenceSidecar {
		fenced, err := s.sidecarHas(q.TransportID)
		if err != nil {
			return reply{}, err
		}
		if fenced {
			return reply{State: Fenced}, nil
		}
	}
	before, err := Admissions(ctx, s.Path, s.Limits)
	if err != nil {
		return reply{}, err
	}
	_, redelivery := before[q.TransportID]
	res, err := s.Store.AdmitInput(ctx, runtime.Input{TransportID: q.TransportID, LogicalID: q.TransportID, Target: Receiver, Generation: 1, Obligation: Obligation, Payload: map[string]schema.Value{"text": schema.Text(q.Text), "attempt": schema.Int(q.Attempt)}})
	if errors.Is(err, runtime.ErrConflict) {
		// The key holds a different admission: a fence, or a send whose bytes
		// differ. Report what is there; never admit.
		st, e := s.stateLocked(ctx, q.TransportID)
		if e != nil {
			return reply{}, e
		}
		return reply{State: st}, nil
	}
	if err != nil {
		return reply{}, err
	}
	if _, err = s.Store.Run(ctx, runtime.RunOptions{MaxSteps: 64, MaxDispatch: 64}); err != nil {
		return reply{}, err
	}
	st := Refused
	if res.Accepted {
		st = Admitted
		if s.Accepted != nil && !redelivery {
			s.Accepted(q.TransportID, q.Text)
		}
	}
	return reply{Admitted: res.Accepted, State: st, Reason: res.Reason}, nil
}

func (s *Server) state(ctx context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked(ctx, key)
}

func (s *Server) stateLocked(ctx context.Context, key string) (string, error) {
	rows, err := Admissions(ctx, s.Path, s.Limits)
	if err != nil {
		return "", err
	}
	if a, ok := rows[key]; ok {
		return a.State(), nil
	}
	if s.Mode == FenceSidecar {
		if fenced, err := s.sidecarHas(key); err != nil || fenced {
			return Fenced, err
		}
	}
	return Absent, nil
}

// fence is fence-if-absent. It returns admitted, refused or fenced, and never
// absent: after it returns, B's answer for the key can no longer change.
func (s *Server) fence(ctx context.Context, key string) (string, error) {
	if s.Mode == FenceSidecar {
		st, err := s.state(ctx, key)
		if err != nil || st != Absent {
			return st, err
		}
		// The rejected design: the absence read above and the write below are
		// separate commits.
		if s.Hold != nil {
			s.Hold(ctx, "fence", key)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return Fenced, s.sidecarAdd(key)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.Store.FenceInput(ctx, key)
	if err != nil {
		return "", err
	}
	return f.State, nil
}

func (s *Server) sidecarHas(key string) (bool, error) {
	b, err := os.ReadFile(s.Sidecar)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var keys []string
	if err = json.Unmarshal(b, &keys); err != nil {
		return false, err
	}
	for _, k := range keys {
		if k == key {
			return true, nil
		}
	}
	return false, nil
}

func (s *Server) sidecarAdd(key string) error {
	var keys []string
	if b, err := os.ReadFile(s.Sidecar); err == nil {
		if err = json.Unmarshal(b, &keys); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(append(keys, key))
	return os.WriteFile(s.Sidecar, b, 0o600)
}

// Admission is one input admission B retains, read-only.
type Admission struct {
	Key, Target, Text string
	Attempt           int64
	Accepted          bool
	Reason            string
}

// State maps an admission to what B reports for its key.
func (a Admission) State() string {
	switch {
	case a.Target == FenceTarget:
		return Fenced
	case a.Accepted:
		return Admitted
	default:
		return Refused
	}
}

// Admissions reads B's input admissions by key through runtime.Inspect.
func Admissions(ctx context.Context, path string, l runtime.Limits) (map[string]Admission, error) {
	in, err := runtime.Inspect(ctx, path, l)
	if err != nil {
		return nil, err
	}
	out := map[string]Admission{}
	for _, row := range in.Tables["admissions"] {
		if fmt.Sprint(row["domain"]) != "input" {
			continue
		}
		var d struct {
			Target  string
			Payload map[string]schema.Value
		}
		var r struct {
			Accepted bool
			Reason   string
		}
		if err = decodeRow(row["descriptor"], &d); err != nil {
			return nil, err
		}
		if err = decodeRow(row["result"], &r); err != nil {
			return nil, err
		}
		key := fmt.Sprint(row["transport_id"])
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("two input admissions under %s", key)
		}
		out[key] = Admission{Key: key, Target: d.Target, Text: d.Payload["text"].Text, Attempt: d.Payload["attempt"].Number, Accepted: r.Accepted, Reason: r.Reason}
	}
	return out, nil
}

// Send is one of A's peer sends as A's store records it.
type Send struct {
	Intent, Key string
	Text        string
	Attempt     int64
	// Recorded is true when A holds a result for the attempt.
	Recorded    bool
	Disposition string
	Admitted    bool
	// Released is true when an operator released the unknown await (4E).
	Released bool
	// Adopted is B's answer when A adopted it (ALN-83), or "".
	Adopted string
}

// Sends lists A's authorized peer attempts, read-only.
func Sends(ctx context.Context, path string, l runtime.Limits) ([]Send, error) {
	in, err := runtime.Inspect(ctx, path, l)
	if err != nil {
		return nil, err
	}
	results := map[string]runtime.AdapterResult{}
	for _, row := range in.Tables["adapter_results"] {
		var r runtime.AdapterResult
		if err = decodeRow(row["descriptor"], &r); err != nil {
			return nil, err
		}
		results[fmt.Sprint(row["intent_id"])] = r
	}
	released := map[string]bool{}
	for _, row := range in.Tables["unknown_releases"] {
		released[fmt.Sprint(row["intent_id"])] = true
	}
	adopted := map[string]string{}
	for _, st := range in.PeerAdoptions {
		adopted[st.Adoption.Basis.Operation] = st.Adoption.Evidence.Answer
	}
	var sends []Send
	for _, row := range in.Tables["adapter_attempts"] {
		var a runtime.AdapterAttempt
		if err = decodeRow(row["descriptor"], &a); err != nil {
			return nil, err
		}
		if a.Intent.Target != Capability || !a.Allowed {
			continue
		}
		id := fmt.Sprint(row["intent_id"])
		r, ok := results[id]
		s := Send{Intent: id, Key: executor.ExternalKey(in.Namespace, id), Text: a.Prepared.Request.Payload["text"].Text, Attempt: a.Prepared.Request.Payload["attempt"].Number, Recorded: ok, Disposition: r.Disposition, Released: released[id], Adopted: adopted[id]}
		if ok {
			s.Admitted = r.Values["admitted"].Flag
		}
		if s.Adopted == Admitted {
			s.Admitted = true
		}
		sends = append(sends, s)
	}
	sort.Slice(sends, func(i, j int) bool { return sends[i].Intent < sends[j].Intent })
	return sends, nil
}

func decodeRow(v any, out any) error {
	switch b := v.(type) {
	case []byte:
		return json.Unmarshal(b, out)
	case string:
		return json.Unmarshal([]byte(b), out)
	default:
		return fmt.Errorf("descriptor has type %T", v)
	}
}

// Policy is the settlement driver's rule for an unknown send.
type Policy string

const (
	// PolicyNone leaves every unknown send unknown (the ordinary profile).
	PolicyNone Policy = "none"
	// PolicyRelease releases every unknown send (4E) so A retries. Rejected:
	// the original may still arrive (model F2).
	PolicyRelease Policy = "release"
	// PolicyLookup asks B read-only and releases on absent. Rejected: absence
	// is not final (model F3).
	PolicyLookup Policy = "lookup"
	// PolicyFence asks B to fence-if-absent and releases on fenced. Admitted
	// stays unknown, because a release cannot carry it (model F7).
	PolicyFence Policy = "fence"
	// PolicyAdopt asks B to fence-if-absent and adopts B's answer as the
	// result of the original attempt (selected design, model F8; ALN-83).
	PolicyAdopt Policy = "adopt"
)

// Claim is what the driver concluded about one unknown send.
type Claim struct {
	Send
	AtPeer string // B's answer: admitted, refused, fenced, absent, or "" when not asked
	// NotApplied is true when the driver acted on the send as not applied
	// (released it so that A retries) on the strength of B's answer.
	NotApplied bool
	Released   bool
	// Adopted is true when the driver adopted B's answer (PolicyAdopt).
	Adopted bool
}

// Settle applies policy to A's unknown sends. A's store must not be owned by
// anyone else; Settle opens it, which starts a new owner epoch, so every gate
// from an earlier run is settled in the 4E sense (R1).
func Settle(ctx context.Context, senderPath string, l runtime.Limits, policy Policy, addr string) ([]Claim, error) {
	if policy == PolicyNone {
		return nil, nil
	}
	sends, err := Sends(ctx, senderPath, l)
	if err != nil {
		return nil, err
	}
	a, err := runtime.Open(ctx, senderPath, l)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	var claims []Claim
	for _, s := range sends {
		if s.Recorded || s.Released || s.Adopted != "" {
			continue
		}
		c := Claim{Send: s}
		switch policy {
		case PolicyRelease:
			c.NotApplied = true // the naive policy acts as if the send did not happen
		case PolicyLookup, PolicyFence, PolicyAdopt:
			op := "lookup"
			if policy != PolicyLookup {
				op = "fence"
			}
			qctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
			c.AtPeer, err = Ask(qctx, addr, op, s.Key)
			cancel()
			if err != nil {
				// The query itself was lost. Nothing is concluded this round.
				c.AtPeer = ""
				claims = append(claims, c)
				continue
			}
			// Refused is as stable as fenced: B retains the refusal under the
			// key, so the send can never be admitted later.
			c.NotApplied = c.AtPeer == Absent || c.AtPeer == Fenced || c.AtPeer == Refused
		}
		if policy == PolicyAdopt {
			// B's answer is final; adopt it as the original attempt's result.
			ev := runtime.PeerEvidence{Key: s.Key, Answer: c.AtPeer, Receipt: "crosshost fence answer"}
			if c.AtPeer == Admitted {
				ev.Payload = map[string]schema.Value{"admitted": schema.Bool(true)}
			}
			basis, err := a.UnknownBasis(ctx, s.Intent)
			if err != nil {
				return claims, err
			}
			if _, err = a.AdoptPeerAnswer(ctx, basis, ev); err != nil {
				return claims, err
			}
			c.Adopted = true
			claims = append(claims, c)
			continue
		}
		if c.NotApplied {
			basis, err := a.UnknownBasis(ctx, s.Intent)
			if err != nil {
				return claims, err
			}
			if _, err = a.ReleaseUnknown(ctx, basis, "phase4i "+string(policy)+": "+c.AtPeer); err != nil {
				return claims, err
			}
			c.Released = true
		}
		claims = append(claims, c)
	}
	return claims, nil
}
