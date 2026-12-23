package durabletimers

import (
	"os"
	"slices"
	"strconv"
	"testing"
)

// TestStage2Family checks the stage 2 design against every invariant, its
// replay against valid and forged logs, and that each rule is needed.
// DURTIMER_STAGE2_MAXLEN=5 is the bound the record cites for the design.
func TestStage2Family(t *testing.T) {
	n := 4
	if v := os.Getenv("DURTIMER_STAGE2_MAXLEN"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	policies := Policies2()
	if n > 4 {
		policies = policies[:1] // the counterexamples are short
	}
	all := RunStage2(n, policies)
	t.Logf("%d programs of up to %d instructions\n%s", len(Stage2Programs(n)), n, Text2(all))
	design := all[0]
	if design.Violating != 0 {
		t.Errorf("the design violates: %v", design.Examples)
	}
	for _, what := range []string{"timeout", "result", "withdrawal", "refusal", "release", "late result read", "repeat after knowing"} {
		if design.Reached[what] == 0 {
			t.Errorf("no path of the design has a %s", what)
		}
	}
	if len(design.ReplayErrors) != 0 || len(design.Accepted) != 0 || design.Replayed == 0 {
		t.Errorf("replay: %d logs, errors %v, forgeries accepted %v", design.Replayed, design.ReplayErrors, design.Accepted)
	}
	for _, name := range []string{"deadline moved", "fired early", "sent flag flipped", "withdrawal flipped", "firing deleted", "withdrawn call sent", "fence flipped", "sent past the deadline", "dispatch reading dropped", "release past the deadline"} {
		if design.Forged[name] == 0 {
			t.Errorf("no forgery %q was tried", name)
		}
	}
	want := map[string]string{
		"dispatch ignores the deadline": VPastGate,
		"no withdrawal":                 VSentAfter,
		"dispatch ignores a withdrawal": VSentAfter,
		"timeout settles a sent call":   VInvented,
		"no fence":                      VDuplicate,
		"fence lifts on arrival":        VDuplicate,
		"fence lifts on release":        VDuplicate,
		"fence never lifts":             VOverFull,
		"result in two commits":         VInTime,
		"release ignores the timeout":   VStranded,
	}
	for _, s := range all[1:] {
		if s.Kinds[want[s.Policy]] == 0 {
			t.Errorf("%s: no %s, only %v", s.Policy, want[s.Policy], s.Kinds)
		}
	}
}

// play2 makes the moves, each of which must be possible.
func play2(t *testing.T, p Program2, path ...move2) state2 {
	t.Helper()
	m := &machine2{p: p}
	s := m.initial()
	for i, mv := range path {
		if !slices.Contains(m.moves(&s), mv) {
			t.Fatalf("move %d (%v) is not possible; possible are %v", i, mv, m.moves(&s))
		}
		if vs := m.apply(&s, mv); len(vs) != 0 {
			t.Fatalf("move %d (%v): %v", i, mv, vs)
		}
	}
	if err := ReplayStage2(p, LogOf2(p, Steady, path)); err != nil {
		t.Fatal(err)
	}
	return s
}

var (
	ask2    = Instr2{Op: Ask2}
	awaitD2 = Instr2{Op: Last2, Timed: true}
	tick2   = move2{K: k2Tick}
	step2   = move2{K: k2Step}
)

// TestStage2LostCall plays the case the feature is for: the owner dies with a
// call in flight, nobody ever learns the outcome, and the run goes on without
// an operator. The same request again is refused.
func TestStage2LostCall(t *testing.T) {
	s := play2(t, Program2{ask2, awaitD2, ask2, {Op: Last2}},
		step2, move2{K: k2Gate}, move2{K: k2Crash}, tick2, tick2, move2{K: k2Open},
		move2{K: k2Fire}, step2, step2, move2{k2Gate, 1}, step2)
	if !s.Calls[0].TimedOut || s.Calls[1].St != c2Refused || s.PC != 4 {
		t.Errorf("state %+v", s)
	}
}

// TestStage2ReadThenRepeat waits again after a timeout, reads the late result,
// and may then make the same request again.
func TestStage2ReadThenRepeat(t *testing.T) {
	s := play2(t, Program2{ask2, awaitD2, {Op: Last2}, ask2},
		step2, move2{K: k2Gate}, tick2, tick2, move2{K: k2Fire}, step2,
		move2{K: k2Apply}, move2{K: k2Result}, step2, step2, move2{k2Gate, 1})
	if s.Calls[1].St != c2Sent {
		t.Errorf("state %+v", s)
	}
}

// TestStage2ParallelRepeat records a limit: two identical calls committed
// before either timed out are both sent. The program asked for that.
func TestStage2ParallelRepeat(t *testing.T) {
	s := play2(t, Program2{ask2, ask2, {Op: First2, Timed: true}},
		step2, step2, move2{K: k2Gate}, tick2, tick2, move2{K: k2Fire}, move2{k2Gate, 1})
	if s.Calls[1].St != c2Sent {
		t.Errorf("state %+v", s)
	}
}
