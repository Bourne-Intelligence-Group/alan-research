// Package programevolution is an independent bounded model of moving an open
// run from one retained program version to another (Phase 5A).
//
// The model does not import the executor. It has its own small program
// language, its own message admission, its own effect ledger and its own
// account of replay, so that a wrong assumption about what an upgrade must
// preserve shows up here as a counterexample instead of being inherited from
// the implementation. It explores every interleaving of run steps, peer
// steps, message admission, effect dispatch and settlement, crashes, and the
// upgrade events of a scenario. It checks the invariants listed in
// docs/foundational/phase5a/01-invariants.md.
//
// Several upgrade policies are evaluated in one exploration. Every path
// carries the set of policies under which it is possible: all of them until
// an upgrade, and afterwards only the policies whose guard admitted that
// upgrade in the state where it happened. A violation reached on a path is
// charged to every policy in the path's set.
//
// Bounded exploration is evidence about the scenarios explored. It is not a
// proof.
package programevolution

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Op is an instruction of the model language.
type Op uint8

const (
	// Recv waits for the oldest admitted message on Port and consumes it,
	// declaring Type as its schema. Port 1 carries requests, which create a
	// reply obligation. Port 2 carries one-way notices. Port 0 carries
	// replies.
	Recv Op = iota + 1
	// Reply answers the oldest owed request with a reply of Type.
	Reply
	// Send sends a request (port 1) or a notice (port 2) of Type to the peer.
	Send
	// Req commits external effect Eff, whose result schema is Type.
	Req
	// Await receives the result of effect Eff, declaring Type as its schema.
	Await
	// Fail ends the run failed.
	Fail
	// AwaitTerm waits until the peer's current generation is closed.
	AwaitTerm
	// Retry starts a new generation of the peer if the peer failed.
	Retry
	// If reads the result value of effect Eff and, when it is 1, skips the
	// next Skip instructions. Only the static residual-protocol check
	// (slice.go, I130 check 2) interprets it; the explorer does not.
	If
)

// Instr is one instruction.
type Instr struct {
	Op              Op
	Port, Type, Eff uint8
	Skip            uint8 // If only
}

func (in Instr) String() string {
	switch in.Op {
	case Recv:
		return fmt.Sprintf("recv(p%d,t%d)", in.Port, in.Type)
	case Reply:
		return fmt.Sprintf("reply(t%d)", in.Type)
	case Send:
		return fmt.Sprintf("send(p%d,t%d)", in.Port, in.Type)
	case Req:
		return fmt.Sprintf("req(e%d,t%d)", in.Eff, in.Type)
	case Await:
		return fmt.Sprintf("await(e%d,t%d)", in.Eff, in.Type)
	case Fail:
		return "fail"
	case AwaitTerm:
		return "awaitterm"
	case Retry:
		return "retry"
	case If:
		return fmt.Sprintf("if(e%d,+%d)", in.Eff, in.Skip)
	}
	return "end"
}

// Program is a retained, content-addressed program version.
type Program []Instr

// ID is the program's content address.
func (p Program) ID() string {
	h := sha256.Sum256([]byte(p.String()))
	return hex.EncodeToString(h[:6])
}

func (p Program) String() string {
	parts := make([]string, len(p))
	for i, in := range p {
		parts[i] = in.String()
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// Admits reports whether the program declares a receive for (port, type).
// It mirrors the author admission rule: a message is admitted only if the
// receiving run's program declares a port with that schema.
func (p Program) Admits(port, typ uint8) bool {
	for _, in := range p {
		if in.Op == Recv && in.Port == port && in.Type == typ {
			return true
		}
	}
	return false
}

// Xform is the data part of a migration.
type Xform uint8

const (
	// Keep carries the data value unchanged. It is deterministic.
	Keep Xform = iota
	// HostInput derives the new data value from a host value (the commit
	// count), as a migration that reads a clock or a random source does.
	HostInput
	// Derive is the production design's derived transition
	// (04-production-design.md §2): no state is carried. The destination's
	// owed replies and data are recomputed by re-executing the destination
	// over the run's recorded past (the consumed messages, in order). Effect
	// records belong to the store, not the run's state, so they stay.
	Derive
)

// Migration is a retained migration descriptor from one version to the next.
// Each scenario's migration is defined at exactly one source position, so a
// scenario family enumerates every single-point upgrade.
type Migration struct {
	// From is the source PC at which the migration is defined.
	From uint8
	// To is the destination PC.
	To uint8
	// Carry carries the run's owed replies. In ALAN a reply obligation is
	// data (the request's source subject and generation in variables), so a
	// migration that rebuilds state from the destination's declared
	// variables and omits them drops the obligation while producing a
	// structurally valid state.
	Carry bool
	// Xform is the data transform.
	Xform Xform
}

func (m Migration) String() string {
	return fmt.Sprintf("pc%d->pc%d carry=%v xform=%d", m.From, m.To, m.Carry, m.Xform)
}

// Target is one run's part of an upgrade step: move run Run from version
// From to version To with migration Mig.
type Target struct {
	Run      int
	From, To uint8
	Mig      Migration
}

// Step is a set of targets applied in one commit. A scenario's steps are
// applied in order, each when its guard holds for all of its targets.
type Step []Target

// Phase says how an upgrade is recorded.
type Phase uint8

const (
	// Atomic validates and applies the transition in one commit.
	Atomic Phase = iota
	// TwoPhase records an upgrade request in one commit, validated then,
	// and applies it in a later commit without validating again. The run
	// may step in between.
	TwoPhase
	// NonAtomic switches the version in one commit and transforms the state
	// in a later one.
	NonAtomic
)

// Guard is the part of a policy that decides when an upgrade is admitted.
type Guard struct {
	Name string
	// Any admits an upgrade in any state of an open run.
	Any bool
	// AtRecv requires the current instruction to be a Recv.
	AtRecv bool
	// NoOpenEffects requires no committed, in-flight or unknown effect
	// (the hypothesis under test).
	NoOpenEffects bool
	// NoUnconsumed requires every known result to be consumed.
	NoUnconsumed bool
	// Inbox requires every admitted, unconsumed message to be admissible
	// under the destination version.
	Inbox bool
	// Interface requires the destination version and the peer's current
	// version to admit each other's messages.
	Interface bool
	// Carry requires a migration that carries owed replies when any are owed.
	Carry bool
	// Align requires the destination position to be reachable in the
	// destination program with the same observable trace as the run's
	// current generation: the multiset of instructions the run executed
	// equals the destination program's prefix before the destination PC.
	Align bool
	// Residual requires the destination's remaining protocol with the peer
	// to equal the source's: the receives, replies and sends from the
	// destination PC on, in order, equal those from the source PC on.
	// Schema compatibility (Interface) says each message is understood;
	// Residual says each one the peer still expects is still produced and
	// each one the run will wait for is still coming.
	Residual bool
	// Deterministic refuses a HostInput migration unless its input is
	// retained (Mode.RetainHost).
	Deterministic bool
	// Derived admits only a Derive migration whose destination re-executes
	// the run's recorded past exactly: the destination's first k
	// instructions equal, in order, the k instructions the run executed in
	// its current generation, and the destination PC is k. Other guards
	// refuse Derive migrations, so the Phase 5A family is unchanged.
	Derived bool
}

// protocol is the projection of a program suffix onto peer-visible
// instructions.
func protocol(p Program, from int) string {
	var parts []string
	for _, in := range p[min(from, len(p)):] {
		if in.Op == Recv || in.Op == Reply || in.Op == Send {
			parts = append(parts, in.String())
		}
	}
	return strings.Join(parts, ",")
}

// Mode is the part of a policy that is shared by every guard of a scenario,
// because it changes the recorded history rather than which upgrades are
// admitted.
type Mode struct {
	// Phase is how the transition is recorded.
	Phase Phase
	// RetainHost retains a migration's host input in the transition record.
	RetainHost bool
	// RetryCurrent starts a retried generation on the subject's latest
	// version. Otherwise retry starts from the root program, as the
	// executor does today (lifecycle.go reads the root's program_id).
	RetryCurrent bool
	// Versioned replay attributes each step and admission to the version in
	// force when it was committed. Otherwise replay uses one program per
	// run, as the executor does today (runs.program_id).
	Versioned bool
}

// Subject is a run's program versions. Versions[0] is the root program. A
// subject with no versions is absent.
type Subject struct {
	Name     string
	Versions []Program
}

// Scenario is one model instance.
type Scenario struct {
	Name       string
	Subjects   [2]Subject
	Steps      []Step
	Guards     []Guard
	Mode       Mode
	MaxCrashes uint8
}

// Effect states.
const (
	effNone uint8 = iota
	effCommitted
	effInflight
	effKnown
	effUnknown
)

// Run statuses.
const (
	statusOpen uint8 = iota
	statusDone
	statusFailed
)

const nEff = 3 // effect names 1 and 2

type msg struct {
	ID, From, Port, Type, Under uint8
	Req                         bool
}

type owed struct{ To, Msg uint8 }

type eff struct {
	St, Type uint8
	Consumed bool
}

type traceStep struct {
	Ver, PC uint8
	// Got and Msg record the message a Recv consumed, as the executor's
	// history row records its selected observation.
	Got bool
	Msg msg
}

type run struct {
	Ver, Gen, PC, St uint8
	Inbox            []msg
	Owed             []owed
	Eff              [nEff]eff
	Trace            []traceStep
	Data             uint8
	Half             bool // NonAtomic: version switched, state not migrated
	HalfFrom         uint8
}

type admission struct {
	Msg, Target, Under, Port, Type uint8
}

type state struct {
	Runs       [2]run
	Applied    uint8 // upgrade steps applied
	Requested  bool  // TwoPhase: current step requested, not applied
	Crashes    uint8
	Clock      uint8 // commit count: a host value that no record retains
	NextMsg    uint8
	Admissions []admission
	Latest     [2]uint8 // each subject's latest version
}

func (r *run) clone() run {
	c := *r
	c.Inbox = append([]msg(nil), r.Inbox...)
	c.Owed = append([]owed(nil), r.Owed...)
	c.Trace = append([]traceStep(nil), r.Trace...)
	return c
}

func (s *state) clone() *state {
	c := *s
	c.Runs[0] = s.Runs[0].clone()
	c.Runs[1] = s.Runs[1].clone()
	c.Admissions = append([]admission(nil), s.Admissions...)
	return &c
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func (s *state) key(mask uint32) string {
	b := make([]byte, 0, 96)
	for i := range s.Runs {
		r := &s.Runs[i]
		b = append(b, r.Ver, r.Gen, r.PC, r.St, r.Data, boolByte(r.Half), r.HalfFrom, byte(len(r.Inbox)))
		for _, m := range r.Inbox {
			b = append(b, m.ID, m.From, m.Port, m.Type, m.Under, boolByte(m.Req))
		}
		b = append(b, byte(len(r.Owed)))
		for _, o := range r.Owed {
			b = append(b, o.To, o.Msg)
		}
		for _, e := range r.Eff {
			b = append(b, e.St, e.Type, boolByte(e.Consumed))
		}
		b = append(b, byte(len(r.Trace)))
		for _, t := range r.Trace {
			b = append(b, t.Ver, t.PC, boolByte(t.Got), t.Msg.ID, t.Msg.From, boolByte(t.Msg.Req))
		}
	}
	b = append(b, s.Applied, boolByte(s.Requested), s.Crashes, s.Clock%2, s.NextMsg, s.Latest[0], s.Latest[1], byte(len(s.Admissions)))
	for _, a := range s.Admissions {
		b = append(b, a.Msg, a.Target, a.Under, a.Port, a.Type)
	}
	b = append(b, byte(mask), byte(mask>>8), byte(mask>>16), byte(mask>>24))
	return string(b)
}

// Violation kinds. Each names an invariant of 01-invariants.md.
const (
	VDuplicateEffect   = "duplicate_logical_effect"  // INV-E1
	VReinterpret       = "result_schema_changed"     // INV-E3
	VOrphanResult      = "orphaned_result"           // INV-O3
	VAwaitAbsent       = "awaits_absent_effect"      // INV-E4
	VSchemaConfusion   = "message_schema_changed"    // INV-M2
	VStrandedMessage   = "stranded_message"          // INV-O1
	VDroppedReply      = "dropped_reply_obligation"  // INV-O2
	VReplyWithoutOwed  = "reply_without_request"     // INV-O2
	VSchemaRefused     = "protocol_refusal"          // INV-M3
	VHalfState         = "step_on_unmigrated_state"  // INV-C2
	VStaleValidation   = "applied_on_stale_check"    // INV-C1
	VVersionRegression = "retry_reverts_version"     // INV-V2
	VReplayNondet      = "replay_cannot_reproduce"   // INV-R2
	VReplayMisattrib   = "replay_misattributes_step" // INV-R1
	VReplayAdmission   = "replay_rejects_admission"  // INV-R3
	// Diagnostics of the derived-transition check (I130). They are charged
	// to a Derived guard when it admits an upgrade and the claim it rests on
	// fails in that state.
	VDeriveNotAligned  = "derive_not_aligned"         // §4.2: derivation implies (A)
	VDeriveObligations = "derive_obligation_mismatch" // §4.3: recomputed obligations equal O(σ)
)

// Finding is one violation with the shortest event path found to it.
type Finding struct {
	Kind string
	Path []string
}

// Result is the outcome of exploring one scenario.
type Result struct {
	// Findings holds, for each guard index, the violations charged to it.
	Findings []map[string]Finding
	// States is the number of (state, policy set) pairs visited.
	States int
	// Upgrades counts, for each guard index, the upgrade transitions it
	// admitted. A guard that never admits an upgrade is vacuously safe.
	Upgrades []int
	// Truncated reports that the state limit was reached.
	Truncated bool
}

type explorer struct {
	sc    *Scenario
	seen  map[string]bool
	res   Result
	path  []string
	limit int
	all   uint32
}

func (x *explorer) prog(r *run, idx int) Program {
	return x.sc.Subjects[idx].Versions[r.Ver]
}

func (x *explorer) report(kind string, mask uint32) {
	for g := range x.sc.Guards {
		if mask&(1<<g) == 0 {
			continue
		}
		if f, ok := x.res.Findings[g][kind]; ok && len(f.Path) <= len(x.path) {
			continue
		}
		x.res.Findings[g][kind] = Finding{Kind: kind, Path: append([]string(nil), x.path...)}
	}
}

// Explore runs the bounded search. limit bounds the visited states (0 means
// no bound).
func Explore(sc *Scenario, limit int) Result {
	if len(sc.Guards) > 32 {
		panic("at most 32 guards")
	}
	x := &explorer{sc: sc, seen: map[string]bool{}, limit: limit}
	x.all = uint32(1)<<len(sc.Guards) - 1
	x.res.Findings = make([]map[string]Finding, len(sc.Guards))
	for i := range x.res.Findings {
		x.res.Findings[i] = map[string]Finding{}
	}
	x.res.Upgrades = make([]int, len(sc.Guards))
	s := &state{NextMsg: 1}
	for i := range s.Runs {
		s.Runs[i].Gen = 1
		if len(sc.Subjects[i].Versions) == 0 {
			s.Runs[i].St = statusDone
		}
	}
	x.dfs(s, x.all)
	return x.res
}

type move struct {
	label string
	mask  uint32 // the path's policy set after the move
	apply func(*state) []string
}

func (x *explorer) dfs(s *state, mask uint32) {
	if x.limit > 0 && len(x.seen) >= x.limit {
		x.res.Truncated = true
		return
	}
	k := s.key(mask)
	if x.seen[k] {
		return
	}
	x.seen[k] = true
	x.res.States++
	moves := x.moves(s, mask)
	if len(moves) == 0 {
		for _, v := range x.quiescent(s) {
			x.report(v, mask)
		}
		return
	}
	for _, m := range moves {
		n := s.clone()
		n.Clock++
		x.path = append(x.path, m.label)
		for _, v := range m.apply(n) {
			x.report(v, m.mask)
		}
		x.dfs(n, m.mask)
		x.path = x.path[:len(x.path)-1]
	}
}

func (x *explorer) name(i int) string { return x.sc.Subjects[i].Name }

func (x *explorer) moves(s *state, mask uint32) []move {
	var out []move
	inflight := false
	for i := 0; i < 2; i++ {
		i := i
		r := &s.Runs[i]
		for e := uint8(1); e < nEff; e++ {
			e := e
			switch r.Eff[e].St {
			case effCommitted:
				out = append(out, move{fmt.Sprintf("%s.dispatch(e%d)", x.name(i), e), mask, func(n *state) []string {
					n.Runs[i].Eff[e].St = effInflight
					return nil
				}})
			case effInflight:
				inflight = true
				out = append(out, move{fmt.Sprintf("%s.settle(e%d)", x.name(i), e), mask, func(n *state) []string {
					n.Runs[i].Eff[e].St = effKnown
					return nil
				}})
			}
		}
		if r.St != statusOpen {
			continue
		}
		if x.enabled(s, i) {
			out = append(out, move{fmt.Sprintf("%s.v%d.step(%s)", x.name(i), r.Ver+1, x.current(s, i)), mask, func(n *state) []string { return x.step(n, i) }})
		}
	}
	// A crash loses only volatile state: every commit before it is durable.
	// What it changes is that an in-flight attempt has no result and never
	// will, so its outcome is unknown.
	if inflight && s.Crashes < x.sc.MaxCrashes {
		out = append(out, move{"crash", mask, func(n *state) []string {
			n.Crashes++
			for i := range n.Runs {
				for e := range n.Runs[i].Eff {
					if n.Runs[i].Eff[e].St == effInflight {
						n.Runs[i].Eff[e].St = effUnknown
					}
				}
			}
			return nil
		}})
	}
	return append(out, x.upgradeMoves(s, mask)...)
}

func (x *explorer) current(s *state, i int) string {
	r := &s.Runs[i]
	p := x.prog(r, i)
	if int(r.PC) >= len(p) {
		return "end"
	}
	return p[r.PC].String()
}

func (x *explorer) enabled(s *state, i int) bool {
	r := &s.Runs[i]
	p := x.prog(r, i)
	if int(r.PC) >= len(p) {
		return true // the implicit terminal step
	}
	in := p[r.PC]
	switch in.Op {
	case Recv:
		for _, m := range r.Inbox {
			if m.Port == in.Port {
				return true
			}
		}
		return false
	case Await:
		// A result is an observation, consumed once.
		return r.Eff[in.Eff].St == effKnown && !r.Eff[in.Eff].Consumed
	case AwaitTerm:
		return s.Runs[1-i].St != statusOpen
	}
	return true
}

func (x *explorer) deliver(s *state, from, to int, port, typ uint8, req bool) []string {
	t := &s.Runs[to]
	if t.St != statusOpen || len(x.sc.Subjects[to].Versions) == 0 {
		return nil // target_closed: a known refusal, as without upgrades
	}
	if !x.prog(t, to).Admits(port, typ) {
		return []string{VSchemaRefused}
	}
	id := s.NextMsg
	s.NextMsg++
	t.Inbox = append(t.Inbox, msg{ID: id, From: uint8(from), Port: port, Type: typ, Under: t.Ver, Req: req})
	s.Admissions = append(s.Admissions, admission{Msg: id, Target: uint8(to), Under: t.Ver, Port: port, Type: typ})
	return nil
}

func (x *explorer) step(s *state, i int) []string {
	r := &s.Runs[i]
	var vs []string
	if r.Half {
		vs = append(vs, VHalfState)
	}
	p := x.prog(r, i)
	r.Trace = append(r.Trace, traceStep{Ver: r.Ver, PC: r.PC})
	if int(r.PC) >= len(p) {
		r.St = statusDone
		return vs
	}
	in := p[r.PC]
	switch in.Op {
	case Recv:
		for j, m := range r.Inbox {
			if m.Port != in.Port {
				continue
			}
			r.Inbox = append(r.Inbox[:j:j], r.Inbox[j+1:]...)
			r.Trace[len(r.Trace)-1].Got = true
			r.Trace[len(r.Trace)-1].Msg = m
			if m.Type != in.Type {
				vs = append(vs, VSchemaConfusion)
			}
			if m.Req {
				r.Owed = append(r.Owed, owed{To: m.From, Msg: m.ID})
			}
			r.Data++
			break
		}
	case Reply:
		if len(r.Owed) == 0 {
			vs = append(vs, VReplyWithoutOwed)
			break
		}
		o := r.Owed[0]
		r.Owed = r.Owed[1:]
		vs = append(vs, x.deliver(s, i, int(o.To), 0, in.Type, false)...)
	case Send:
		vs = append(vs, x.deliver(s, i, 1-i, in.Port, in.Type, in.Port == 1)...)
	case Req:
		if r.Eff[in.Eff].St != effNone {
			// A new intent for a logical effect this generation already
			// requested. The store sees a fresh intent, not a resend, so
			// no existing check refuses it.
			vs = append(vs, VDuplicateEffect)
			break
		}
		r.Eff[in.Eff] = eff{St: effCommitted, Type: in.Type}
	case Await:
		e := &r.Eff[in.Eff]
		if e.Type != in.Type {
			// The executor validates an adapter result against the
			// current program's declaration of the effect. Under another
			// schema the result is ineligible and the run stays blocked;
			// either way the result is not the one the request expected.
			vs = append(vs, VReinterpret)
		}
		e.Consumed = true
	case Fail:
		r.St = statusFailed
		return vs
	case AwaitTerm:
	case Retry:
		t := &s.Runs[1-i]
		if t.St == statusFailed {
			ver := uint8(0)
			if x.sc.Mode.RetryCurrent {
				ver = s.Latest[1-i]
			}
			if ver < s.Latest[1-i] {
				vs = append(vs, VVersionRegression)
			}
			*t = run{Ver: ver, Gen: t.Gen + 1}
		}
	}
	r.PC++
	return vs
}

func (x *explorer) blockedOnUnknown(s *state, i int) bool {
	r := &s.Runs[i]
	if r.St != statusOpen || len(x.sc.Subjects[i].Versions) == 0 {
		return false
	}
	p := x.prog(r, i)
	return int(r.PC) < len(p) && p[r.PC].Op == Await && r.Eff[p[r.PC].Eff].St == effUnknown
}

// quiescent checks the obligations left when nothing can move.
func (x *explorer) quiescent(s *state) []string {
	set := map[string]bool{}
	// A run blocked on an unknown outcome stays open honestly, and so may a
	// peer waiting on it. That is the existing guarantee, not an upgrade
	// effect, so liveness obligations are not charged in that case.
	honest := x.blockedOnUnknown(s, 0) || x.blockedOnUnknown(s, 1)
	for i := range s.Runs {
		r := &s.Runs[i]
		if len(x.sc.Subjects[i].Versions) == 0 {
			continue
		}
		if r.St == statusOpen {
			p := x.prog(r, i)
			if int(r.PC) < len(p) && p[r.PC].Op == Await {
				if e := r.Eff[p[r.PC].Eff]; e.St == effNone || e.St == effKnown && e.Consumed {
					set[VAwaitAbsent] = true
				}
			}
		}
		for _, e := range r.Eff {
			if e.St == effKnown && !e.Consumed {
				set[VOrphanResult] = true
			}
		}
		if honest {
			continue
		}
		if len(r.Inbox) > 0 {
			set[VStrandedMessage] = true
		}
		if len(r.Owed) > 0 {
			set[VDroppedReply] = true
		}
		if r.St == statusOpen {
			p := x.prog(r, i)
			if int(r.PC) < len(p) && p[r.PC].Op == Recv && p[r.PC].Port == 0 {
				set[VDroppedReply] = true // waits forever for a reply
			}
		}
	}
	if !x.sc.Mode.Versioned && s.Applied > 0 {
		for _, v := range x.singleProgramReplay(s) {
			set[v] = true
		}
	}
	var vs []string
	for v := range set {
		vs = append(vs, v)
	}
	sort.Strings(vs)
	return vs
}

// singleProgramReplay replays as the current representation would: with the
// run's one program (its final version) for every step and admission.
func (x *explorer) singleProgramReplay(s *state) []string {
	var vs []string
	for i := range s.Runs {
		r := &s.Runs[i]
		if len(x.sc.Subjects[i].Versions) == 0 {
			continue
		}
		// Replay attributes every step to the one program. Where the
		// versions differ at a step it reports a valid history as corrupt;
		// where they agree it accepts the history and attributes the step
		// to a version that did not execute it. Both lose the identity of
		// the program that ran.
		for _, t := range r.Trace {
			if t.Ver != r.Ver {
				vs = append(vs, VReplayMisattrib)
				break
			}
		}
	}
	for _, a := range s.Admissions {
		r := &s.Runs[a.Target]
		if a.Under != r.Ver && !x.prog(r, int(a.Target)).Admits(a.Port, a.Type) {
			vs = append(vs, VReplayAdmission)
			break
		}
	}
	return vs
}

func prefixSummary(p Program, n int) string {
	parts := make([]string, 0, n)
	for _, in := range p[:n] {
		parts = append(parts, in.String())
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (x *explorer) traceSummary(r *run, idx int) string {
	var parts []string
	for _, t := range r.Trace {
		p := x.sc.Subjects[idx].Versions[t.Ver]
		if int(t.PC) < len(p) {
			parts = append(parts, p[t.PC].String())
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// admitted reports whether guard g admits target t in state s.
func (x *explorer) admitted(s *state, g Guard, t Target) bool {
	r := &s.Runs[t.Run]
	if r.St != statusOpen || r.Ver != t.From || r.Half || r.PC != t.Mig.From {
		return false
	}
	if g.Any {
		return true
	}
	src := x.sc.Subjects[t.Run].Versions[t.From]
	dst := x.sc.Subjects[t.Run].Versions[t.To]
	if (t.Mig.Xform == Derive) != g.Derived {
		return false
	}
	if g.Derived && !x.derivable(r, t.Run, dst, int(t.Mig.To)) {
		return false
	}
	if g.AtRecv && (int(r.PC) >= len(src) || src[r.PC].Op != Recv) {
		return false
	}
	for _, e := range r.Eff {
		if g.NoOpenEffects && (e.St == effCommitted || e.St == effInflight || e.St == effUnknown) {
			return false
		}
		if g.NoUnconsumed && e.St == effKnown && !e.Consumed {
			return false
		}
	}
	if g.Inbox {
		for _, m := range r.Inbox {
			if !dst.Admits(m.Port, m.Type) {
				return false
			}
		}
	}
	if g.Interface {
		peer := 1 - t.Run
		if len(x.sc.Subjects[peer].Versions) > 0 {
			pp := x.sc.Subjects[peer].Versions[s.Runs[peer].Ver]
			for _, in := range pp {
				if in.Op == Send && !dst.Admits(in.Port, in.Type) {
					return false
				}
			}
			for _, in := range dst {
				if in.Op == Reply && !pp.Admits(0, in.Type) || in.Op == Send && !pp.Admits(in.Port, in.Type) {
					return false
				}
			}
		}
	}
	if g.Carry && !t.Mig.Carry && len(r.Owed) > 0 {
		return false
	}
	if g.Align && (int(t.Mig.To) > len(dst) || prefixSummary(dst, int(t.Mig.To)) != x.traceSummary(r, t.Run)) {
		return false
	}
	if g.Residual && protocol(dst, int(t.Mig.To)) != protocol(src, int(r.PC)) {
		return false
	}
	if g.Deterministic && !x.sc.Mode.RetainHost && t.Mig.Xform == HostInput {
		return false
	}
	return true
}

func (x *explorer) passMask(s *state, step Step) uint32 {
	var m uint32
	for gi, g := range x.sc.Guards {
		ok := true
		for _, t := range step {
			ok = ok && x.admitted(s, g, t)
		}
		if ok {
			m |= 1 << gi
			if g.Derived {
				x.checkDerived(s, step, uint32(1)<<gi)
			}
		}
	}
	return m
}

// past is the sequence of instructions the run executed in its current
// generation, each under the version that executed it.
func (x *explorer) past(r *run, idx int) []Instr {
	var out []Instr
	for _, t := range r.Trace {
		p := x.sc.Subjects[idx].Versions[t.Ver]
		if int(t.PC) < len(p) {
			out = append(out, p[t.PC])
		}
	}
	return out
}

// derivable reports whether dst, re-executed over the run's recorded past,
// reproduces it exactly and stops at to.
func (x *explorer) derivable(r *run, idx int, dst Program, to int) bool {
	past := x.past(r, idx)
	if to != len(past) || to > len(dst) {
		return false
	}
	for k, in := range past {
		if dst[k] != in {
			return false
		}
	}
	return true
}

// derivedOwed recomputes the owed replies by re-executing dst's first to
// instructions over the recorded consumed messages. It reads only the
// trace, never r.Owed.
func derivedOwed(r *run, dst Program, to int) []owed {
	var out []owed
	k := 0
	for _, t := range r.Trace {
		if k >= to {
			break
		}
		switch in := dst[k]; in.Op {
		case Recv:
			if t.Got && t.Msg.Req {
				out = append(out, owed{To: t.Msg.From, Msg: t.Msg.ID})
			}
		case Reply:
			if len(out) > 0 {
				out = out[1:]
			}
		}
		k++
	}
	return out
}

// checkDerived tests the two claims a derived transition rests on, in the
// state where a Derived guard admitted the step: that the derivation gives
// alignment (A) as Phase 5A's guard defines it, and that the obligations it
// recomputes are exactly the run's obligations O(σ) (carriage, §4.3).
func (x *explorer) checkDerived(s *state, step Step, bit uint32) {
	for _, t := range step {
		r := &s.Runs[t.Run]
		dst := x.sc.Subjects[t.Run].Versions[t.To]
		to := int(t.Mig.To)
		if prefixSummary(dst, to) != x.traceSummary(r, t.Run) {
			x.report(VDeriveNotAligned, bit)
		}
		got := derivedOwed(r, dst, to)
		same := len(got) == len(r.Owed)
		for i := 0; same && i < len(got); i++ {
			same = got[i] == r.Owed[i]
		}
		if !same {
			x.report(VDeriveObligations, bit)
		}
	}
}

// migrate applies the state part of a transition.
func (x *explorer) migrate(s *state, t Target) []string {
	r := &s.Runs[t.Run]
	var vs []string
	from := r.PC
	if r.Half {
		from = r.HalfFrom
	}
	r.PC = t.Mig.To
	dropped := t.Mig.Xform != Derive && !t.Mig.Carry && len(r.Owed) > 0
	if dropped {
		r.Owed = nil
	}
	if t.Mig.Xform == Derive {
		// Nothing is carried: the state is what the destination computes
		// from the recorded past.
		dst := x.sc.Subjects[t.Run].Versions[t.To]
		r.Owed = derivedOwed(r, dst, int(t.Mig.To))
		r.Data = 0
		for _, in := range dst[:min(int(t.Mig.To), len(dst))] {
			if in.Op == Recv {
				r.Data++
			}
		}
	}
	if t.Mig.Xform == HostInput {
		r.Data += s.Clock % 2
		if !x.sc.Mode.RetainHost {
			// Replay recomputes the transition from retained data. The
			// host value is not retained, so replay at a commit count of
			// the other parity yields another state.
			vs = append(vs, VReplayNondet)
		}
	}
	if !x.sc.Mode.Versioned && (from != t.Mig.To || dropped || t.Mig.Xform != Keep) {
		// Without a transition record, Replay explains the next row as an
		// ordinary step of one program, and this successor is not one.
		vs = append(vs, VReplayMisattrib)
	}
	r.Half = false
	if t.To > s.Latest[t.Run] {
		s.Latest[t.Run] = t.To
	}
	return vs
}

func (x *explorer) upgradeMoves(s *state, mask uint32) []move {
	if int(s.Applied) >= len(x.sc.Steps) {
		return nil
	}
	step := x.sc.Steps[s.Applied]
	label := fmt.Sprintf("upgrade#%d", s.Applied+1)
	finish := func(n *state) {
		n.Applied++
		n.Requested = false
	}
	switch x.sc.Mode.Phase {
	case Atomic:
		pass := x.passMask(s, step) & mask
		if pass == 0 {
			return nil
		}
		x.count(pass)
		return []move{{label, pass, func(n *state) []string {
			var vs []string
			for _, t := range step {
				n.Runs[t.Run].Ver = t.To
				vs = append(vs, x.migrate(n, t)...)
			}
			finish(n)
			return vs
		}}}
	case TwoPhase:
		if !s.Requested {
			pass := x.passMask(s, step) & mask
			if pass == 0 {
				return nil
			}
			return []move{{label + ".request", pass, func(n *state) []string { n.Requested = true; return nil }}}
		}
		valid := x.passMask(s, step) & mask
		x.count(mask)
		return []move{{label + ".apply", mask, func(n *state) []string {
			var vs []string
			if valid != mask {
				vs = append(vs, VStaleValidation)
			}
			for _, t := range step {
				r := &n.Runs[t.Run]
				if r.St != statusOpen {
					continue // the request lapses with the run
				}
				r.Ver = t.To
				vs = append(vs, x.migrate(n, t)...)
			}
			finish(n)
			return vs
		}}}
	case NonAtomic:
		half := false
		for _, t := range step {
			half = half || s.Runs[t.Run].Half
		}
		if !half {
			pass := x.passMask(s, step) & mask
			if pass == 0 {
				return nil
			}
			x.count(pass)
			return []move{{label + ".switch", pass, func(n *state) []string {
				for _, t := range step {
					n.Runs[t.Run].Ver = t.To
					n.Runs[t.Run].Half = true
					n.Runs[t.Run].HalfFrom = n.Runs[t.Run].PC
				}
				return nil
			}}}
		}
		return []move{{label + ".transform", mask, func(n *state) []string {
			var vs []string
			for _, t := range step {
				if n.Runs[t.Run].St != statusOpen {
					n.Runs[t.Run].Half = false
					continue
				}
				vs = append(vs, x.migrate(n, t)...)
			}
			finish(n)
			return vs
		}}}
	}
	return nil
}

func (x *explorer) count(mask uint32) {
	for g := range x.sc.Guards {
		if mask&(1<<g) != 0 {
			x.res.Upgrades[g]++
		}
	}
}
