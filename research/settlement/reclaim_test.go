package settlement

import (
	"strings"
	"testing"
)

// Question 1: which reclamation policies keep S1-S3 and L1, and what each
// retains. "rows at peak" is the largest number of per-key rows B holds in any
// reachable state. "rows at rest" is the smallest number B can be left
// holding once every key is settled and the network is empty: the retention a
// policy can reach, not the retention it must keep before it reclaims. "worst
// at rest" is the largest such number: what a run may be left holding (an
// acknowledgement can be lost, and a delivered message's row is kept by every
// policy that does not reclaim on acknowledgement).

var reclaimWant = map[int]want{
	KeepAll:         {},
	AckDelete:       {violation: "S1"},
	AnyTime:         {violation: "S"},
	Lifetime:        {violation: "S2"},
	LifetimeAck:     {},
	WatermarkAck:    {},
	WatermarkHigh:   {violation: "S2"},
	WatermarkHighUn: {stuck: true},
	WatermarkEarly:  {stuck: true},
	EpochFence:      {},
	EpochFenceOff:   {violation: "S2"},
}

func reclaimOrder() []int {
	return []int{KeepAll, AckDelete, AnyTime, Lifetime, LifetimeAck, WatermarkAck, WatermarkHigh, WatermarkHighUn, WatermarkEarly, EpochFence, EpochFenceOff}
}

func TestReclamation(t *testing.T) {
	for _, p := range reclaimOrder() {
		p := p
		t.Run(policyName[p], func(t *testing.T) {
			d := RDesign{Policy: p}.faults()
			r := Explore(RInit(), RSuccessors(d), RTerminal, limit)
			var peak int8
			end, worst := int8(-1), int8(-1)
			for i, s := range r.All {
				if s.rows() > peak {
					peak = s.rows()
				}
				if r.Terminal[i] && s.Net == ([rKinds][RK][REp]int8{}) {
					if end < 0 || s.rows() < end {
						end = s.rows()
					}
					if s.rows() > worst {
						worst = s.rows()
					}
				}
			}
			out := "safe and live"
			switch {
			case r.Violation != "":
				out = r.Violation
			case r.Stuck > 0:
				out = "safe; stuck"
			}
			t.Logf("%-62s %8d states  rows peak %d at rest %d..%d  %s", policyName[p], r.States, peak, end, worst, out)
			if r.Violation != "" {
				t.Logf("  counterexample: %s", strings.Join(r.Trace, ", "))
			} else if r.Stuck > 0 {
				t.Logf("  stuck after: %s", strings.Join(r.StuckTrace, ", "))
			}
			w := reclaimWant[p]
			switch {
			case w.violation != "":
				if !strings.HasPrefix(r.Violation, w.violation) {
					t.Fatalf("want %s, got %q", w.violation, r.Violation)
				}
			case r.Violation != "":
				t.Fatalf("unexpected violation %q", r.Violation)
			case w.stuck != (r.Stuck > 0):
				t.Fatalf("stuck %d, want stuck %v", r.Stuck, w.stuck)
			}
			if p == WatermarkAck || p == LifetimeAck {
				if end != 0 {
					t.Fatalf("%s should retain no per-key row once every key is settled and acknowledged; holds %d", policyName[p], end)
				}
			}
		})
	}
}
