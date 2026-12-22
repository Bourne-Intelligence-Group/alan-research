package durabletimers

import (
	"slices"
	"testing"
)

var (
	recv    = Instr{Op: Recv}
	recvD   = Instr{Op: Recv, Timed: true}
	sleep   = Instr{Op: Sleep, Timed: true}
	req     = Instr{Op: Req}
	await   = Instr{Op: Await}
	awaitD  = Instr{Op: Await, Timed: true}
	retry   = Instr{Op: Retry}
	tick    = move{K: mTick}
	fault   = move{K: mFault}
	crash   = move{K: mCrash}
	open    = move{K: mOpen}
	step    = move{K: mStep}
	fire    = func(w uint8) move { return move{mFire, w} }
	reply   = func(w uint8) move { return move{mReply, w} }
	disp    = func(c uint8) move { return move{mDispatch, c} }
	applies = func(c uint8) move { return move{mApply, c} }
	result  = func(c uint8) move { return move{mAnswer, c} }
)

// play runs path and fails if the policy does not offer one of its moves. It
// returns the violations and the final state.
func play(t *testing.T, p Program, pol Policy, clock Clock, path ...move) ([]string, state) {
	t.Helper()
	m := &machine{p: p, pol: pol, clock: clock}
	s := m.initial()
	var vs []string
	for i, mv := range path {
		if !slices.Contains(m.moves(&s), mv) {
			t.Fatalf("move %d, %v, is not possible; possible: %v", i, mv, m.moves(&s))
		}
		vs = append(vs, m.apply(&s, mv)...)
	}
	return append(vs, m.standing(&s)...), s
}

// TestWitnesses keeps one shortest counterexample per dropped rule. Each path
// is played move by move, so a change to the model that hides one fails here.
func TestWitnesses(t *testing.T) {
	for _, c := range []struct {
		name  string
		p     Program
		pol   Policy
		clock Clock
		path  []move
		want  string
	}{
		{"H0a: the process dies while the timer effect is in flight", Program{sleep}, Policy{EffectTimer: true}, Steady,
			[]move{{K: mTimerDispatch}, crash}, VNever},
		{"H0b: the log only says that nothing was consumed", Program{sleep}, Policy{ClockBranch: true, NoDueFirst: true}, Steady,
			[]move{tick, tick, step}, VNoEvidence},
		{"R1: a restart moves the deadline", Program{sleep}, Policy{ArmVolatile: true}, Steady,
			[]move{tick, crash, open}, VMoved},
		{"R3+R11: the timer of an answered wait ends the next one", Program{recvD, sleep}, Policy{AnyFiring: true, NoDisarm: true}, Steady,
			[]move{tick, reply(0), tick, fire(0), step, step}, VStaleFiring},
		{"R4+R11: a timeout beats a reply that was admitted first", Program{recvD}, Policy{FiringFirst: true, NoDisarm: true}, Steady,
			[]move{tick, reply(0), tick, fire(0), step}, VOrder},
		{"R5: after downtime a reply gets in ahead of a timer that was due", Program{recvD}, Policy{NoDueFirst: true}, Steady,
			[]move{crash, tick, tick, open, reply(0), step}, VLateWins},
		{"R6: a late answer is taken as the answer to the next question", Program{recvD, recv}, Policy{AnyReply: true}, Steady,
			[]move{tick, tick, fire(0), reply(0), step, step}, VWrongReply},
		{"R7: recorded as not applied, then the world applies it", Program{req, awaitD}, Policy{Settles: true}, Steady,
			[]move{step, disp(0), tick, tick, fire(1), applies(0)}, VInvented},
		{"R8: sent after the run was told that it timed out", Program{req, awaitD}, Policy{NoWithdraw: true}, Steady,
			[]move{step, tick, tick, fire(1), disp(0)}, VSentAfter},
		{"R9: a retry after a timeout applies the action twice", Program{req, awaitD, retry}, Policy{NoFence: true}, Steady,
			[]move{step, disp(0), applies(0), tick, tick, fire(1), step, step, disp(1), applies(1)}, VDuplicate},
		{"R10: a corrected glitch still delays a later timer", Program{recv, sleep}, Policy{HighWater: true}, Glitch,
			[]move{tick, tick, fault, reply(0), fault, step, tick, tick}, VLate},
	} {
		t.Run(c.name, func(t *testing.T) {
			if vs, _ := play(t, c.p, c.pol, c.clock, c.path...); !slices.Contains(vs, c.want) {
				t.Errorf("violations %v, want %s", vs, c.want)
			}
		})
	}
}

// TestDowntime is the main positive case: the host is down across the
// deadline. The first commit at the new reading is the firing, and a reply
// that was waiting outside is late.
func TestDowntime(t *testing.T) {
	path := []move{crash, tick, tick, tick, open, fire(0), reply(0), step}
	vs, s := play(t, Program{recvD, recv}, Policy{}, Steady, path...)
	if len(vs) != 0 || !s.TimedOut || s.PC != 1 || s.NObs != 1 {
		t.Fatalf("violations %v, state %+v", vs, s)
	}
	if err := Replay(Program{recvD, recv}, LogOf(Program{recvD, recv}, Policy{}, Steady, path)); err != nil {
		t.Fatal(err)
	}
}

// TestUnknownCall: a deadline lets the run go on past a call whose outcome is
// unknown, and leaves the outcome unknown. A result that does arrive after a
// timeout is still received by a later wait.
func TestUnknownCall(t *testing.T) {
	vs, s := play(t, Program{req, awaitD, retry}, Policy{}, Steady,
		step, disp(0), crash, open, tick, tick, fire(1), step, step)
	if len(vs) != 0 || s.PC != 3 || s.Calls[0].St != callUnknown || s.Calls[1].St != callRefused {
		t.Fatalf("violations %v, state %+v", vs, s)
	}
	vs, s = play(t, Program{req, awaitD, await}, Policy{}, Steady,
		step, disp(0), tick, tick, fire(1), step, applies(0), result(0), step)
	if len(vs) != 0 || s.PC != 3 || s.Calls[0].St != callKnown {
		t.Fatalf("violations %v, state %+v", vs, s)
	}
}

// TestRestartStarvation: with a deadline recomputed at every open, a host that
// restarts more often than the duration never fires, however long it runs. An
// armed deadline fires at the first commit after D. It steps past the family's
// bounds, so it drives the machine directly.
func TestRestartStarvation(t *testing.T) {
	for _, volatile := range []bool{true, false} {
		m := &machine{p: Program{sleep}, pol: Policy{ArmVolatile: volatile}}
		s := m.initial()
		firedAt := -1
		for i := 0; i < 50 && firedAt < 0; i++ {
			for _, mv := range []move{crash, tick, open} {
				m.apply(&s, mv)
			}
			if m.due(&s) {
				firedAt = int(s.Real)
			}
		}
		if volatile && firedAt >= 0 || !volatile && firedAt != Duration {
			t.Errorf("volatile=%v: fired at %d", volatile, firedAt)
		}
	}
}

// TestTwoWorlds is the limit no rule removes. The two histories give the store
// the same readings and the same log. In one, D of real time passed. In the
// other the clock jumped while the host was down and none did.
func TestTwoWorlds(t *testing.T) {
	p := Program{sleep}
	waited := []move{crash, tick, tick, open, fire(0), step}
	jumped := []move{crash, fault, open, fire(0), step}
	_, a := play(t, p, Policy{}, Steady, waited...)
	_, b := play(t, p, Policy{}, Glitch, jumped...)
	if !slices.Equal(LogOf(p, Policy{}, Steady, waited), LogOf(p, Policy{}, Glitch, jumped)) {
		t.Fatal("the logs differ")
	}
	if a.Real != Duration || b.Real != 0 {
		t.Fatalf("real time %d and %d", a.Real, b.Real)
	}
}

// TestReplayTrustsReadings: Replay compares readings with deadlines. It cannot
// tell that every reading is off by the same amount.
func TestReplayTrustsReadings(t *testing.T) {
	p := Program{recvD, sleep}
	log := LogOf(p, Policy{}, Steady, []move{tick, reply(0), step, tick, tick, fire(1), step})
	for i := range log {
		log[i].Reading += 7
		if log[i].Deadline != 0 {
			log[i].Deadline += 7
		}
	}
	if err := Replay(p, log); err != nil {
		t.Fatal(err)
	}
}
