package keyedretry

import (
	"slices"
	"testing"
)

// TestWaits combines resending with a wait that can time out (Phase 5B stage 2
// and 02-production-design.md §6). Asking again stands for a new call with the
// same input, which is applied. That is harmless only if the run knows by then
// what became of the first.
func TestWaits(t *testing.T) {
	t.Parallel()
	row := Rows(Policy{Name: "waits: full", Waits: true}, World{}, grid())
	show(t, row)
	if row.Failing != 0 {
		t.Errorf("%v", row.Shortest)
	}
	for _, c := range []struct {
		p    Policy
		want string
	}{
		{Policy{Name: "waits: resend after a timeout", Waits: true, SendTimedOut: true}, VUnwaited},
		{Policy{Name: "waits: a refused resend lifts the fence", Waits: true, FenceOnRefusal: true}, VUnaware},
		{Policy{Name: "waits: any refusal settles", Waits: true, AnyRefusal: true}, VInvented},
	} {
		row := Rows(c.p, World{}, grid())
		show(t, row)
		if row.Shortest[c.want] == "" {
			t.Errorf("%s: no %s", c.p.Name, c.want)
		}
	}
}

// TestWaitsAreNotVacuous: the full rule set reaches the combinations that the
// design is about, and the log check accepts its logs and rejects forgeries.
func TestWaitsAreNotVacuous(t *testing.T) {
	t.Parallel()
	b := grid()[0]
	p := Policy{Waits: true}
	_, order := explore(p, World{}, b)
	resumed, late, asked := 0, 0, 0
	for _, s := range order {
		if s.wait == waitingAgain && s.n > s.waitAfter {
			resumed++
		}
		if s.wait == timedOut && s.result != NoAnswer {
			late++
		}
		if s.askedAgain && s.read == Failed && s.resultFrom > 0 {
			asked++
		}
	}
	t.Logf("resent after waiting again %d, settled while timed out %d, asked again after a resend failed for good %d", resumed, late, asked)
	if resumed == 0 || late == 0 || asked == 0 {
		t.Error("vacuous")
	}
	logs, forged := Logs(p, b), 0
	for _, log := range logs {
		if err := Check(log); err != nil {
			t.Fatalf("%v rejected: %v", log, err)
		}
		// Without the entry for waiting again, what follows is not allowed.
		at := slices.IndexFunc(log, func(e Entry) bool { return e.Kind == "wait" })
		if at < 0 || !slices.ContainsFunc(log[at:], func(e Entry) bool { return e.Kind == "send" || e.Kind == "release" }) {
			continue
		}
		forged++
		if f := slices.Delete(slices.Clone(log), at, at+1); Check(f) == nil {
			t.Errorf("accepted %v", f)
		}
	}
	t.Logf("%d logs accepted, %d forgeries rejected", len(logs), forged)
	if forged == 0 {
		t.Error("no forgery")
	}
}
