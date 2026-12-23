package keyedretry

import (
	"fmt"
	"slices"
	"testing"
)

// revised is the rule set of 02-production-design.md: K1 to K11.
func revised() Policy {
	return Policy{Name: "revised", Waits: true, Mark: true, Stop: true, Contradict: true}
}

func expect(t *testing.T, p Policy, w World, want string) {
	t.Helper()
	row := Rows(p, w, grid())
	show(t, row)
	if want == "" && row.Failing != 0 {
		t.Errorf("%s, %s: %v", p.Name, w.Name, row.Shortest)
	}
	if want != "" && row.Shortest[want] == "" {
		t.Errorf("%s, %s: no %s", p.Name, w.Name, want)
	}
}

// TestRevised: the whole rule set together, and K11 dropped.
func TestRevised(t *testing.T) {
	t.Parallel()
	expect(t, revised(), World{}, "")
	expect(t, Policy{Name: "K11 dropped", Stop: true, SendAnyway: true}, World{}, VStopped)
}

// TestClockMark is K10. A step back that the store observes is harmless only
// if it ends resending for the call. Waiting for the clock to pass the mark
// again is not enough. A step back that it does not observe stays harmful.
func TestClockMark(t *testing.T) {
	t.Parallel()
	seen := World{Name: "A4, steps observed", BadClock: true, Observed: true}
	hidden := World{Name: "A4", BadClock: true}
	expect(t, Policy{Name: "K10", Mark: true}, seen, "")
	expect(t, Policy{Name: "K10 pauses only", MarkPauses: true}, seen, VTwice)
	expect(t, Policy{Name: "K10", Mark: true}, hidden, VTwice)
}

// TestHostPause: a host can sleep between a send's commit and the call. The
// check before the call has to look at the mark, not only at the send's own
// reading (independent review, F1).
func TestHostPause(t *testing.T) {
	t.Parallel()
	pause := World{Name: "host pauses", HostPause: true}
	seen := World{Name: "host pauses, steps observed", HostPause: true, BadClock: true, Observed: true}
	all := Policy{Name: "K1 to K11, contradictions", Mark: true, Stop: true, Contradict: true}
	expect(t, all, pause, "")
	expect(t, all, seen, "")
	expect(t, Policy{Name: "K10, call checks its own reading", Mark: true, OwnReading: true}, seen, VTwice)
}

// TestContradiction: under the rules and assumptions no answer contradicts the
// settlement (TestRevised). One that does shows that an assumption is false.
func TestContradiction(t *testing.T) {
	t.Parallel()
	p := Policy{Name: "contradictions", Contradict: true}
	expect(t, p, World{Name: "A2", EarlyPurge: true}, VContradict)
	expect(t, p, World{Name: "A6", Overlap: true}, "applied_twice")
}

// TestRevisedLogs: the check accepts every log of the revised rules and rejects
// a resend that is moved behind the entry that ended resending.
func TestRevisedLogs(t *testing.T) {
	t.Parallel()
	b := grid()[0]
	kinds, forged := map[string]int{}, 0
	for _, w := range []World{{}, {BadClock: true, Observed: true}} {
		_, order := explore(Policy{Mark: true, Stop: true}, w, b)
		m := machine{Policy{Mark: true, Stop: true}, w, b}
		seen := map[string]bool{}
		for _, s := range order {
			log := m.log(&s)
			if err := Check(log); err != nil {
				t.Fatalf("%v rejected: %v", log, err)
			}
			for at, e := range log {
				if e.Kind != "regression" && e.Kind != "answer" {
					continue
				}
				kinds[e.Kind+" "+e.Class.String()]++
				if at == 0 || log[at-1].Kind != "send" || log[at-1].N == 0 || e.N == log[at-1].N && e.Kind == "answer" {
					continue
				}
				f := slices.Clone(log)
				f[at-1], f[at] = f[at], f[at-1]
				if key := fmt.Sprint(f); !seen[key] {
					seen[key] = true
					forged++
					if Check(f) == nil {
						t.Errorf("accepted %v", f)
					}
				}
			}
		}
	}
	t.Logf("%v, %d forgeries rejected", kinds, forged)
	if kinds["regression none"] == 0 || kinds["answer stored-error"] == 0 || forged == 0 {
		t.Error("vacuous")
	}
	mismatch := []Entry{{Kind: "contract", W: 3, L: 1}, {Kind: "send"}, {Kind: "answer", Class: Mismatch}, {Kind: "send", N: 1}}
	if Check(mismatch[:3]) != nil || Check(mismatch) == nil {
		t.Error("a send after a mismatch")
	}
}
