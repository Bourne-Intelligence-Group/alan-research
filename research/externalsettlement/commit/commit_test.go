package commit

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// With all rules nothing goes wrong and every state can still finish, whatever
// crashes, repeats and releases do.
func TestAllRules(t *testing.T) {
	r := Explore(Rules{}, World{Crashes: 2, Repeats: 1, Release: true})
	t.Logf("%d states", r.States)
	if len(r.Broken) != 0 || r.Stuck != nil {
		t.Errorf("broken %v, stuck %v", r.Broken, r.Stuck)
	}
	if !r.Once {
		t.Error("vacuous: nothing was executed once")
	}
	if r.Contested {
		t.Error("a contradiction without a failed assumption")
	}
}

// Each dropped rule gives a counterexample, and so does each failed assumption.
func TestEachRuleIsNeeded(t *testing.T) {
	for _, c := range []struct {
		name string
		r    Rules
		w    World
		want string
	}{
		{"C1 evidence settles whatever call is current", Rules{Unbound: true}, World{}, "executed twice"},
		{"C2 an unusable result means not applied", Rules{UnusableIsNo: true}, World{}, "false settlement"},
		{"C3 the program acts before the commit", Rules{ActFirst: true}, World{Crashes: 1}, "executed twice"},
		{"C4 settlement and observation in two commits", Rules{SplitCommit: true}, World{Crashes: 1}, "stuck"},
		{"C5 check and write in two transactions", Rules{CheckThenAct: true}, World{Lies: 1}, "settlement changed"},
		{"C6 the last evidence wins", Rules{LastWins: true}, World{Lies: 1}, "settlement changed"},
		{"C7 contradictions are dropped", Rules{Forget: true}, World{Lies: 1}, "contradiction hidden"},
		{"C8 a settled call is sent again", Rules{SendAfter: true}, World{}, "executed twice"},
		{"C9 a release allows a new call", Rules{ReleaseIsNo: true}, World{Release: true}, "executed twice"},
		{"C10 a person's word settles", Rules{WordIsFact: true}, World{Person: true}, "executed twice"},
		{"C11 a repeated delivery counts as a second source", Rules{Twice: true, CountsRepeats: true}, World{Lies: 1, Repeats: 1}, "false settlement"},
		{"the provider is restored", Rules{}, World{Restore: true}, "executed twice"},
		{"the provider's answer is false", Rules{}, World{Lies: 1}, "false settlement"},
	} {
		r := Explore(c.r, c.w)
		path := r.Broken[c.want]
		if c.want == "stuck" {
			path = r.Stuck
		}
		if path == nil {
			t.Errorf("%s: no %s; have %v", c.name, c.want, slices.Sorted(maps.Keys(r.Broken)))
			continue
		}
		t.Logf("%s | %d | %s | %s", c.name, r.States, c.want, strings.Join(path, "; "))
	}
}

// Two pieces of evidence that are really distinct survive one false answer.
func TestTwoSourcesSurviveOneFalseAnswer(t *testing.T) {
	r := Explore(Rules{Twice: true}, World{Lies: 1, Repeats: 1, Crashes: 1})
	t.Logf("%d states", r.States)
	if len(r.Broken) != 0 || r.Stuck != nil || !r.Once {
		t.Errorf("%+v", r)
	}
}

// Rules that turn out not to be needed while every answer is true. They matter
// only once an assumption has failed.
func TestWhatTrueEvidenceForgives(t *testing.T) {
	for name, r := range map[string]Rules{"C5": {CheckThenAct: true}, "C6": {LastWins: true}, "C7": {Forget: true}} {
		if res := Explore(r, World{Crashes: 1}); len(res.Broken) != 0 {
			t.Errorf("%s: %v", name, res.Broken)
		}
	}
	for name, r := range map[string]Rules{"C3": {ActFirst: true}, "C4": {SplitCommit: true}} {
		if res := Explore(r, World{}); len(res.Broken) != 0 || res.Stuck != nil {
			t.Errorf("%s without a crash: %v, stuck %v", name, res.Broken, res.Stuck)
		}
	}
}
