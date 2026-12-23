package shutdownmodel

import (
	"testing"
)

var bounds = Bounds{Call: 3, Grace: 2, Abandon: 1}

var (
	drain  = Policy{Name: "runtime-managed drain"}
	today  = Policy{Name: "cancel at the signal", CancelAtSignal: true}
	gate   = Policy{Name: "gate from the public API", JoinFirst: true}
	detach = Policy{Name: "adapter-managed drain", CancelAtSignal: true, Detached: true}
)

func TestPolicies(t *testing.T) {
	for _, c := range []struct {
		p Policy
		// Whether a signal can leave a call that is being admitted reserved
		// and never given to its adapter, or give it a context already over.
		cutOff, calledLate bool
		// Whether a kill after the signal can lose an answer that waits only
		// for another call.
		answerLost bool
	}{
		{drain, false, false, false},
		{gate, false, false, true},
		{today, true, true, true},
		{detach, true, false, true},
	} {
		all := Explore(c.p, bounds, false, false)
		signaled := Explore(c.p, bounds, true, false)
		t.Logf("%s: %d states; signal only: %v; answers lost to a kill: %d", c.p.Name, all.States, signaled.Lost, all.Lost[AnswerLost])
		for bad, path := range all.Broken {
			t.Errorf("%s: %s: %s", c.p.Name, bad, path)
		}
		if signaled.Lost[FullySettled] == 0 {
			t.Errorf("%s: nothing succeeds", c.p.Name)
		}
		if signaled.CutOff != c.cutOff || signaled.CalledLate != c.calledLate {
			t.Errorf("%s: cut off=%v, called late=%v", c.p.Name, signaled.CutOff, signaled.CalledLate)
		}
		if got := all.Lost[AnswerLost] > 0; got != c.answerLost {
			t.Errorf("%s: %s=%v", c.p.Name, AnswerLost, got)
		}
	}
}

// Each rule is needed: without it an invariant breaks.
func TestDroppedRules(t *testing.T) {
	for _, c := range []struct {
		p    Policy
		want string
	}{
		{Policy{Name: "admit while draining", AdmitWhileDraining: true}, "a call is admitted after the boundary"},
		{Policy{Name: "a cancellation is a failure", CancelIsFailure: true}, "a failure is stored for an effect that was or can still be applied"},
		{Policy{Name: "retry after a restart", RetryAfterRestart: true}, "an effect is sent twice"},
		{Policy{Name: "use before store", ReportBeforeStore: true}, "a result is used before it is stored"},
		{Policy{Name: "never abandon", NoAbandon: true}, "the process outlives its limit"},
		{Policy{Name: "no grace limit", NoGrace: true}, "the process outlives its limit"},
	} {
		r := Explore(c.p, bounds, false, false)
		path, ok := r.Broken[c.want]
		if !ok {
			t.Errorf("%s: broken %v, want %q", c.p.Name, r.Broken, c.want)
		}
		t.Logf("%s: %s\n\t%s", c.p.Name, c.want, path)
	}
}

// With a grace no longer than the call limit the grace alone bounds the exit,
// and removing the call limit is invisible. With a longer or absent grace the
// call limit is what bounds a drain.
func TestCallLimitBoundsAnUncappedDrain(t *testing.T) {
	b := Bounds{Call: 2, Grace: 5, Abandon: 1}
	const outlives = "a drained call outlives its own limit"
	for _, noLimit := range []bool{false, true} {
		m := machine{Policy{NoGrace: true, NoCallLimit: noLimit}, b}
		longest := m.longestDrain()
		t.Logf("no call limit=%v: longest drain %d ticks", noLimit, longest)
		if over := longest > int(b.Call+b.Abandon); over != noLimit {
			t.Errorf("no call limit=%v: %s: %v", noLimit, outlives, over)
		}
	}
}

// Replay sees only the log. Every log a signaled run can leave is one that a
// run without any signal can leave, so no check of the log can depend on
// whether, or how, a shutdown took place.
func TestLogsDoNotShowAShutdown(t *testing.T) {
	plain := Explore(drain, bounds, false, true).Logs
	for _, p := range []Policy{drain, gate, today, detach} {
		n := 0
		for log := range Explore(p, bounds, false, false).Logs {
			n++
			if !plain[log] {
				t.Errorf("%s: only with a signal: %s", p.Name, log)
			}
		}
		t.Logf("%s: %d logs, all among the %d without a signal", p.Name, n, len(plain))
	}
}
