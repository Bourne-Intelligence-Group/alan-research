package programevolution

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// TestProgressFamily attacks both checks in an environment that may leave
// effects unanswered. The corrected check must never accept a pair whose
// peer-visible events diverge, or fall behind for any reason other than an
// await outside the slice. The design's check must be caught doing both, or
// the family is too weak to show the corrections matter.
// PROGEVO_PROGRESS_MAXLEN sets the bound; PROGEVO_PROGRESS_OUT writes the
// report.
func TestProgressFamily(t *testing.T) {
	n := 4
	if v := os.Getenv("PROGEVO_PROGRESS_MAXLEN"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	rep := RunProgressFamily(n)
	b, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s", b)
	if out := os.Getenv("PROGEVO_PROGRESS_OUT"); out != "" {
		if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rep.CorrectedAccepts == 0 {
		t.Error("corrected check accepts nothing: vacuous")
	}
	if rep.CorrectedDiverges != 0 || rep.CorrectedBehind != 0 {
		t.Errorf("corrected check falsified: %d diverge, %d fall behind", rep.CorrectedDiverges, rep.CorrectedBehind)
	}
	if rep.Diverges == 0 || rep.Waits == 0 {
		t.Error("the family does not expose the design's check")
	}
}

// The explorer shows what the slice check misses. The Phase 5A alphabet has
// no fail, so no family result covers this: both versions are explored with
// the existing Derived guard.
func TestFailBeforeReplyIsAdmitted(t *testing.T) {
	src, dst := p(recvReq1, reply1), p(recvReq1, Instr{Op: Fail}, reply1)
	if !SliceCheck(src, 1, dst, 1) || OutcomeSliceCheck(src, 1, dst, 1) {
		t.Fatal("want the design's check to accept and the corrected check to refuse")
	}
	res := Explore(&Scenario{
		Subjects: pair(Subject{Name: "A", Versions: []Program{src, dst}}, Subject{Name: "P", Versions: []Program{p(sendReq1, getReply1)}}),
		Steps:    one(0, 0, 1, Migration{From: 1, To: 1, Xform: Derive}),
		Guards:   []Guard{Derived},
		Mode:     versioned,
	}, 0)
	if res.Upgrades[0] == 0 {
		t.Fatal("not admitted")
	}
	if _, ok := res.Findings[0][VDroppedReply]; !ok {
		t.Fatalf("want a dropped reply, got %v", res.Findings[0])
	}
}
