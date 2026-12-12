// Package twostore is the Phase 4H experiment: two ALAN stores on one host,
// with every message between them carried as an ordinary effect.
//
// The sender A is an ordinary store whose program asks capability "peer" to
// deliver texts. The peer adapter writes one request to the receiver's socket.
// The receiver B is a separate process that owns a second store and admits each
// request with Store.AdmitInput, using A's external key as the transport
// identity. Nothing here changes either store's format or semantics.
//
// Reconcile is deliberately read-only. It classifies A's unknown sends by
// asking B whether it holds an admission under the send's key, and writes
// nothing to A. Phase 4H records why: A has no profile that can adopt B's
// admission, and absence at B is not a settled fact unless B fences the key.
package twostore

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/internal/boundary"
	"github.com/JakeFAU/alan-research/internal/executor"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

const (
	// Capability is the effect capability the sender's program requests.
	Capability = "peer"
	// Protocol names the wire format of one peer request.
	Protocol = "alan-twostore/v1"
	// Receiver is the subject of B's single run.
	Receiver = "receiver"
	// Obligation is the input obligation B's run receives on.
	Obligation = "message"
	// AdmitBoundary is the receiver's boundary around its admission commit.
	AdmitBoundary = "peer.admit"
	maxText       = 100
	maxLine       = 4096
)

// SenderProvision compiles A: one Request and Await per text, in order. Each
// Await binds the result's validity, disposition and "admitted" flag. The run
// succeeds only when every send returned a validated admission.
func SenderProvision(texts []string) (runtime.Provision, error) {
	if len(texts) == 0 {
		return runtime.Provision{}, errors.New("no texts")
	}
	steps := []author.Step{}
	for i, text := range texts {
		n := fmt.Sprint(i + 1)
		steps = append(steps,
			author.Request("send"+n, "deliver", map[string]author.Expr{"text": author.String(text)}, nil),
			author.Await("deliver", "send"+n, map[string]string{"admitted": "admitted" + n, "valid": "valid" + n, "disposition": "disposition" + n}),
			author.IfEqual(author.Var("admitted"+n), author.Boolean(true), nil, []author.Step{author.Failure()}),
		)
	}
	steps = append(steps, author.Success())
	a, err := author.Compile(author.Definition{
		Name: "twostore sender",
		Effects: map[string]author.Effect{"deliver": {
			Capability: Capability,
			Input:      schema.Record{"text": {Kind: "string", MaxBytes: maxText}},
			Output:     schema.Record{"admitted": {Kind: "bool"}},
		}},
		Steps: steps,
	})
	if err != nil {
		return runtime.Provision{}, err
	}
	return (author.Application{"sender": {Artifact: a}}).Provision()
}

// ReceiverProvision compiles B: one run that receives n messages and succeeds.
func ReceiverProvision(n int) (runtime.Provision, error) {
	if n < 1 {
		return runtime.Provision{}, errors.New("no messages")
	}
	steps := []author.Step{}
	for i := 1; i <= n; i++ {
		steps = append(steps, author.Receive("inbox", map[string]string{"text": fmt.Sprint("text", i)}))
	}
	steps = append(steps, author.Success())
	a, err := author.Compile(author.Definition{
		Name:  "twostore receiver",
		Ports: map[string]author.Port{"inbox": {Local: true, Peer: "local", Obligation: Obligation, Receive: schema.Record{"text": {Kind: "string", MaxBytes: maxText}}}},
		Steps: steps,
	})
	if err != nil {
		return runtime.Provision{}, err
	}
	return (author.Application{Receiver: {Artifact: a}}).Provision()
}

// request is one line on the wire. Op "send" asks B to admit; op "lookup"
// asks whether B holds an admission under TransportID and changes nothing.
type request struct {
	Op          string `json:"op"`
	TransportID string `json:"transport_id"`
	Text        string `json:"text,omitempty"`
}
type reply struct {
	Admitted bool   `json:"admitted"`
	Present  bool   `json:"present"`
	Reason   string `json:"reason,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Peer is A's adapter. It reports connect_failed only when the dial never
// connected, so nothing reached B. Every failure after the connection opened,
// including a timeout while B holds the request, is unknown.
type Peer struct{ Socket string }

func (p Peer) Prepare(r effects.Request) (effects.Prepared, error) {
	text, ok := r.Payload["text"]
	if !ok || text.Kind != "string" {
		return effects.Prepared{}, errors.New("text required")
	}
	wire, err := json.Marshal(request{Op: "send", TransportID: r.Key, Text: text.Text})
	if err != nil {
		return effects.Prepared{}, err
	}
	return effects.Prepared{Request: r, Protocol: Protocol, Endpoint: "unix", MaxResponseBytes: maxLine, Wire: string(wire)}, nil
}

func (p Peer) Execute(ctx context.Context, prepared effects.Prepared) effects.Candidate {
	c := effects.Candidate{ID: prepared.Request.ID, Key: prepared.Request.Key}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", p.Socket)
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
		c.Response = r.Reason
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

// Lookup asks B, over its socket, whether it holds an admission under key.
func Lookup(ctx context.Context, socket, key string) (bool, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	wire, _ := json.Marshal(request{Op: "lookup", TransportID: key})
	r, err := exchange(ctx, conn, string(wire))
	if err != nil {
		return false, err
	}
	if r.Error != "" {
		return false, errors.New(r.Error)
	}
	return r.Present, nil
}

// Server owns B's store and serves peer requests one at a time. Received, when
// set, is called with every send request before admission, so a test can count
// what A transmitted. Hold, when set, runs before admission and may block.
type Server struct {
	Store    *runtime.Store
	Path     string
	Limits   runtime.Limits
	Received func(transportID string)
	Hold     func(ctx context.Context, transportID string)

	mu sync.Mutex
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
	} else if q.Op == "lookup" {
		r.Present, err = s.present(ctx, q.TransportID)
	} else if q.Op == "send" {
		r, err = s.admit(ctx, q)
	} else {
		r.Error = "unknown op"
	}
	if err != nil {
		r = reply{Error: err.Error()}
	}
	b, _ := json.Marshal(r)
	_, _ = conn.Write(append(b, '\n'))
}

func (s *Server) admit(ctx context.Context, q request) (reply, error) {
	if s.Received != nil {
		s.Received(q.TransportID)
	}
	if s.Hold != nil {
		s.Hold(ctx, q.TransportID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	event := boundary.Event{Boundary: AdmitBoundary, Phase: "pre-commit", Subject: Receiver, Intent: q.TransportID}
	if err := boundary.Reached(ctx, event); err != nil {
		return reply{}, err
	}
	res, err := s.Store.AdmitInput(ctx, runtime.Input{TransportID: q.TransportID, LogicalID: q.TransportID, Target: Receiver, Generation: 1, Obligation: Obligation, Payload: map[string]schema.Value{"text": schema.Text(q.Text)}})
	if err != nil {
		return reply{}, err
	}
	event.Phase = "post-commit"
	if err = boundary.Reached(ctx, event); err != nil {
		return reply{}, err
	}
	if _, err = s.Store.Run(ctx, runtime.RunOptions{MaxSteps: 64, MaxDispatch: 64}); err != nil {
		return reply{}, err
	}
	return reply{Admitted: res.Accepted, Reason: res.Reason}, nil
}

func (s *Server) present(ctx context.Context, key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := AdmittedKeys(ctx, s.Path, s.Limits)
	return keys[key] > 0, err
}

// AdmittedKeys reads B's input admissions by transport identity, read-only.
// The store's UNIQUE(domain, transport_id) means each count is 0 or 1; the
// count is returned anyway so a checker can see a violation, not assume none.
func AdmittedKeys(ctx context.Context, path string, l runtime.Limits) (map[string]int, error) {
	in, err := runtime.Inspect(ctx, path, l)
	if err != nil {
		return nil, err
	}
	keys := map[string]int{}
	for _, row := range in.Tables["admissions"] {
		if fmt.Sprint(row["domain"]) == "input" {
			keys[fmt.Sprint(row["transport_id"])]++
		}
	}
	return keys, nil
}

// Send is one of A's peer sends as A's store records it.
type Send struct {
	Intent, Key string
	// Recorded is true when A holds a result for the attempt.
	Recorded bool
	// Disposition is the recorded disposition, or "" when none is recorded.
	Disposition string
}

// Sends lists A's authorized peer attempts in intent order, read-only.
func Sends(ctx context.Context, path string, l runtime.Limits) ([]Send, error) {
	in, err := runtime.Inspect(ctx, path, l)
	if err != nil {
		return nil, err
	}
	results := map[string]string{}
	for _, row := range in.Tables["adapter_results"] {
		var r runtime.AdapterResult
		if err = decodeRow(row["descriptor"], &r); err != nil {
			return nil, err
		}
		results[fmt.Sprint(row["intent_id"])] = r.Disposition
	}
	sends := []Send{}
	for _, row := range in.Tables["adapter_attempts"] {
		var a runtime.AdapterAttempt
		if err = decodeRow(row["descriptor"], &a); err != nil {
			return nil, err
		}
		if a.Intent.Target != Capability || !a.Allowed {
			continue
		}
		id := fmt.Sprint(row["intent_id"])
		d, ok := results[id]
		sends = append(sends, Send{Intent: id, Key: executor.ExternalKey(in.Namespace, id), Recorded: ok, Disposition: d})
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

// Classification is the reconciler's reading of one unknown send.
type Classification struct {
	Send
	// AtPeer is "admitted" or "absent": what B held when it was asked.
	AtPeer string
}

// Reconcile classifies A's unrecorded sends by asking B. It writes nothing to
// A. "admitted" is stable, because B never deletes an admission. "absent" is
// only a reading at one instant: a request still in transit or held by B can
// be admitted later (Phase 4H, witness W4), so it does not settle the send.
func Reconcile(ctx context.Context, senderPath string, l runtime.Limits, lookup func(context.Context, string) (bool, error)) ([]Classification, error) {
	sends, err := Sends(ctx, senderPath, l)
	if err != nil {
		return nil, err
	}
	out := []Classification{}
	for _, s := range sends {
		if s.Recorded {
			continue
		}
		present, err := lookup(ctx, s.Key)
		if err != nil {
			return nil, err
		}
		c := Classification{Send: s, AtPeer: "absent"}
		if present {
			c.AtPeer = "admitted"
		}
		out = append(out, c)
	}
	return out, nil
}
