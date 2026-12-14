package settlement

import (
	"fmt"
	"strings"
	"testing"
)

// Question 3: the assumption ledger. Each row drops one assumption of the
// selected Phase 4I design (or adds one fault) and states what must happen:
// a named safety violation, loss of settlement (stuck states) with safety
// intact, or nothing.

type want struct {
	violation string // prefix of the required violation, or ""
	stuck     bool   // stuck states required (true) or forbidden (false)
	anyStuck  bool   // the row is about one violation class only; stuck states are not judged
}

type row struct {
	d    Design
	want want
}

var ledger = []row{
	{Design{ID: "P0", Name: "selected: atomic fence-if-absent + adoption"}, want{}},
	{Design{ID: "P1", Name: "selected under the F9 attacks (eager query, outliving transport, stale replies)", Eager: true, Outlive: true, Stale: true}, want{}},
	{Design{ID: "W1", Name: "fence read and write in two commits", NonAtomic: true}, want{violation: "S2"}},
	{Design{ID: "W2", Name: "no key deduplication at B", NoDedup: true}, want{violation: "S1"}},
	{Design{ID: "W3", Name: "read-only lookup (unstable answer)", Lookup: true}, want{violation: "S2"}},
	{Design{ID: "W4", Name: "B replies before its write is durable", ReplyBeforeCommit: true}, want{violation: "S"}},
	{Design{ID: "W5", Name: "B may answer untruthfully once", Liar: true}, want{violation: "S2"}},
	{Design{ID: "W6", Name: "B may be restored from backup, undetected", Rollback: rbUndetected}, want{violation: "S"}},
	{Design{ID: "W7", Name: "A transmits before its gate is durable; a lost gate's key is not reused", LoseGate: true, FreshOnRegate: true}, want{violation: "S1"}},
	{Design{ID: "W8", Name: "A transmits before its gate is durable; the key is re-derived", LoseGate: true}, want{}},
	{Design{ID: "W9", Name: "A commits adoption and its retry after the evidence arrives", VolatileResult: true}, want{}},
	{Design{ID: "W10", Name: "a retry reuses the fenced key", ReuseKey: true}, want{}},
	{Design{ID: "W11", Name: "A cannot adopt applied", NoAdopt: true}, want{stuck: true}},
	{Design{ID: "W12", Name: "the network may partition permanently", Partition: true}, want{stuck: true}},
	{Design{ID: "W13", Name: "B restored; external anchor written before every reply", Rollback: rbAnchorSync}, want{stuck: true}},
	{Design{ID: "W14", Name: "B restored; external anchor catches up after the reply", Rollback: rbAnchorLazy}, want{violation: "S"}},
	{Design{ID: "W15", Name: "A restored from backup, same namespace (keys re-derived)", SenderRollback: 1}, want{}},
	{Design{ID: "W16", Name: "A restored from backup with a fresh namespace", SenderRollback: 2}, want{violation: "S1"}},
	// Question 4: adoption semantics. Expected outcomes were written down
	// before the rows were first run (see docs/foundational/phase4j).
	{Design{ID: "AD0", Name: "selected + an operator release that does not authorize a retry", Release: true}, want{}},
	{Design{ID: "AD1", Name: "first-wins adoption under lies, stale replies and a release (S5 only)", Release: true, Liar: true, Stale: true, Only: "S5"}, want{anyStuck: true}},
	{Design{ID: "AD2", Name: "last-wins adoption under one lie and stale replies (S5 only)", LastWins: true, Liar: true, Eager: true, Stale: true, Only: "S5"}, want{violation: "S5", anyStuck: true}},
	{Design{ID: "AD3", Name: "evidence not bound to its key", NoBinding: true, Stale: true}, want{violation: "S"}},
	{Design{ID: "AD4", Name: "retry committed before the adoption that authorized it", RetryBeforeAdopt: true}, want{}},
	{Design{ID: "AD4m", Name: "AD4 with a program that re-decides only on the latest attempt", RetryBeforeAdopt: true, LatestOnly: true}, want{stuck: true}},
	{Design{ID: "AD5", Name: "a release authorizes a retry (Phase 4E)", Release: true, ReleaseRetry: true}, want{violation: "S1"}},
}

const limit = 4_000_000

func run(d Design) *Result[State] {
	return Explore(Init(), Successors(d.WithFaults()), Terminal, limit)
}

func outcome(r *Result[State]) string {
	switch {
	case r.Violation != "":
		return r.Violation
	case r.Stuck > 0:
		return fmt.Sprintf("safe; stuck in %d states", r.Stuck)
	default:
		return fmt.Sprintf("safe and live (settlement radius %d)", r.Radius)
	}
}

func TestAssumptionLedger(t *testing.T) {
	for _, x := range ledger {
		x := x
		t.Run(x.d.ID, func(t *testing.T) {
			r := run(x.d)
			t.Logf("%s %s: %d states, %s", x.d.ID, x.d.Name, r.States, outcome(r))
			if r.Violation != "" {
				t.Logf("  counterexample: %s", strings.Join(r.Trace, ", "))
			} else if r.Stuck > 0 {
				t.Logf("  stuck after: %s", strings.Join(r.StuckTrace, ", "))
			}
			switch {
			case x.want.violation != "":
				if !strings.HasPrefix(r.Violation, x.want.violation) {
					t.Fatalf("want violation %s, got %q", x.want.violation, r.Violation)
				}
			case r.Violation != "":
				t.Fatalf("unexpected violation %q", r.Violation)
			case x.want.anyStuck:
			case x.want.stuck && r.Stuck == 0:
				t.Fatalf("want stuck states, got none")
			case !x.want.stuck && r.Stuck > 0:
				t.Fatalf("want no stuck state, got %d", r.Stuck)
			}
		})
	}
}

// delivered reports a terminal state where M was accepted exactly once.
func exactlyOnce(s State) bool {
	n := 0
	for _, e := range s.Ever {
		n += int(e)
	}
	return s.Run == delivered && n == 1
}

// TestSelectedIsNotVacuous checks that the selected design reaches exactly-once
// delivery, an honest failure, an adoption of applied and a refused late send.
func TestSelectedIsNotVacuous(t *testing.T) {
	r := run(Design{ID: "P1", Eager: true, Outlive: true, Stale: true})
	once, fail := false, false
	for _, s := range r.All {
		once = once || exactlyOnce(s)
		fail = fail || s.Run == failed
	}
	if !once || !fail {
		t.Fatalf("exactly once %v, honest failure %v", once, fail)
	}
	for _, l := range []string{"(adopt)", "deliver reply-refused", "(B fences)", "pending transport still transmits", "(duplicate evidence)"} {
		if !r.Reached(l) {
			t.Errorf("never reaches %q", l)
		}
	}
	// Stability: with an honest, durable receiver, stale and duplicated
	// evidence never contradicts what A already adopted.
	for i, s := range r.All {
		for _, c := range s.Conf {
			if c {
				t.Fatalf("contradictory evidence from an honest receiver after %s", strings.Join(r.TraceTo(i), ", "))
			}
		}
	}
}

// TestReuseKeyNeverDeliversAfterAFence: W10 is safe but a retry under a fenced
// key can never deliver, so fresh keys are needed for delivery, not for safety.
func TestReuseKeyNeverDeliversAfterAFence(t *testing.T) {
	r := run(Design{ID: "W10", ReuseKey: true})
	for _, s := range r.All {
		if s.Run == delivered && s.Tries > 1 {
			t.Fatalf("delivered on a retry under a reused key: %+v", s)
		}
	}
}

// TestAnchorStuckOnlyOnSuspectKeys: under W13 every stuck state is waiting on
// a key tagged with an incarnation older than B's, which B can never answer
// for. Settlement is lost only for keys that may have been admitted in the
// erased history.
func TestAnchorStuckOnlyOnSuspectKeys(t *testing.T) {
	r := run(Design{ID: "W13", Rollback: rbAnchorSync})
	for i, s := range r.All {
		if r.Live[i] {
			continue
		}
		ok := false
		for k := 0; k < int(s.Next); k++ {
			if s.A[k] == aGated && s.suspect(k) {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("stuck state with no suspect key after %s: %+v", strings.Join(r.TraceTo(i), ", "), s)
		}
	}
}
