package externalsettlement

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// The full rules must hold in the assumed world, and must not hold vacuously.
func TestFullRules(t *testing.T) {
	for name, w := range map[string]World{"assumed": {}, "key holds another request": {OtherBytes: true}} {
		r := Explore(Rules{}, w)
		t.Logf("%s: %v", name, r)
		if len(r.Violations) != 0 {
			t.Errorf("%s: %v", name, r.Violations)
		}
		if !r.Applied || !r.NotApplied || !r.ByAbsence || !r.Undecided {
			t.Errorf("%s: vacuous: %+v", name, r)
		}
	}
}

// Each dropped rule and each failed assumption must give a counterexample.
func TestEachRuleAndAssumptionIsNeeded(t *testing.T) {
	for _, c := range []struct {
		name string
		r    Rules
		w    World
		want string
	}{
		{"E1 answer about another call", Rules{AnyCall: true}, World{}, "false_applied"},
		{"E2 other content under the key", Rules{AnyContent: true}, World{OtherBytes: true}, "false_applied"},
		{"E3 a cancel that found nothing is a fence", Rules{WeakVoid: true}, World{}, "applied_twice"},
		{"E4 any absence is a no", Rules{AbsentIsNo: true}, World{}, "applied_twice"},
		{"E4a absence before the lifetime is over", Rules{EarlyAbsence: true}, World{}, "applied_twice"},
		{"E4b absence from a lagging read", Rules{StaleAbsence: true}, World{}, "applied_twice"},
		{"E4c absence after the key may be forgotten", Rules{ExpiredAbsence: true}, World{}, "applied_twice"},
		{"E4d processing is a no", Rules{PendingIsNo: true}, World{}, "applied_twice"},
		{"E5 the last answer wins", Rules{LastWins: true}, World{Lies: true}, "changed"},
		{"E6 contradictions are dropped", Rules{DropConflicts: true}, World{Lies: true}, "hidden_conflict"},
		{"T1 the provider lies", Rules{}, World{Lies: true}, "false_applied"},
		{"T2 the request outlives its lifetime", Rules{}, World{LateLimit: true}, "applied_twice"},
		{"T3 the provider is rolled back", Rules{}, World{Rollback: true}, "applied_twice"},
	} {
		r := Explore(c.r, c.w)
		path := r.Violations[c.want]
		if path == nil {
			t.Errorf("%s: no %s in %v (%v)", c.name, c.want, r, slices.Sorted(maps.Keys(r.Violations)))
			continue
		}
		t.Logf("%s | %d | %s | %s", c.name, r.States, c.want, strings.Join(path, "; "))
	}
}

// Without lies the full rules never even see a contradiction, so a
// contradiction shows that an assumption failed.
func TestContradictionMeansAFailedAssumption(t *testing.T) {
	if r := Explore(Rules{}, World{OtherBytes: true}); r.Contested {
		t.Error("contradiction in the assumed world")
	}
	if r := Explore(Rules{}, World{Lies: true}); !r.Contested {
		t.Error("a lying provider never contradicts itself")
	}
}
