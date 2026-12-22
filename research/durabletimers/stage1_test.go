package durabletimers

import (
	"os"
	"slices"
	"strconv"
	"testing"
)

// TestStage1Family checks the stage 1 design against every invariant, and its
// replay against valid and forged logs. DURTIMER_STAGE1_MAXLEN=5 is the bound
// the record cites.
func TestStage1Family(t *testing.T) {
	n := 4
	if v := os.Getenv("DURTIMER_STAGE1_MAXLEN"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	rep := runPrograms(Stage1Programs(n), n, []Policy{
		{Name: "stage 1", Stage1: true},
		{Name: "stage 1, no R6", Stage1: true, AnyReply: true},
	})
	t.Log("\n" + rep.Text())
	full := rep.Policies[0]
	if full.Violating != 0 || full.Timeouts == 0 || full.Consumed == 0 {
		t.Errorf("stage 1: %d violating, %d timeouts, %d consumed: %v", full.Violating, full.Timeouts, full.Consumed, full.Examples)
	}
	if len(full.ReplayErrors) != 0 || len(full.ForgedAccepted) != 0 || full.Replayed == 0 {
		t.Errorf("replay: %d logs, errors %v, forgeries accepted %v", full.Replayed, full.ReplayErrors, full.ForgedAccepted)
	}
	for _, kind := range []string{"deadline moved", "fired early", "firing deleted", "reading added", "reading dropped", "late reply moved ahead", "late reply moved ahead with the firing's reading"} {
		if full.Forged[kind] == 0 {
			t.Errorf("no forgery of kind %q was tried", kind)
		}
	}
	if rep.Policies[1].Kinds[VWrongReply] == 0 {
		t.Error("without R6 there is no counterexample")
	}
}

// TestStage1LateReply plays the case the shared commit is for: a reply that
// arrives after downtime brings the firing with it and loses.
func TestStage1LateReply(t *testing.T) {
	p, pol := Program{recvD}, Policy{Stage1: true}
	path := []move{crash, tick, tick, open, reply(0), step}
	vs, s := play(t, p, pol, Steady, path...)
	if len(vs) != 0 || !s.TimedOut || s.NObs != 1 {
		t.Fatalf("violations %v, timed out %v, pending %d", vs, s.TimedOut, s.NObs)
	}
	if err := ReplayStage1(p, LogOf(p, pol, Steady, path)); err != nil {
		t.Fatal(err)
	}
}

// TestLoopNeedsPositions runs a loop of two timed questions. Matching by
// instruction lets the late answer of the first pass end the second.
func TestLoopNeedsPositions(t *testing.T) {
	loop := Program{recvD, recvD}
	path := []move{tick, tick, fire(0), step, reply(0), step}
	vs, _ := play(t, loop, Policy{Stage1: true, LoopBody: 1}, Steady, path...)
	if !slices.Contains(vs, VWrongReply) {
		t.Errorf("violations %v, want %s", vs, VWrongReply)
	}
	vs, s := play(t, loop, Policy{Stage1: true}, Steady, path[:5]...)
	if len(vs) != 0 || s.PC != 1 {
		t.Errorf("violations %v at %d", vs, s.PC)
	}
}
