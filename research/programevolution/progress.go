package programevolution

import "strings"

// Bounded falsification of the corrected residual-protocol claim
// (docs/foundational/phase5a/06-proofs.md §3). Check 2 (slice.go) gave both
// residuals an environment that answers every effect, a language without
// failure, and at most one await per effect. This check removes all three
// restrictions: an effect may stay unanswered, fail may appear anywhere, and
// an effect may be awaited more than once although its result is delivered
// once.

// unanswered marks an effect whose result never arrives.
const unanswered uint8 = 2

// residual executes p from pc. env gives each effect's result value or
// unanswered, used the results already consumed before pc. It returns the
// events a peer can see, including the outcome, and the effect at whose
// await the run stopped (0 if it ended).
func residual(p Program, pc int, env [nEff]uint8, used [nEff]bool) ([]string, uint8) {
	var out []string
	for i := pc; i < len(p); i++ {
		switch in := p[i]; {
		case in.Op == Fail:
			return append(out, "failed"), 0
		case in.Op == If:
			if env[in.Eff] == 1 {
				i += int(in.Skip)
			}
		case in.Op == Await:
			if used[in.Eff] || env[in.Eff] == unanswered {
				return out, in.Eff
			}
			used[in.Eff] = true
		case peerVisible(in):
			out = append(out, in.String())
		}
	}
	return append(out, "succeeded"), 0
}

// outcomeSkeleton is the design's slice with the outcome added: fail is a
// slice item, so an If around it is too, and so is every await of an effect
// that such an If reads (skel already takes all awaits of a read effect).
func outcomeSkeleton(p Program, pc int) (string, map[uint8]bool) {
	read := map[uint8]bool{}
	for {
		next := map[uint8]bool{}
		out := skelWith(p, pc, len(p), read, next, func(in Instr) bool { return peerVisible(in) || in.Op == Fail })
		if len(next) == len(read) {
			return out, read
		}
		read = next
	}
}

// OutcomeSliceCheck is the corrected check restricted to this language.
func OutcomeSliceCheck(src Program, pc int, dst Program, pc2 int) bool {
	a, _ := outcomeSkeleton(src, pc)
	b, _ := outcomeSkeleton(dst, pc2)
	return a == b
}

// verdict compares the residuals under every pair of environments that agree
// on the effects the slice reads. Effects outside the slice are answered
// independently for the two versions, because they may be different requests.
// diverges: neither event sequence is a prefix of the other. behind: one is a
// strict prefix although neither run stopped at an await outside the slice.
// waits: one is a strict prefix because its run stopped at such an await.
func verdict(src Program, pc int, dst Program, pc2 int, read map[uint8]bool, used [nEff]bool) (diverges, behind, waits bool) {
	for a := range 9 {
		ea := [nEff]uint8{0, uint8(a % 3), uint8(a / 3)}
		for b := range 9 {
			eb := [nEff]uint8{0, uint8(b % 3), uint8(b / 3)}
			ok := true
			for e := uint8(1); e < nEff; e++ {
				if (read[e] || used[e]) && ea[e] != eb[e] || used[e] && ea[e] == unanswered {
					ok = false
				}
			}
			if !ok {
				continue
			}
			x, sx := residual(src, pc, ea, used)
			y, sy := residual(dst, pc2, eb, used)
			jx, jy := strings.Join(x, ","), strings.Join(y, ",")
			if jx == jy {
				continue
			}
			if n := min(len(x), len(y)); strings.Join(x[:n], ",") != strings.Join(y[:n], ",") {
				diverges = true
			} else if off := func(e uint8) bool { return e != 0 && !read[e] }; off(sx) || off(sy) {
				waits = true
			} else {
				behind = true
			}
		}
	}
	return
}

// consumedBefore returns the effects p has requested and awaited before pc,
// or ok=false when that past could not have happened (a second await of a
// result already consumed).
func consumedBefore(p Program, pc int) (req, used [nEff]bool, ok bool) {
	for _, in := range p[:pc] {
		switch in.Op {
		case Req:
			req[in.Eff] = true
		case Await:
			if used[in.Eff] {
				return req, used, false
			}
			used[in.Eff] = true
		}
	}
	return req, used, true
}

// ProgressAlphabet is the branching alphabet without the second notice
// receive, plus fail.
var ProgressAlphabet = []Instr{
	{Op: Recv, Port: 1, Type: 1},
	{Op: Reply, Type: 1},
	{Op: Req, Eff: 1, Type: 1},
	{Op: Await, Eff: 1, Type: 1},
	{Op: Req, Eff: 2, Type: 1},
	{Op: Await, Eff: 2, Type: 1},
	{Op: If, Eff: 1, Skip: 1},
	{Op: If, Eff: 2, Skip: 1},
	{Op: If, Eff: 1, Skip: 2},
	{Op: Fail},
}

// progressWellFormed is BranchWellFormed without the limit of one await per
// effect. An If still reads an effect already awaited.
func progressWellFormed(p Program) bool {
	var once Program
	var awaited [nEff]bool
	for _, in := range p {
		if in.Op == Await && awaited[in.Eff] {
			// Replace a repeated await by a neutral instruction, so that
			// regions keep their extent. It must still be outside a region:
			// a request inside one is refused, so use one for that check.
			once = append(once, Instr{Op: Reply, Type: 1})
			continue
		}
		if in.Op == Await {
			awaited[in.Eff] = true
		}
		once = append(once, in)
	}
	return BranchWellFormed(once)
}

// ProgressReport counts residual pairs with the same recorded effect past.
type ProgressReport struct {
	MaxLen, Programs, Checks int
	// Accepts, Diverges, Behind and Waits are for the design's check
	// (SliceCheck); the Corrected counts are for OutcomeSliceCheck. Diverges
	// and Behind falsify a check. Waits is the progress condition of the
	// theorem: the new version stopped at an await of its own.
	Accepts, Diverges, Behind, Waits                                     int
	CorrectedAccepts, CorrectedDiverges, CorrectedBehind, CorrectedWaits int
	Examples                                                             map[string]SliceExample
}

// RunProgressFamily checks every program up to maxLen against its single
// edits, at every pair of positions with the same recorded effect past.
func RunProgressFamily(maxLen int) ProgressReport {
	rep := ProgressReport{MaxLen: maxLen, Examples: map[string]SliceExample{}}
	keep := func(kind string, e SliceExample) {
		if old, ok := rep.Examples[kind]; !ok || len(e.Src)+len(e.Dst) < len(old.Src)+len(old.Dst) {
			rep.Examples[kind] = e
		}
	}
	var progs []Program
	var rec func(Program)
	rec = func(p Program) {
		if len(p) > 0 && progressWellFormed(p) {
			progs = append(progs, append(Program(nil), p...))
		}
		if len(p) < maxLen {
			for _, in := range ProgressAlphabet {
				rec(append(p, in))
			}
		}
	}
	rec(nil)
	rep.Programs = len(progs)
	for _, src := range progs {
		for _, dst := range editsWith(src, maxLen+1, ProgressAlphabet, progressWellFormed) {
			for pc := 0; pc <= len(src); pc++ {
				req, used, ok := consumedBefore(src, pc)
				if !ok {
					continue
				}
				for pc2 := 0; pc2 <= len(dst); pc2++ {
					req2, used2, ok := consumedBefore(dst, pc2)
					if !ok || req != req2 || used != used2 {
						continue
					}
					rep.Checks++
					e := SliceExample{Src: src.String(), Dst: dst.String(), PC: pc, PC2: pc2}
					if SliceCheck(src, pc, dst, pc2) {
						rep.Accepts++
						_, read := outcomeSkeleton(src, pc)
						_, read2 := outcomeSkeleton(dst, pc2)
						for k := range read2 {
							read[k] = true
						}
						d, b, w := verdict(src, pc, dst, pc2, read, used)
						count(&rep.Diverges, d, "design_diverges", e, keep)
						count(&rep.Behind, b, "design_behind", e, keep)
						count(&rep.Waits, w, "design_waits", e, keep)
					}
					if OutcomeSliceCheck(src, pc, dst, pc2) {
						rep.CorrectedAccepts++
						_, read := outcomeSkeleton(src, pc)
						d, b, w := verdict(src, pc, dst, pc2, read, used)
						count(&rep.CorrectedDiverges, d, "corrected_diverges", e, keep)
						count(&rep.CorrectedBehind, b, "corrected_behind", e, keep)
						count(&rep.CorrectedWaits, w, "corrected_waits", e, keep)
					}
				}
			}
		}
	}
	return rep
}

func count(n *int, hit bool, kind string, e SliceExample, keep func(string, SliceExample)) {
	if hit {
		*n++
		keep(kind, e)
	}
}
