package programevolution

import (
	"sort"
	"strings"
)

// Bounded check 2 of the production design (04-production-design.md §5,
// §12): is peer-slice identity a sound check of the residual protocol (R)
// when programs branch on effect results?
//
// The language adds If(e, k): when effect e's result value is 1, skip the
// next k instructions. Results are environmental responses. (R) holds
// between a source at pc and a destination at pc2 when, for every
// assignment of result values (the same for both, as Definition 6.9's "same
// environmental responses" requires), the two continuations perform the same
// sequence of peer-visible instructions. The oracle below decides (R) by
// enumerating those assignments; the slice check decides it without
// executing anything. Soundness: slice identity never holds where (R) fails.

func peerVisible(in Instr) bool { return in.Op == Recv || in.Op == Reply || in.Op == Send }

// project executes p from pc under result values env and returns its
// peer-visible instructions in order.
func project(p Program, pc int, env [nEff]uint8) string {
	var parts []string
	for i := pc; i < len(p); {
		in := p[i]
		if in.Op == If {
			if env[in.Eff] == 1 {
				i += 1 + int(in.Skip)
			} else {
				i++
			}
			continue
		}
		if peerVisible(in) {
			parts = append(parts, in.String())
		}
		i++
	}
	return strings.Join(parts, ",")
}

// ResidualOracle decides (R) by enumerating every assignment of the two
// effects' result values.
func ResidualOracle(src Program, pc int, dst Program, pc2 int) bool {
	for a := uint8(0); a < 2; a++ {
		for b := uint8(0); b < 2; b++ {
			env := [nEff]uint8{0, a, b}
			if project(src, pc, env) != project(dst, pc2, env) {
				return false
			}
		}
	}
	return true
}

// skeleton is the peer slice of p's residual from pc: peer-visible
// instructions, each If whose region contains a slice item (with that region
// as its body), and the request and await of every effect such an If reads.
// It is index-free, so two slices are isomorphic exactly when their
// skeletons are equal.
func skeleton(p Program, pc int) string {
	read := map[uint8]bool{}
	for {
		next := map[uint8]bool{}
		out := skel(p, pc, len(p), read, next)
		if len(next) == len(read) {
			return out
		}
		read = next
	}
}

func skel(p Program, from, end int, read, next map[uint8]bool) string {
	return skelWith(p, from, end, read, next, peerVisible)
}

// skelWith is skel with the slice's root instructions as a parameter.
func skelWith(p Program, from, end int, read, next map[uint8]bool, root func(Instr) bool) string {
	var items []string
	for i := from; i < end; {
		in := p[i]
		switch {
		case in.Op == If:
			stop := min(i+1+int(in.Skip), end)
			body := skelWith(p, i+1, stop, read, next, root)
			if body != "" {
				items = append(items, in.String()[:strings.Index(in.String(), ",")]+"){"+body+"}")
				next[in.Eff] = true
			}
			i = stop
			continue
		case root(in):
			items = append(items, in.String())
		case (in.Op == Req || in.Op == Await) && read[in.Eff]:
			items = append(items, in.String())
		}
		i++
	}
	return strings.Join(items, ";")
}

// SliceCheck is the production design's static check of (R).
func SliceCheck(src Program, pc int, dst Program, pc2 int) bool {
	return skeleton(src, pc) == skeleton(dst, pc2)
}

// BranchAlphabet is the instruction set of the branching family.
var BranchAlphabet = []Instr{
	{Op: Recv, Port: 1, Type: 1},
	{Op: Recv, Port: 2, Type: 1},
	{Op: Reply, Type: 1},
	{Op: Send, Port: 2, Type: 1},
	{Op: Req, Eff: 1, Type: 1},
	{Op: Await, Eff: 1, Type: 1},
	{Op: Req, Eff: 2, Type: 1},
	{Op: Await, Eff: 2, Type: 1},
	{Op: If, Eff: 1, Skip: 1},
	{Op: If, Eff: 1, Skip: 2},
	{Op: If, Eff: 2, Skip: 1},
}

// BranchWellFormed keeps the programs whose reading is unambiguous: every If
// region ends inside the program and nests inside any enclosing region;
// each effect is requested at most once, awaited at most once and only after
// its request, never inside a region; and an If reads only an effect already
// awaited.
func BranchWellFormed(p Program) bool {
	var req, awaited [nEff]bool
	var ends []int // enclosing region ends
	for i, in := range p {
		for len(ends) > 0 && ends[len(ends)-1] <= i {
			ends = ends[:len(ends)-1]
		}
		switch in.Op {
		case Req:
			if req[in.Eff] || len(ends) > 0 {
				return false
			}
			req[in.Eff] = true
		case Await:
			if !req[in.Eff] || awaited[in.Eff] || len(ends) > 0 {
				return false
			}
			awaited[in.Eff] = true
		case If:
			end := i + 1 + int(in.Skip)
			if !awaited[in.Eff] || end > len(p) || len(ends) > 0 && end > ends[len(ends)-1] {
				return false
			}
			ends = append(ends, end)
		}
	}
	return true
}

// BranchPrograms enumerates the well-formed branching programs of length
// 1..maxLen that contain at least one If.
func BranchPrograms(maxLen int) []Program {
	var out []Program
	var rec func(p Program)
	rec = func(p Program) {
		if len(p) > 0 && BranchWellFormed(p) {
			for _, in := range p {
				if in.Op == If {
					out = append(out, append(Program(nil), p...))
					break
				}
			}
		}
		if len(p) == maxLen {
			return
		}
		for _, in := range BranchAlphabet {
			rec(append(p, in))
		}
	}
	rec(nil)
	return out
}

// BranchEdits returns the well-formed single edits of p (substitute, insert
// or delete one instruction), up to maxLen instructions.
func BranchEdits(p Program, maxLen int) []Program {
	return editsWith(p, maxLen, BranchAlphabet, BranchWellFormed)
}

func editsWith(p Program, maxLen int, alphabet []Instr, wellFormed func(Program) bool) []Program {
	seen := map[string]bool{p.String(): true}
	var out []Program
	add := func(q Program) {
		if len(q) == 0 || len(q) > maxLen || seen[q.String()] || !wellFormed(q) {
			return
		}
		seen[q.String()] = true
		out = append(out, q)
	}
	for i := range p {
		for _, in := range alphabet {
			q := append(Program(nil), p...)
			q[i] = in
			add(q)
		}
		add(append(append(Program(nil), p[:i]...), p[i+1:]...))
	}
	for i := 0; i <= len(p); i++ {
		for _, in := range alphabet {
			add(append(append(append(Program(nil), p[:i]...), in), p[i:]...))
		}
	}
	return out
}

// SliceExample is a retained pair of residuals.
type SliceExample struct {
	Src, Dst string
	PC, PC2  int
}

// SliceReport is the outcome of the branching family.
type SliceReport struct {
	MaxLen   int
	Programs int
	Pairs    int
	// Checks counts (pair, pc, pc2) triples.
	Checks int
	// ResidualHolds counts triples where (R) holds by the oracle.
	ResidualHolds int
	// SliceAccepts counts triples the slice check accepts.
	SliceAccepts int
	// Unsound counts triples the slice check accepts where (R) fails.
	Unsound int
	// Incomplete counts triples where (R) holds and the slice check refuses.
	Incomplete int
	// StraightLineUnsound counts triples where Phase 5A's straight-line
	// comparison (protocol) accepts and (R) fails.
	StraightLineUnsound int
	Examples            map[string]SliceExample
}

// RunSliceFamily checks every residual pair of every program and its single
// edits.
func RunSliceFamily(maxLen int) SliceReport {
	rep := SliceReport{MaxLen: maxLen, Examples: map[string]SliceExample{}}
	keep := func(kind string, e SliceExample) {
		if old, ok := rep.Examples[kind]; !ok || len(e.Src)+len(e.Dst) < len(old.Src)+len(old.Dst) {
			rep.Examples[kind] = e
		}
	}
	progs := BranchPrograms(maxLen)
	rep.Programs = len(progs)
	for _, src := range progs {
		for _, dst := range BranchEdits(src, maxLen+1) {
			rep.Pairs++
			for pc := 0; pc <= len(src); pc++ {
				for pc2 := 0; pc2 <= len(dst); pc2++ {
					rep.Checks++
					r := ResidualOracle(src, pc, dst, pc2)
					sl := SliceCheck(src, pc, dst, pc2)
					e := SliceExample{Src: src.String(), Dst: dst.String(), PC: pc, PC2: pc2}
					if r {
						rep.ResidualHolds++
					}
					if sl {
						rep.SliceAccepts++
					}
					if sl && !r {
						rep.Unsound++
						keep("unsound", e)
					}
					if r && !sl {
						rep.Incomplete++
						keep("incomplete", e)
					}
					if protocol(src, pc) == protocol(dst, pc2) && !r {
						rep.StraightLineUnsound++
						keep("straight_line_unsound", e)
					}
				}
			}
		}
	}
	return rep
}

// Kinds lists the example kinds in order.
func (r SliceReport) Kinds() []string {
	var ks []string
	for k := range r.Examples {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
