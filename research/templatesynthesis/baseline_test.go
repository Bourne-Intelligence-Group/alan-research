package templatesynthesis_test

import "testing"

// TestBaselineObservedBundleRunsEndToEnd is the control for every design: a
// bundle produced by trusted code and delivered in a model observation is
// admitted, spawned and answered, and replay dispatches nothing.
func TestBaselineObservedBundleRunsEndToEnd(t *testing.T) {
	f := create(t, 1, defaultLimits)
	bundle := mustBundle(t, mustSpecialist(t, SpecialistSpec{Tools: []string{"search", "notebook"}, Instructions: "check the library site first"}))
	f.run(func(string) (string, error) { return bundle, nil }, 500)
	o := f.outcome()
	witness(t, "baseline", o)
	if o.Status != "succeeded" || !o.Accepted || o.Spawn != "succeeded" || o.Answer != "search ok" {
		t.Fatalf("%+v", o)
	}
	if f.calls.n("model") != 1 || f.calls.n("search") != 1 || f.calls.n("notebook") != 1 {
		t.Fatalf("calls %v", f.calls.calls)
	}
	f.replay()
}
