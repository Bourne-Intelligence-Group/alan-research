package supervisedwait

import (
	"fmt"
	"strings"
	"testing"
)

// Question B: can the store decide that open runs can never progress?
//
// Two peers A and B run straight-line scripts of at most two instructions.
// Optionally a supervisor S runs the fixed script "await B terminal, retry B,
// await B terminal", as a supervisor written with author's AwaitTerminal and
// RequestLifecycle does. The model enumerates every pair of scripts, explores
// every interleaving of program steps and effect answers (no operator), and
// computes ground truth by search: an open run is dead in a state if no path
// from that state contains a step by it. Each candidate detector sees only the
// state, as a store query would, and must report exactly the dead runs.

// Instructions.
const (
	opSend   = 's' // send(o) to the other peer; refused if its current run is not open
	opRecv   = 'r' // receive(o) from the other peer; blocks until such a message is queued
	opEffect = 'e' // await an effect; the world may answer at any time, or never
	opFail   = 'f' // fail: the run becomes terminal "failed"
	opWait   = 'T' // supervisor: await B's terminal outcome
	opRetry  = 'R' // supervisor: retry B if it failed (refused otherwise)
)

// Run status.
const (
	open = iota
	succeeded
	failed
)

type ins struct{ Op, O byte } // O is the obligation, 'q' or 'a', for send and receive

type prog []ins

func (p prog) String() string {
	var b strings.Builder
	for i, x := range p {
		if i > 0 {
			b.WriteByte(' ')
		}
		switch x.Op {
		case opSend:
			fmt.Fprintf(&b, "send(%c)", x.O)
		case opRecv:
			fmt.Fprintf(&b, "recv(%c)", x.O)
		case opEffect:
			b.WriteString("effect")
		case opFail:
			b.WriteString("fail")
		case opWait:
			b.WriteString("await-terminal(B)")
		case opRetry:
			b.WriteString("retry(B)")
		}
	}
	if b.Len() == 0 {
		return "end"
	}
	return b.String()
}

type subj struct {
	Gen, PC, Status int8
	Inbox           [2]int8 // queued messages from the other peer, by obligation q, a
}

type scenario struct {
	Scripts [3]prog // A, B, S (S empty when there is no supervisor)
	HasSup  bool
}

type world [3]subj

const (
	A = 0
	B = 1
	S = 2
)

func peer(i int) int { return 1 - i }

func obl(o byte) int {
	if o == 'q' {
		return 0
	}
	return 1
}

var supScript = prog{{opWait, 0}, {opRetry, 0}, {opWait, 0}}

// move is one transition and the subject that stepped.
type move struct {
	who  int
	next world
}

func (sc scenario) subjects() int {
	if sc.HasSup {
		return 3
	}
	return 2
}

func (sc scenario) moves(w world) []move {
	var out []move
	for i := 0; i < sc.subjects(); i++ {
		x := w[i]
		if x.Status != open {
			continue
		}
		p := sc.Scripts[i]
		if int(x.PC) == len(p) {
			n := w
			n[i].Status = succeeded
			out = append(out, move{i, n})
			continue
		}
		in := p[x.PC]
		n := w
		switch in.Op {
		case opSend:
			if w[peer(i)].Status == open {
				n[peer(i)].Inbox[obl(in.O)]++
			}
			n[i].PC++
			out = append(out, move{i, n})
		case opRecv:
			if x.Inbox[obl(in.O)] > 0 {
				n[i].Inbox[obl(in.O)]--
				n[i].PC++
				out = append(out, move{i, n})
			}
		case opEffect:
			// The world answers; the run moves on. It may also never answer,
			// which is the absence of this move.
			n[i].PC++
			out = append(out, move{i, n})
		case opFail:
			n[i].Status = failed
			out = append(out, move{i, n})
		case opWait:
			if w[B].Status != open {
				n[i].PC++
				out = append(out, move{i, n})
			}
		case opRetry:
			if w[B].Status == failed {
				// A new generation: initial state, its own empty inbox.
				n[B] = subj{Gen: w[B].Gen + 1}
			}
			n[i].PC++
			out = append(out, move{i, n})
		}
	}
	return out
}

// truth explores every reachable state and returns, for each, which open
// subjects are dead (never step again on any path).
func (sc scenario) truth() (states []world, dead []([3]bool)) {
	start := world{}
	index := map[world]int{start: 0}
	states = []world{start}
	var succ [][]move
	for i := 0; i < len(states); i++ {
		ms := sc.moves(states[i])
		succ = append(succ, ms)
		for _, m := range ms {
			if _, ok := index[m.next]; !ok {
				index[m.next] = len(states)
				states = append(states, m.next)
			}
		}
	}
	// canStep[i][s]: some path from s contains a step by i. Least fixpoint.
	can := make([][3]bool, len(states))
	for changed := true; changed; {
		changed = false
		for s, ms := range succ {
			for _, m := range ms {
				t := index[m.next]
				for i := 0; i < 3; i++ {
					if !can[s][i] && (m.who == i || can[t][i]) {
						can[s][i] = true
						changed = true
					}
				}
			}
		}
	}
	dead = make([][3]bool, len(states))
	for s, w := range states {
		for i := 0; i < sc.subjects(); i++ {
			dead[s][i] = w[i].Status == open && !can[s][i]
		}
	}
	return states, dead
}

type detector struct {
	name string
	run  func(sc scenario, w world) [3]bool
}

// enabled reports whether subject i has a move now (an effect counts: the
// world may answer).
func (sc scenario) enabled(w world, i int) bool {
	for _, m := range sc.moves(w) {
		if m.who == i {
			return true
		}
	}
	return false
}

func noDetector(scenario, world) [3]bool { return [3]bool{} }

// twoCycle reports two peers that each wait for a message the other has not
// queued.
func twoCycle(sc scenario, w world) [3]bool {
	var d [3]bool
	for _, i := range []int{A, B} {
		j := peer(i)
		if blockedRecv(sc, w, i) && blockedRecv(sc, w, j) {
			d[i] = true
		}
	}
	return d
}

func blockedRecv(sc scenario, w world, i int) bool {
	x := w[i]
	p := sc.Scripts[i]
	return x.Status == open && int(x.PC) < len(p) && p[x.PC].Op == opRecv && x.Inbox[obl(p[x.PC].O)] == 0
}

// terminalFinal treats a terminal peer as one that never sends again, and
// closes over waiting chains. It ignores supervisors.
func terminalFinal(sc scenario, w world) [3]bool {
	var d [3]bool
	for changed := true; changed; {
		changed = false
		for i := 0; i < sc.subjects(); i++ {
			if d[i] || w[i].Status != open || sc.enabled(w, i) {
				continue
			}
			p := sc.Scripts[i]
			in := p[w[i].PC]
			var stuck bool
			switch in.Op {
			case opRecv:
				j := peer(i)
				stuck = w[j].Status != open || d[j] || blockedRecv(sc, w, j) && blockedRecv(sc, w, i)
			case opWait:
				stuck = d[B]
			}
			if stuck {
				d[i] = true
				changed = true
			}
		}
	}
	return d
}

// liveness is the selected detector: a least fixpoint of runs that may still
// step, computed from the retained programs, positions, inboxes, statuses and
// supervision declarations only. Everything not shown live is reported.
//
//   - A run with a move now is live. A run awaiting an effect is live: the
//     world may answer.
//   - A run blocked on receive(o) from P is live if P may still send o to it:
//     P's current run is open and live and the rest of its script contains
//     send(o); or P is revivable and its script contains send(o).
//   - P is revivable if its supervisor is live, the rest of the supervisor's
//     script contains a retry of P, and P has failed or is live and the rest
//     of its script contains fail.
//   - A supervisor blocked awaiting P's terminal outcome is live if P is live.
func liveness(sc scenario, w world) [3]bool {
	var live [3]bool
	n := sc.subjects()
	rest := func(i int, op, o byte) bool {
		p := sc.Scripts[i]
		for k := int(w[i].PC); k < len(p); k++ {
			if p[k].Op == op && (o == 0 || p[k].O == o) {
				return true
			}
		}
		return false
	}
	has := func(i int, op, o byte) bool {
		for _, x := range sc.Scripts[i] {
			if x.Op == op && x.O == o {
				return true
			}
		}
		return false
	}
	for i := 0; i < n; i++ {
		live[i] = w[i].Status == open && sc.enabled(w, i)
	}
	revivable := func(j int) bool {
		if !sc.HasSup || j != B || !live[S] || !rest(S, opRetry, 0) {
			return false
		}
		return w[B].Status == failed || w[B].Status == open && live[B] && rest(B, opFail, 0)
	}
	for changed := true; changed; {
		changed = false
		for i := 0; i < n; i++ {
			if live[i] || w[i].Status != open {
				continue
			}
			in := sc.Scripts[i][w[i].PC]
			var l bool
			switch in.Op {
			case opRecv:
				j := peer(i)
				l = w[j].Status == open && live[j] && rest(j, opSend, in.O) || revivable(j) && has(j, opSend, in.O)
			case opWait:
				l = live[B]
			}
			if l {
				live[i] = true
				changed = true
			}
		}
	}
	var d [3]bool
	for i := 0; i < n; i++ {
		d[i] = w[i].Status == open && !live[i]
	}
	return d
}

// precise is the selected detector. It refines liveness by walking each
// run's remaining straight-line script: a later send counts only if every
// instruction before it can pass. A receive passes if the messages already
// queued plus an upper bound on those the peer may still send exceed what
// earlier receives consume; an effect passes (the world may answer); fail
// stops the walk. A
// revived generation walks its script from the start with an empty inbox.
// mayTerm (the run may reach a terminal outcome) feeds supervisors' waits and
// revival. All three predicates grow together to a least fixpoint, so each
// over-approximates what can happen: a run is reported only if no path lets
// it step.
func precise(sc scenario, w world) [3]bool {
	n := sc.subjects()
	var maySend [2][2]int8 // maySend[j][o]: at most how many o subject j may still admit to its peer
	var mayTerm [2]bool    // the peer's current run may become terminal
	var supLive bool
	var mayFail [2]bool
	// walk returns what a run can still do from position pc with the given
	// inbox: which obligations it may send, and whether it may fail or end.
	walk := func(i int, pc int8, inbox [2]int8) (sends [2]int8, fails, ends bool) {
		p := sc.Scripts[i]
		var used [2]int8
		for k := int(pc); k < len(p); k++ {
			switch x := p[k]; x.Op {
			case opSend:
				sends[obl(x.O)]++
			case opRecv:
				o := obl(x.O)
				if inbox[o]+maySend[peer(i)][o] <= used[o] {
					return sends, false, false
				}
				used[o]++
			case opFail:
				return sends, true, false
			}
		}
		return sends, false, true
	}
	revivable := func(j int) bool {
		return sc.HasSup && j == B && supLive && (w[B].Status == failed || mayFail[B])
	}
	for changed := true; changed; {
		changed = false
		set := func(b *bool, v bool) {
			if v && !*b {
				*b = true
				changed = true
			}
		}
		add := func(c *int8, v int8) {
			if v > *c {
				*c = v
				changed = true
			}
		}
		for j := 0; j < 2; j++ {
			if w[j].Status == open {
				sends, fails, ends := walk(j, w[j].PC, w[j].Inbox)
				if revivable(j) {
					fresh, _, _ := walk(j, 0, [2]int8{})
					sends[0] += fresh[0]
					sends[1] += fresh[1]
				}
				add(&maySend[j][0], sends[0])
				add(&maySend[j][1], sends[1])
				set(&mayFail[j], fails)
				set(&mayTerm[j], fails || ends)
			}
			if w[j].Status == failed && revivable(j) {
				fresh, _, _ := walk(j, 0, [2]int8{})
				add(&maySend[j][0], fresh[0])
				add(&maySend[j][1], fresh[1])
			}
		}
		if sc.HasSup && w[S].Status == open {
			// The supervisor's script: await B terminal, retry, await B terminal.
			// It may still act (and retry) if it is at the retry, or at a wait
			// that B may satisfy.
			pc := int(w[S].PC)
			switch {
			case pc == len(supScript):
				set(&supLive, true)
			case supScript[pc].Op == opRetry:
				set(&supLive, true)
			case pc == 0:
				set(&supLive, w[B].Status != open || mayTerm[B])
			}
		}
	}
	var d [3]bool
	for i := 0; i < n; i++ {
		if w[i].Status != open || sc.enabled(w, i) {
			continue
		}
		in := sc.Scripts[i][w[i].PC]
		switch in.Op {
		case opRecv:
			d[i] = maySend[peer(i)][obl(in.O)] == 0
		case opWait:
			d[i] = !(w[B].Status != open || mayTerm[B])
		}
	}
	return d
}

var detectors = []detector{
	{"D1 none (today)", noDetector},
	{"D2 two-cycle of blocked receives", twoCycle},
	{"D3 terminal peers never send (ignores supervisors)", terminalFinal},
	{"D4 liveness fixpoint, any later send counts", liveness},
	{"D5 selected: liveness fixpoint over reachable script positions", precise},
}

func scripts() []prog {
	alphabet := []ins{{opSend, 'q'}, {opSend, 'a'}, {opRecv, 'q'}, {opRecv, 'a'}, {opEffect, 0}, {opFail, 0}}
	out := []prog{{}}
	for _, x := range alphabet {
		out = append(out, prog{x})
		for _, y := range alphabet {
			out = append(out, prog{x, y})
		}
	}
	return out
}

type finding struct {
	scenario scenario
	state    world
	subject  int
}

func (f finding) String() string {
	names := "ABS"
	s := fmt.Sprintf("A: %v; B: %v", f.scenario.Scripts[A], f.scenario.Scripts[B])
	if f.scenario.HasSup {
		s += "; S: " + supScript.String()
	}
	return fmt.Sprintf("%s; state %v; run %c", s, f.state, names[f.subject])
}

func TestDetectors(t *testing.T) {
	ps := scripts()
	type tally struct {
		falseReports, misses  int
		firstFalse, firstMiss *finding
	}
	results := make([]tally, len(detectors))
	var scenarios, states, deadRuns int
	for _, sup := range []bool{false, true} {
		for _, a := range ps {
			for _, b := range ps {
				sc := scenario{Scripts: [3]prog{a, b, nil}, HasSup: sup}
				if sup {
					sc.Scripts[S] = supScript
				}
				scenarios++
				ws, dead := sc.truth()
				states += len(ws)
				for s, w := range ws {
					for i := 0; i < sc.subjects(); i++ {
						if dead[s][i] {
							deadRuns++
						}
					}
					for k, d := range detectors {
						got := d.run(sc, w)
						for i := 0; i < sc.subjects(); i++ {
							f := finding{sc, w, i}
							switch {
							case got[i] && !dead[s][i]:
								results[k].falseReports++
								if results[k].firstFalse == nil {
									results[k].firstFalse = &f
								}
							case !got[i] && dead[s][i]:
								results[k].misses++
								if results[k].firstMiss == nil {
									results[k].firstMiss = &f
								}
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d scenarios, %d states, %d dead (state, run) pairs", scenarios, states, deadRuns)
	for k, d := range detectors {
		r := results[k]
		t.Logf("%s: %d false reports, %d misses", d.name, r.falseReports, r.misses)
		if r.firstFalse != nil {
			t.Logf("  first false report: %v", r.firstFalse)
		}
		if r.firstMiss != nil {
			t.Logf("  first miss: %v", r.firstMiss)
		}
	}
	// Expectations.
	if results[0].misses == 0 {
		t.Error("D1: no dead runs exist, so the family is too small")
	}
	if results[1].falseReports != 0 || results[1].misses == 0 {
		t.Error("D2: expected sound but incomplete")
	}
	if results[2].falseReports == 0 {
		t.Error("D3: expected a false report once a supervisor can retry a terminal peer")
	}
	if results[3].falseReports != 0 || results[3].misses == 0 {
		t.Error("D4: expected sound but incomplete")
	}
	if results[4].falseReports != 0 || results[4].misses != 0 {
		t.Errorf("D5: selected detector made %d false reports and %d misses", results[4].falseReports, results[4].misses)
	}
}
