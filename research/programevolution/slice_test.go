package programevolution

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// TestSliceFamily is bounded check 2 of the production design (§12). The
// slice check must accept some residual pairs and never accept one where the
// oracle says (R) fails. PROGEVO_SLICE_MAXLEN sets the bound (default 5,
// the shortest that puts a peer-visible instruction inside a region with
// room for an edit); PROGEVO_SLICE_OUT writes the report.
func TestSliceFamily(t *testing.T) {
	n := 5
	if v := os.Getenv("PROGEVO_SLICE_MAXLEN"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	rep := RunSliceFamily(n)
	t.Logf("maxLen=%d programs=%d pairs=%d checks=%d residual=%d slice=%d unsound=%d incomplete=%d straight_line_unsound=%d",
		rep.MaxLen, rep.Programs, rep.Pairs, rep.Checks, rep.ResidualHolds, rep.SliceAccepts, rep.Unsound, rep.Incomplete, rep.StraightLineUnsound)
	for _, k := range rep.Kinds() {
		t.Logf("%s: %+v", k, rep.Examples[k])
	}
	if out := os.Getenv("PROGEVO_SLICE_OUT"); out != "" {
		b, err := json.MarshalIndent(rep, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rep.SliceAccepts == 0 {
		t.Fatal("slice check accepts nothing: vacuous")
	}
	if rep.Unsound != 0 {
		t.Errorf("slice check accepted %d pairs where (R) fails, e.g. %+v", rep.Unsound, rep.Examples["unsound"])
	}
}

// The oracle and the slice on hand-written cases.
func TestSliceCases(t *testing.T) {
	if1 := Instr{Op: If, Eff: 1, Skip: 1}
	cases := []struct {
		name          string
		src, dst      Program
		pc, pc2       int
		residual, cut bool
	}{
		// v2 changes an effect no peer-visible instruction depends on.
		{"unrelated effect changed", p(recvReq1, req2, await2, reply1), p(recvReq1, req1, await1, reply1), 1, 1, true, true},
		// v2 makes the reply depend on effect 1's result: (R) fails, and
		// the straight-line comparison of Phase 5A does not see it.
		{"reply made conditional", p(req1, await1, recvReq1, reply1), p(req1, await1, recvReq1, if1, reply1), 2, 2, false, false},
		// The same conditional reply on both sides.
		{"same conditional reply", p(req1, await1, recvReq1, if1, reply1), p(req1, await1, recvReq1, if1, reply1, req2, await2), 2, 2, true, true},
	}
	for _, c := range cases {
		if got := ResidualOracle(c.src, c.pc, c.dst, c.pc2); got != c.residual {
			t.Errorf("%s: oracle %v, want %v", c.name, got, c.residual)
		}
		if got := SliceCheck(c.src, c.pc, c.dst, c.pc2); got != c.cut {
			t.Errorf("%s: slice %v, want %v", c.name, got, c.cut)
		}
	}
	if protocol(p(req1, await1, recvReq1, reply1), 2) != protocol(p(req1, await1, recvReq1, if1, reply1), 2) {
		t.Error("expected the straight-line comparison to miss the conditional reply")
	}
}
