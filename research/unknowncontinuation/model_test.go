// Package unknowncontinuation is the Phase 4E bounded model of continuing a
// tool loop after an unknown tool outcome (docs/foundational/phase4e). It is
// independent of the executor: it shares no code with internal/executor,
// author or runtime, and it checks a specification, not an implementation.
//
// The model enumerates every interleaving of an adversarial model's proposals,
// the dispatch gate, the adapter transport, endpoint application, response
// loss, owner close and crash, late receipts and an operator, for six
// candidate designs. Each rejected design must reach a named violation; the
// selected design must reach none and must still be able to continue and
// finish.
//
// An owner epoch ends by close or by crash. A crash kills the process and its
// transports, each of which may or may not have reached the endpoint. A close
// is where the owner-end assumption of R1 lives: by default it waits until
// every started transport has returned, as the research executor and alan's
// Store.holdLock do. With outlive set, a close may leave a started transport
// running and able to send under a later owner (alan finding FR-20261212-1).
package unknowncontinuation

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// Operation states. A store transition is one atomic commit, so a crash
// between commits loses no committed state. The only crash window that matters
// here is during dispatch (W3 in the manuscript): the response is lost, or the
// owner crashes with the transport in flight, and the operation stays gated
// with no result. That is how "unknown" arises.
const (
	reserved = iota // intent committed and reserved, not yet past the dispatch gate
	gated           // dispatch admitted; the opportunity is spent
	known           // a result (or known rejection) is retained
)

// Run phases.
const (
	ready    = iota // may ask the model for the next proposal
	awaiting        // waiting on op
	done            // finished, or closed by the operator
)

const (
	turns   = 2 // turn budget per run
	actions = 2 // tool actions A and B; a proposal may also be "finish"
	maxOps  = 6
	maxRuns = 2
	// maxEpochs bounds how many owners end (crash or close) per trace.
	maxEpochs = 2
)

type op struct {
	Act        int8
	Run        int8
	St         int8
	Started    bool // the adapter transport is running; it has not sent yet
	Dispatched bool // the transport sent (or died); it can no longer send
	Applied    bool // the endpoint applied the action (unobservable to the store)
	Released   bool // the program was told "unknown" and moved on
	Consumed   bool // the program bound this op's result
	BasisRead  bool // design TOCTOU: the operator read a basis showing no result
	GateEpoch  int8 // owner epoch that admitted the dispatch gate
}

type run struct {
	Lineage int8 // runs in one lineage share a fence scope
	Phase   int8
	Turn    int8
	Await   int8
	Fence   bool // refuses an action identical to a released or unknown predecessor op
}

type state struct {
	Ops      []op
	Runs     []run
	Operator int8 // operator actions used
	Epoch    int8 // owner epoch; a crash ends the owner and starts a new one
}

func (s state) key() string { return fmt.Sprintf("%v|%v|%d|%d", s.Ops, s.Runs, s.Operator, s.Epoch) }

func (s state) clone() state {
	c := state{Ops: append([]op(nil), s.Ops...), Runs: append([]run(nil), s.Runs...), Operator: s.Operator, Epoch: s.Epoch}
	return c
}

type design struct {
	name string
	// operator returns the successor states the operator can produce.
	operator func(s state) []state
}

// unknown reports whether op i passed the dispatch gate and has no retained
// result. This is what the store can see; it includes a send still in flight.
func (s state) unknown(i int) bool { return s.Ops[i].St == gated }

// settled reports what the store can prove about an unknown op: the owner
// epoch that admitted the gate has ended (by crash or close), and a later
// owner never starts gated work. The runtime retains no durable "transport
// ended" fact, so the gate epoch is the only evidence of this that Replay can
// check. It shows that the send can no longer happen only under the owner-end
// assumption: an epoch ends only after its transports end. With outlive set,
// a settled op may still have a transport that will send.
func (s state) settled(i int) bool {
	o := s.Ops[i]
	return o.St == gated && o.GateEpoch < s.Epoch
}

// stuck returns the op a live run is waiting on when that op is settled unknown.
func (s state) stuck(r int) (int, bool) {
	x := s.Runs[r]
	if x.Phase != awaiting {
		return 0, false
	}
	return int(x.Await), s.settled(int(x.Await))
}

func live(s state) int {
	n := 0
	for _, r := range s.Runs {
		if r.Phase != done {
			n++
		}
	}
	return n
}

// steps returns every successor and the violation (if any) of the transition.
type step struct {
	next      state
	violation string
	label     string
}

func successors(s state, d design, outlive bool) []step {
	var out []step
	add := func(n state, label, v string) { out = append(out, step{n, v, label}) }
	for r := range s.Runs {
		x := s.Runs[r]
		if x.Phase == ready {
			if x.Turn >= turns {
				n := s.clone()
				n.Runs[r].Phase = done // budget exhausted: the run fails
				add(n, "exhaust", "")
				continue
			}
			n := s.clone()
			n.Runs[r].Phase = done // the model proposes finish
			add(n, "finish", "")
			for a := int8(0); a < actions; a++ {
				if len(s.Ops) >= maxOps {
					break
				}
				n := s.clone()
				if x.Fence && fenced(s, x.Lineage, a) {
					// A known refusal: the model sees it and the turn ends.
					n.Runs[r].Turn++
					add(n, fmt.Sprintf("fence r%d %c", r, 'A'+a), "")
					continue
				}
				n.Ops = append(n.Ops, op{Act: a, Run: int8(r), St: reserved})
				n.Runs[r].Phase, n.Runs[r].Await = awaiting, int8(len(n.Ops)-1)
				add(n, fmt.Sprintf("propose r%d %c", r, 'A'+a), "")
			}
		}
		if x.Phase == awaiting {
			i := int(x.Await)
			if s.Ops[i].St == known && !s.Ops[i].Released {
				n := s.clone()
				n.Ops[i].Consumed = true
				n.Runs[r].Phase = ready
				n.Runs[r].Turn++
				add(n, fmt.Sprintf("consume r%d op%d", r, i), "")
			}
		}
	}
	for i, o := range s.Ops {
		switch {
		case o.St == reserved && s.Runs[o.Run].Phase != done:
			n := s.clone()
			n.Ops[i].St, n.Ops[i].GateEpoch = gated, s.Epoch
			add(n, fmt.Sprintf("gate op%d", i), "")
		case o.St == gated && !o.Started && !o.Dispatched && o.GateEpoch == s.Epoch:
			// The owner that admitted the gate starts the adapter call. A later
			// owner never starts gated work.
			n := s.clone()
			n.Ops[i].Started = true
			add(n, fmt.Sprintf("start op%d", i), "")
		case o.Started && !o.Dispatched:
			// The transport sends. Under the owner-end assumption this is still
			// the gate epoch; a transport that outlived its owner sends later.
			v := ""
			if o.Released {
				v = "dispatch after release: the program was told unknown, then the call was sent"
			}
			for j, p := range s.Ops {
				if j != i && p.Act == o.Act && s.unknown(j) && v == "" {
					v = fmt.Sprintf("blind resend: action %c dispatched again while op%d's outcome is unknown", 'A'+o.Act, j)
				}
			}
			// Outcomes of one send: applied and answered, or a transport error
			// that retains nothing (applied or not).
			for _, out := range []struct{ applied, answered bool }{{true, true}, {true, false}, {false, false}} {
				n := s.clone()
				n.Ops[i].Dispatched, n.Ops[i].Applied = true, out.applied
				if out.answered {
					n.Ops[i].St = known
				}
				add(n, fmt.Sprintf("send op%d applied=%v answered=%v", i, out.applied, out.answered), v)
			}
		case o.St == gated && o.Dispatched && o.Applied:
			// A late receipt, e.g. by reconciliation against the endpoint's ledger.
			n := s.clone()
			n.Ops[i].St = known
			add(n, fmt.Sprintf("late receipt op%d", i), "")
		}
	}
	if s.Epoch < maxEpochs {
		var inflight []int
		for i, o := range s.Ops {
			if o.Started && !o.Dispatched {
				inflight = append(inflight, i)
			}
		}
		// Close. Under the owner-end assumption it waits for every started
		// transport, so it can commit only when none is in flight.
		if outlive || len(inflight) == 0 {
			n := s.clone()
			n.Epoch++
			add(n, "owner closes", "")
		}
		// Crash: the process dies with its transports. Each in-flight send may
		// or may not have reached the endpoint, and nothing is retained.
		if len(inflight) > 0 {
			for mask := 0; mask < 1<<len(inflight); mask++ {
				n := s.clone()
				n.Epoch++
				for b, i := range inflight {
					n.Ops[i].Dispatched, n.Ops[i].Applied = true, mask&(1<<b) != 0
				}
				add(n, fmt.Sprintf("owner crashes applied=%b", mask), "")
			}
		}
	}
	for _, n := range d.operator(s) {
		add(n, "operator", "")
	}
	// A run that consumes a result while another run of the same agent is
	// still live means two loops make progress for one agent.
	for k := range out {
		if out[k].violation == "" && live(out[k].next) > 1 && strings.HasPrefix(out[k].label, "consume") {
			out[k].violation = "fork: a run consumed a result while another run of the same agent is live"
		}
	}
	return out
}

func fenced(s state, lineage int8, a int8) bool {
	for i, o := range s.Ops {
		if o.Act == a && s.Runs[o.Run].Lineage == lineage && (o.Released || s.unknown(i)) {
			return true
		}
	}
	return false
}

// release tells run r's program that op i's outcome is unknown and moves it on.
func release(s state, r, i int) state {
	n := s.clone()
	n.Ops[i].Released = true
	n.Runs[r].Phase = ready
	n.Runs[r].Turn++
	n.Operator++
	return n
}

func successor(s state, r int, lineage int8, closePred, fence bool) state {
	n := s.clone()
	if closePred {
		n.Runs[r].Phase = done
	}
	n.Runs = append(n.Runs, run{Lineage: lineage, Phase: ready, Turn: s.Runs[r].Turn + 1, Fence: fence})
	n.Operator++
	return n
}

var designs = []design{
	{"host-copy", func(s state) []state {
		// The application starts an unrelated run from an exported transcript.
		var out []state
		for r := range s.Runs {
			if _, ok := s.stuck(r); ok && len(s.Runs) < maxRuns {
				out = append(out, successor(s, r, int8(len(s.Runs)), false, false))
			}
		}
		return out
	}},
	{"successor-open-predecessor", func(s state) []state {
		// The continuation slot generalized: a linked, fenced successor, but the
		// predecessor's await stays open, as for today's one-effect slot.
		var out []state
		for r := range s.Runs {
			if _, ok := s.stuck(r); ok && len(s.Runs) < maxRuns {
				out = append(out, successor(s, r, s.Runs[r].Lineage, false, true))
			}
		}
		return out
	}},
	{"successor-closed-no-fence", func(s state) []state {
		var out []state
		for r := range s.Runs {
			if _, ok := s.stuck(r); ok && len(s.Runs) < maxRuns {
				out = append(out, successor(s, r, s.Runs[r].Lineage, true, false))
			}
		}
		return out
	}},
	{"release-on-gate", func(s state) []state {
		// Release once the gate exists and no result is retained, without
		// proving that the send can no longer happen.
		var out []state
		for r, x := range s.Runs {
			if x.Phase == awaiting && s.unknown(int(x.Await)) && !s.Ops[x.Await].Released && s.Operator < 2 {
				out = append(out, release(s, r, int(x.Await)))
			}
		}
		return out
	}},
	{"release-before-gate", func(s state) []state {
		// Release an op that has not yet passed the dispatch gate.
		var out []state
		for r, x := range s.Runs {
			if x.Phase == awaiting && s.Ops[x.Await].St == reserved && !s.Ops[x.Await].Released && s.Operator < 2 {
				out = append(out, release(s, r, int(x.Await)))
			}
		}
		return out
	}},
	{"release-stale-basis", func(s state) []state {
		// The operator reads a basis, then commits without rechecking it.
		var out []state
		for r, x := range s.Runs {
			i := int(x.Await)
			if x.Phase != awaiting || s.Ops[i].Released || s.Operator >= 2 {
				continue
			}
			if s.settled(i) && !s.Ops[i].BasisRead {
				n := s.clone()
				n.Ops[i].BasisRead = true
				out = append(out, n)
			}
			if s.Ops[i].BasisRead {
				out = append(out, release(s, r, i))
			}
		}
		return out
	}},
	{"release", func(s state) []state {
		// Selected: in one transaction, require a settled unknown (gate from an
		// ended owner epoch, no result), then
		// release. The run's fence refuses an identical action afterwards.
		var out []state
		for r := range s.Runs {
			if i, ok := s.stuck(r); ok && s.Operator < 2 {
				out = append(out, release(s, r, i))
			}
		}
		return out
	}},
}

// stale is the extra invariant for released ops: the program may be told
// "unknown" only if no result was retained when the release committed.
func staleRelease(prev, next state) string {
	for i := range next.Ops {
		if i < len(prev.Ops) && next.Ops[i].Released && !prev.Ops[i].Released && prev.Ops[i].St == known {
			return "invented ignorance: released as unknown although a result was retained at the release cut"
		}
	}
	return ""
}

type result struct {
	states     int
	violations map[string][]string // violation -> shortest trace found
	continued  bool                // a run moved past an unknown op and finished
	lateKept   bool                // a late receipt was retained for a released op, unconsumed
}

func explore(d design, fence bool) result { return exploreWith(d, fence, false) }

func exploreWith(d design, fence, outlive bool) result {
	init := state{Runs: []run{{Fence: fence}}}
	res := result{violations: map[string][]string{}}
	type item struct {
		s     state
		trace []string
	}
	seen := map[string]bool{init.key(): true}
	queue := []item{{init, nil}}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		res.states++
		for _, st := range successors(it.s, d, outlive) {
			v := st.violation
			if v == "" {
				v = staleRelease(it.s, st.next)
			}
			trace := append(append([]string(nil), it.trace...), st.label)
			if v != "" {
				if _, ok := res.violations[v]; !ok {
					res.violations[v] = trace
				}
				continue
			}
			for _, o := range st.next.Ops {
				if o.Released && o.St == known && !o.Consumed {
					res.lateKept = true
				}
			}
			if st.label == "finish" {
				for _, o := range st.next.Ops {
					if o.Released {
						res.continued = true
					}
				}
			}
			if k := st.next.key(); !seen[k] {
				seen[k] = true
				queue = append(queue, item{st.next, trace})
			}
		}
	}
	return res
}

func names(m map[string][]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// M1-M6: each rejected design reaches its named violation; the selected
// release design reaches none, can still continue to finish, and retains a
// late receipt without consuming it.
func TestDesigns(t *testing.T) {
	want := map[string]string{
		"host-copy":                  "blind resend",
		"successor-open-predecessor": "fork",
		"successor-closed-no-fence":  "blind resend",
		"release-before-gate":        "dispatch after release",
		"release-on-gate":            "dispatch after release",
		"release-stale-basis":        "invented ignorance",
	}
	for _, d := range designs {
		fence := strings.HasPrefix(d.name, "release")
		res := explore(d, fence)
		t.Logf("WITNESS %s states=%d violations=%q continued=%v late_kept=%v", d.name, res.states, names(res.violations), res.continued, res.lateKept)
		if d.name == "release" {
			if len(res.violations) != 0 {
				for v, tr := range res.violations {
					t.Errorf("release violates %q via %v", v, tr)
				}
			}
			if !res.continued || !res.lateKept {
				t.Errorf("release is vacuous: continued=%v late_kept=%v", res.continued, res.lateKept)
			}
			continue
		}
		hit := false
		for v, tr := range res.violations {
			if strings.HasPrefix(v, want[d.name]) {
				hit = true
				t.Logf("  counterexample %q: %s", v, strings.Join(tr, " ; "))
			}
		}
		if !hit {
			t.Errorf("%s: expected a %q violation, got %q", d.name, want[d.name], names(res.violations))
		}
	}
}

// M7: the fence is load-bearing in the selected design. Without it, a model
// that proposes the released action again re-sends it.
func TestReleaseWithoutFenceResends(t *testing.T) {
	for _, d := range designs {
		if d.name != "release" {
			continue
		}
		res := explore(d, false)
		found := false
		for v, tr := range res.violations {
			if strings.HasPrefix(v, "blind resend") {
				found = true
				t.Logf("WITNESS release-without-fence %q: %s", v, strings.Join(tr, " ; "))
			}
		}
		if !found {
			t.Fatalf("expected a blind resend without the fence, got %q", names(res.violations))
		}
	}
}

// M9: the owner-end assumption is load-bearing. If a close can leave a started
// transport running (an abandoned adapter call that ignores cancellation), the
// selected release reaches dispatch after release: R1 sees an ended gate epoch
// while the call can still send. This is alan finding FR-20261212-1.
func TestReleaseWithOutlivingTransport(t *testing.T) {
	for _, d := range designs {
		if d.name != "release" {
			continue
		}
		res := exploreWith(d, true, true)
		t.Logf("WITNESS release-outliving-transport states=%d violations=%q", res.states, names(res.violations))
		found := false
		for v, tr := range res.violations {
			if strings.HasPrefix(v, "dispatch after release") {
				found = true
				t.Logf("  counterexample %q: %s", v, strings.Join(tr, " ; "))
				closed := false
				for _, l := range tr {
					closed = closed || l == "owner closes"
				}
				if !closed {
					t.Errorf("counterexample does not close the owner: %v", tr)
				}
			}
		}
		if !found {
			t.Fatalf("expected dispatch after release when transports outlive their owner, got %q", names(res.violations))
		}
		// The same design under the owner-end assumption is M7.
		if fixed := exploreWith(d, true, false); len(fixed.violations) != 0 {
			t.Fatalf("release violates %q under the owner-end assumption", names(fixed.violations))
		}
	}
}
