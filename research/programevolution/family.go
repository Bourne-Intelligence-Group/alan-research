package programevolution

import (
	"fmt"
	"sort"
	"strings"
)

// Alphabet is the instruction set of the enumerated family's server program.
// Port 1 carries requests of type 1 or 2, port 2 one-way notices of type 1.
// Effect 1 has result schema 1; an await of it under schema 2 models a
// destination version that changed the effect's declared output.
var Alphabet = []Instr{
	{Op: Recv, Port: 1, Type: 1},
	{Op: Recv, Port: 1, Type: 2},
	{Op: Recv, Port: 2, Type: 1},
	{Op: Reply, Type: 1},
	{Op: Reply, Type: 2},
	{Op: Req, Eff: 1, Type: 1},
	{Op: Await, Eff: 1, Type: 1},
	{Op: Await, Eff: 1, Type: 2},
	{Op: Req, Eff: 2, Type: 1},
	{Op: Await, Eff: 2, Type: 1},
}

// Client is the peer a server program was written for: it sends one message
// per receive of the server, in order, then waits for one reply per reply of
// the server.
func Client(server Program) Program {
	var c Program
	for _, in := range server {
		if in.Op == Recv {
			c = append(c, Instr{Op: Send, Port: in.Port, Type: in.Type})
		}
	}
	for _, in := range server {
		if in.Op == Reply {
			c = append(c, Instr{Op: Recv, Port: 0, Type: in.Type})
		}
	}
	return c
}

// FamilyMode is the recording mode of the enumerated family: atomic,
// versioned replay, retry on the current version. The family isolates what
// an upgrade does to a run's meaning; the catalogue varies the mode.
var FamilyMode = Mode{Phase: Atomic, Versioned: true, RetryCurrent: true}

// WellFormed reports whether a server program, run against its own client
// with up to one crash and no upgrade, violates no invariant. Only
// well-formed programs enter the family, so every violation found later is
// caused by an upgrade.
func WellFormed(p Program) bool {
	sc := &Scenario{
		Subjects:   [2]Subject{{Name: "A", Versions: []Program{p}}, {Name: "P", Versions: []Program{Client(p)}}},
		Guards:     []Guard{{Name: "none", Any: true}},
		Mode:       FamilyMode,
		MaxCrashes: 1,
	}
	r := Explore(sc, 0)
	return len(r.Findings[0]) == 0
}

// Programs enumerates the well-formed programs of length 1..maxLen.
func Programs(maxLen int) []Program {
	var out []Program
	var rec func(p Program)
	rec = func(p Program) {
		if len(p) > 0 && WellFormed(p) {
			out = append(out, append(Program(nil), p...))
		}
		if len(p) == maxLen {
			return
		}
		for _, in := range Alphabet {
			rec(append(p, in))
		}
	}
	rec(nil)
	return out
}

// Edits returns the distinct well-formed single edits of p (substitute,
// insert or delete one instruction, or insert or delete one adjacent effect
// call), up to maxLen instructions.
func Edits(p Program, maxLen int) []Program {
	seen := map[string]bool{p.String(): true}
	var out []Program
	add := func(q Program) {
		if len(q) == 0 || len(q) > maxLen || seen[q.String()] {
			return
		}
		seen[q.String()] = true
		if WellFormed(q) {
			out = append(out, q)
		}
	}
	for i := range p {
		for _, in := range Alphabet {
			q := append(Program(nil), p...)
			q[i] = in
			add(q)
		}
		q := append(append(Program(nil), p[:i]...), p[i+1:]...)
		add(q)
	}
	for i := 0; i <= len(p); i++ {
		for _, in := range Alphabet {
			q := append(append(append(Program(nil), p[:i]...), in), p[i:]...)
			add(q)
		}
		// Adding or removing one effect call (a request and its await) is
		// the most common real change, and it is two instructions.
		for _, e := range []uint8{1, 2} {
			call := Program{{Op: Req, Eff: e, Type: 1}, {Op: Await, Eff: e, Type: 1}}
			q := append(append(append(Program(nil), p[:i]...), call...), p[i:]...)
			add(q)
		}
		if i+1 < len(p) && p[i].Op == Req && p[i+1].Op == Await && p[i].Eff == p[i+1].Eff {
			add(append(append(Program(nil), p[:i]...), p[i+2:]...))
		}
	}
	return out
}

// Migrations enumerates every single-point migration from src to dst: each
// source position (including the position before the implicit end step),
// each destination position, with and without carrying owed replies.
func Migrations(src, dst Program) []Migration {
	var out []Migration
	for from := 0; from <= len(src); from++ {
		for to := 0; to <= len(dst); to++ {
			for _, carry := range []bool{true, false} {
				out = append(out, Migration{From: uint8(from), To: uint8(to), Carry: carry})
			}
		}
	}
	return out
}

// Guards for the family. Index order is fixed: reports refer to names.
var (
	Naive      = Guard{Name: "naive", Any: true}
	Hypothesis = Guard{Name: "hypothesis", AtRecv: true, NoOpenEffects: true}
	Sufficient = Guard{Name: "sufficient", AtRecv: true, NoOpenEffects: true, NoUnconsumed: true, Inbox: true, Interface: true, Carry: true, Align: true, Residual: true, Deterministic: true}
	// Minimal drops every condition of Sufficient that no ablation showed
	// to be needed in the family.
	Minimal = Guard{Name: "minimal", Interface: true, Carry: true, Align: true, Residual: true, Deterministic: true}
)

// Ablations returns Sufficient with one condition removed, for each
// condition.
func Ablations() []Guard {
	type flag struct {
		name string
		off  func(*Guard)
	}
	flags := []flag{
		{"at_recv", func(g *Guard) { g.AtRecv = false }},
		{"no_open_effects", func(g *Guard) { g.NoOpenEffects = false }},
		{"no_unconsumed", func(g *Guard) { g.NoUnconsumed = false }},
		{"inbox", func(g *Guard) { g.Inbox = false }},
		{"interface", func(g *Guard) { g.Interface = false }},
		{"carry", func(g *Guard) { g.Carry = false }},
		{"align", func(g *Guard) { g.Align = false }},
		{"residual", func(g *Guard) { g.Residual = false }},
	}
	var out []Guard
	for _, f := range flags {
		g := Sufficient
		g.Name = "sufficient-without-" + f.name
		f.off(&g)
		out = append(out, g)
	}
	return out
}

// MinimalAblations returns Minimal with one condition removed, for each
// condition.
func MinimalAblations() []Guard {
	offs := []struct {
		name string
		off  func(*Guard)
	}{
		{"interface", func(g *Guard) { g.Interface = false }},
		{"carry", func(g *Guard) { g.Carry = false }},
		{"align", func(g *Guard) { g.Align = false }},
		{"residual", func(g *Guard) { g.Residual = false }},
	}
	var out []Guard
	for _, o := range offs {
		g := Minimal
		g.Name = "minimal-without-" + o.name
		o.off(&g)
		out = append(out, g)
	}
	return out
}

// FamilyGuards is the guard list evaluated on every family scenario.
func FamilyGuards() []Guard {
	gs := append([]Guard{Naive, Hypothesis, Sufficient, Minimal}, Ablations()...)
	return append(gs, MinimalAblations()...)
}

// Example is a retained counterexample: the scenario and the event path.
type Example struct {
	V1, V2    string
	Migration string
	Path      []string
}

// GuardSummary aggregates one guard over a family.
type GuardSummary struct {
	Guard string
	// Scenarios is the number of scenarios in which the guard admitted at
	// least one upgrade.
	Scenarios int
	// Violating is the number of those with at least one violation.
	Violating int
	// Kinds counts violating scenarios per violation kind.
	Kinds map[string]int
	// Examples keeps the shortest counterexample per kind.
	Examples map[string]Example
}

// FamilyReport is the outcome of a family run.
type FamilyReport struct {
	MaxLen    int
	Programs  int
	Pairs     int
	Scenarios int
	States    int
	Truncated int
	Guards    []GuardSummary
}

// RunFamily enumerates (v1, v2, migration) for well-formed v1 of length up
// to maxLen and their well-formed single edits v2, and explores each.
func RunFamily(maxLen int) FamilyReport {
	guards := FamilyGuards()
	rep := FamilyReport{MaxLen: maxLen}
	sums := make([]GuardSummary, len(guards))
	for i, g := range guards {
		sums[i] = GuardSummary{Guard: g.Name, Kinds: map[string]int{}, Examples: map[string]Example{}}
	}
	progs := Programs(maxLen)
	rep.Programs = len(progs)
	for _, v1 := range progs {
		for _, v2 := range Edits(v1, maxLen+2) {
			rep.Pairs++
			for _, m := range Migrations(v1, v2) {
				sc := &Scenario{
					Name:       fmt.Sprintf("%s->%s %s", v1, v2, m),
					Subjects:   [2]Subject{{Name: "A", Versions: []Program{v1, v2}}, {Name: "P", Versions: []Program{Client(v1)}}},
					Steps:      []Step{{{Run: 0, From: 0, To: 1, Mig: m}}},
					Guards:     guards,
					Mode:       FamilyMode,
					MaxCrashes: 1,
				}
				r := Explore(sc, 200000)
				rep.Scenarios++
				rep.States += r.States
				if r.Truncated {
					rep.Truncated++
				}
				for gi := range guards {
					if r.Upgrades[gi] == 0 {
						continue
					}
					s := &sums[gi]
					s.Scenarios++
					if len(r.Findings[gi]) > 0 {
						s.Violating++
					}
					for kind, f := range r.Findings[gi] {
						s.Kinds[kind]++
						if e, ok := s.Examples[kind]; !ok || len(f.Path) < len(e.Path) {
							s.Examples[kind] = Example{V1: v1.String(), V2: v2.String(), Migration: m.String(), Path: f.Path}
						}
					}
				}
			}
		}
	}
	rep.Guards = sums
	return rep
}

// Text renders a family report.
func (r FamilyReport) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "family maxLen=%d programs=%d pairs=%d scenarios=%d states=%d truncated=%d\n", r.MaxLen, r.Programs, r.Pairs, r.Scenarios, r.States, r.Truncated)
	for _, g := range r.Guards {
		fmt.Fprintf(&b, "%-34s admitting=%6d violating=%6d", g.Guard, g.Scenarios, g.Violating)
		var kinds []string
		for k := range g.Kinds {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, k := range kinds {
			fmt.Fprintf(&b, " %s=%d", k, g.Kinds[k])
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Guards of the derived-transition check (I130). Derived is the production
// design's admission rule: re-execution plus the residual protocol.
// DerivedOnly drops the residual protocol, to show what derivation alone
// does not establish.
var (
	Derived     = Guard{Name: "derived", Derived: true, Residual: true, Deterministic: true}
	DerivedOnly = Guard{Name: "derived-without-residual", Derived: true, Deterministic: true}
)

// DerivedReport is the outcome of the derived-transition family.
type DerivedReport struct {
	MaxLen    int
	Programs  int
	Pairs     int
	Scenarios int
	States    int
	Truncated int
	Guards    []GuardSummary
	// Points counts (pair, source position) points. MinimalPoints is the
	// number at which the Phase 5A minimal guard admits some single-point
	// upgrade (any destination position, carrying obligations);
	// DerivedPoints the number at which the derived guard admits one; Both
	// the number at which both do. Minimal admits alignment up to a
	// permutation of the past, so DerivedPoints <= MinimalPoints measures
	// what the stricter production rule refuses.
	Points, MinimalPoints, DerivedPoints, Both int
}

// RunDerivedFamily enumerates the same pairs as RunFamily. For each source
// position it explores every Derive migration (each destination position)
// under the derived guards, and every carrying Keep migration under Minimal.
func RunDerivedFamily(maxLen int) DerivedReport {
	guards := []Guard{Derived, DerivedOnly, Minimal}
	rep := DerivedReport{MaxLen: maxLen}
	sums := make([]GuardSummary, len(guards))
	for i, g := range guards {
		sums[i] = GuardSummary{Guard: g.Name, Kinds: map[string]int{}, Examples: map[string]Example{}}
	}
	progs := Programs(maxLen)
	rep.Programs = len(progs)
	for _, v1 := range progs {
		for _, v2 := range Edits(v1, maxLen+2) {
			rep.Pairs++
			for from := 0; from <= len(v1); from++ {
				rep.Points++
				var minimalHere, derivedHere bool
				for to := 0; to <= len(v2); to++ {
					for _, m := range []Migration{
						{From: uint8(from), To: uint8(to), Xform: Derive},
						{From: uint8(from), To: uint8(to), Carry: true},
					} {
						sc := &Scenario{
							Name:       fmt.Sprintf("%s->%s %s", v1, v2, m),
							Subjects:   [2]Subject{{Name: "A", Versions: []Program{v1, v2}}, {Name: "P", Versions: []Program{Client(v1)}}},
							Steps:      []Step{{{Run: 0, From: 0, To: 1, Mig: m}}},
							Guards:     guards,
							Mode:       FamilyMode,
							MaxCrashes: 1,
						}
						r := Explore(sc, 200000)
						rep.Scenarios++
						rep.States += r.States
						if r.Truncated {
							rep.Truncated++
						}
						if r.Upgrades[0] > 0 {
							derivedHere = true
						}
						if r.Upgrades[2] > 0 {
							minimalHere = true
						}
						for gi := range guards {
							if r.Upgrades[gi] == 0 {
								continue
							}
							s := &sums[gi]
							s.Scenarios++
							if len(r.Findings[gi]) > 0 {
								s.Violating++
							}
							for kind, f := range r.Findings[gi] {
								s.Kinds[kind]++
								if e, ok := s.Examples[kind]; !ok || len(f.Path) < len(e.Path) {
									s.Examples[kind] = Example{V1: v1.String(), V2: v2.String(), Migration: m.String(), Path: f.Path}
								}
							}
						}
					}
				}
				if minimalHere {
					rep.MinimalPoints++
				}
				if derivedHere {
					rep.DerivedPoints++
				}
				if minimalHere && derivedHere {
					rep.Both++
				}
			}
		}
	}
	rep.Guards = sums
	return rep
}

// Text renders a derived-family report.
func (r DerivedReport) Text() string {
	f := FamilyReport{MaxLen: r.MaxLen, Programs: r.Programs, Pairs: r.Pairs, Scenarios: r.Scenarios, States: r.States, Truncated: r.Truncated, Guards: r.Guards}
	return f.Text() + fmt.Sprintf("points=%d minimal=%d derived=%d both=%d\n", r.Points, r.MinimalPoints, r.DerivedPoints, r.Both)
}
