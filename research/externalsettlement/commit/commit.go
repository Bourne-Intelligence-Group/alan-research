// Package commit is a bounded model of how a settlement is recorded and used:
// crashes before and after the commit, two reconcilers at once, repeated and
// misplaced evidence, a person's word, and what the program does next.
//
// The sibling package knowledge asks which conclusions evidence supports. Here
// the provider is one that supports both conclusions (it can close a key), so
// everything that goes wrong comes from the store or from a broken assumption.
// The program wants the effect once: after "not applied" it makes a new call
// under a new key.
//
// It imports nothing from the executor or from other research packages.
package commit

import "slices"

// Rules are the store's rules. The zero value has them all. Each field drops one.
type Rules struct {
	Unbound       bool // C1: evidence settles the current call, whichever it is about
	UnusableIsNo  bool // C2: "executed" with an unusable result settles as not applied
	ActFirst      bool // C3: the program acts on a settlement before it is committed
	SplitCommit   bool // C4: settlement and observation in two commits, and nobody repeats the second
	CheckThenAct  bool // C5: two transactions, one to check and one to write
	LastWins      bool // C6: later evidence replaces the settlement
	Forget        bool // C7: contradictions are not retained
	SendAfter     bool // C8: a settled call may still be sent again
	ReleaseIsNo   bool // C9: the program treats a release as "not applied"
	WordIsFact    bool // C10: a person's word settles
	Twice         bool // settle only on two pieces of evidence that agree
	CountsRepeats bool // C11: with Twice, a repeated delivery counts again
}

// World holds what may go wrong. Counts are budgets.
type World struct {
	Crashes, Lies, Repeats int8
	Restore                bool // the provider is restored from a backup, once
	Person                 bool // a person may state what they believe, which may be wrong
	Release                bool // an operator may release a call
}

type mark uint8

const (
	open mark = iota
	applied
	notApplied
	released
)

type place uint8

const (
	nowhere place = iota // the provider holds nothing under the key
	did
	didBad // executed, and the result does not fit the declared output
	declined
	closed
)

const calls = 3

// call is one external call, with its own key.
type call struct {
	Sent      bool  // recorded, then sent
	Net       bool  // on the network
	Held      place // at the provider
	Mark      mark  // the settlement in the store
	Told      mark  // the observation that the program can read
	Contested bool
	Yes, No   int8 // distinct pieces of evidence, for Twice
}

// paper is one piece of evidence in the memory of a reconciler.
type paper struct {
	Full    bool
	Call    int8
	Says    place
	Copy    bool // the same delivery as an earlier one
	Checked bool // CheckThenAct: the check has passed
}

type state struct {
	C        [calls]call
	Cur      int8
	Mem      [2]paper // two reconcilers
	Exec     int8
	Extra    int8        // requests that left without a record
	Vol      bool        // ActFirst: the program acted and nothing is committed
	Owed     [calls]bool // SplitCommit: the second commit is still to come, known only in memory
	Crashes  int8
	Lies     int8
	Repeats  int8
	Restored bool
	Changed  bool // a settlement was replaced
	Hidden   bool // a contradiction left no trace
	Wrong    bool // a settlement was false when it was made, or became false
}

type edge struct {
	name  string
	to    state
	fault bool
}

func opposite(p place) place {
	if p == did || p == didBad {
		return closed
	}
	return did
}

func (r Rules) reads(p place) mark {
	switch p {
	case did:
		return applied
	case didBad:
		if r.UnusableIsNo {
			return notApplied
		}
		return applied
	}
	return notApplied
}

func (s state) next(r Rules, w World) (out []edge) {
	add := func(name string, fault bool, f func(*state)) {
		n := s
		f(&n)
		for i := range n.C {
			c := n.C[i]
			if c.Mark == applied && c.Held != did && c.Held != didBad && !n.Restored || c.Mark == notApplied && (c.Held == did || c.Held == didBad) {
				n.Wrong = true
			}
		}
		out = append(out, edge{name, n, fault})
	}
	for i := range s.C {
		c := s.C[i]
		if !c.Net {
			continue
		}
		add("request "+num(i)+" is lost", true, func(n *state) { n.C[i].Net = false })
		if c.Held == nowhere || c.Held == declined {
			add("request "+num(i)+" is executed", false, func(n *state) { n.C[i].Net, n.C[i].Held = false, did; n.Exec++ })
			add("request "+num(i)+" is executed, unusable result", false, func(n *state) { n.C[i].Net, n.C[i].Held = false, didBad; n.Exec++ })
			add("request "+num(i)+" is declined for good", false, func(n *state) { n.C[i].Net, n.C[i].Held = false, declined })
		} else {
			add("request "+num(i)+" is refused by the key", false, func(n *state) { n.C[i].Net = false })
		}
	}
	if s.Extra > 0 {
		add("an unrecorded request is executed", false, func(n *state) { n.Extra--; n.Exec++ })
	}
	if w.Restore && !s.Restored {
		add("the provider is restored from a backup", true, func(n *state) {
			n.Restored = true
			for i := range n.C {
				n.C[i].Held = nowhere
			}
		})
	}
	// Reconcilers get evidence. Asking closes an unused key in the same step.
	for h := range s.Mem {
		if s.Mem[h].Full || h == 1 && !s.Mem[0].Full {
			continue // the second one matters only beside the first
		}
		for i := range s.C {
			if !s.C[i].Sent {
				continue
			}
			ask := func(n *state) place {
				if n.C[i].Held == nowhere {
					n.C[i].Held = closed
				}
				return n.C[i].Held
			}
			add("evidence about call "+num(i), false, func(n *state) { n.Mem[h] = paper{Full: true, Call: int8(i), Says: ask(n)} })
			if s.Lies < w.Lies {
				add("false evidence about call "+num(i), true, func(n *state) {
					p := n.C[i].Held // a lie changes nothing at the provider
					if p == nowhere {
						p = closed
					}
					n.Mem[h] = paper{Full: true, Call: int8(i), Says: opposite(p)}
					n.Lies++
				})
			}
		}
	}
	if s.Repeats < w.Repeats && s.Mem[0].Full && !s.Mem[1].Full {
		add("the same evidence is delivered again", true, func(n *state) { n.Mem[1] = n.Mem[0]; n.Mem[1].Copy = true; n.Repeats++ })
	}
	for h := range s.Mem {
		s.admit(r, h, add)
	}
	for i, owed := range s.Owed {
		if owed {
			add("second commit: the program can read the settlement of call "+num(i), false, func(n *state) { n.Owed[i] = false; n.C[i].Told = n.C[i].Mark })
		}
	}
	if w.Crashes > s.Crashes {
		add("crash", true, func(n *state) { n.Crashes++; n.Mem = [2]paper{}; n.Vol = false; n.Owed = [calls]bool{} })
	}
	cur := s.C[s.Cur]
	if w.Person && cur.Mark == open && r.WordIsFact {
		add("a person says: call "+num(int(s.Cur))+" did not happen", true, func(n *state) { n.C[n.Cur].Mark, n.C[n.Cur].Told = notApplied, notApplied })
	}
	if w.Release && cur.Mark == open {
		add("an operator releases call "+num(int(s.Cur)), true, func(n *state) { n.C[n.Cur].Mark, n.C[n.Cur].Told = released, released })
	}
	if r.SendAfter && cur.Mark != open && !cur.Net && s.Cur == 0 {
		add("the store sends call "+num(int(s.Cur))+" again", false, func(n *state) { n.C[n.Cur].Net = true })
	}
	if s.Cur+1 < calls && (cur.Told == notApplied || cur.Told == released && r.ReleaseIsNo) {
		add("the program makes call "+num(int(s.Cur)+1), false, func(n *state) { n.Cur++; n.C[n.Cur].Sent, n.C[n.Cur].Net = true, true })
	}
	return out
}

// admit is what a reconciler does with its evidence.
func (s state) admit(r Rules, h int, add func(string, bool, func(*state))) {
	p := s.Mem[h]
	if !p.Full {
		return
	}
	target := p.Call
	if r.Unbound {
		target = s.Cur
	}
	c, says := s.C[target], r.reads(p.Says)
	if r.Twice && c.Mark == open {
		votes := func(n *state) *int8 {
			if says == applied {
				return &n.C[target].Yes
			}
			return &n.C[target].No
		}
		if p.Copy && !r.CountsRepeats {
			add("commit: a repeated delivery adds nothing", false, func(n *state) { n.Mem[h] = paper{} })
			return
		}
		if *votes(&s) == 0 {
			add("commit: first evidence for call "+num(int(target)), false, func(n *state) { *votes(n) = 1; n.Mem[h] = paper{} })
			return
		}
	}
	if r.CheckThenAct && !p.Checked {
		add("reconciler "+num(h)+" checks", false, func(n *state) {
			if c.Mark == open {
				n.Mem[h].Checked = true
			} else {
				n.Mem[h] = paper{}
			}
		})
		return
	}
	if r.ActFirst && c.Mark == open && says == notApplied && !s.Vol && target == s.Cur && s.Cur+1 < calls {
		add("the program acts before the commit", false, func(n *state) { n.Vol = true; n.Extra++ })
	}
	add("commit: call "+num(int(target))+" is "+[]string{"", "applied", "not applied"}[says], false, func(n *state) {
		n.Mem[h] = paper{}
		t := &n.C[target]
		switch {
		case t.Mark == open:
			t.Mark = says
			if r.SplitCommit {
				n.Owed[target] = true
			} else {
				t.Told = says
			}
			if n.Vol && target == n.Cur { // the call it made is recorded only now
				n.Vol = false
				n.Cur++
				n.C[n.Cur].Sent = true
				n.C[n.Cur].Held = did // its request is the unrecorded one
			}
		case t.Mark == released || t.Mark == says:
		case r.LastWins || r.CheckThenAct:
			t.Mark, t.Told, n.Changed = says, says, true
		case r.Forget:
			n.Hidden = true
		default:
			t.Contested = true
		}
	})
}

func num(i int) string { return string(rune('1' + i)) }

func (s state) violation() string {
	switch {
	case s.Exec > 1:
		return "executed twice"
	case s.Changed:
		return "settlement changed"
	case s.Hidden:
		return "contradiction hidden"
	case s.Wrong:
		return "false settlement"
	}
	return ""
}

// over says whether the program has nothing left to wait for.
func (s state) over() bool {
	t := s.C[s.Cur].Told
	return t == applied || t == released || t == notApplied && s.Cur+1 == calls
}

// Result is one exploration.
type Result struct {
	States    int
	Broken    map[string][]string // shortest history to each kind of violation
	Stuck     []string            // shortest history to a state that cannot finish without a fault
	Contested bool
	Once      bool // some finished history executed the effect exactly once
}

// Explore visits every reachable state.
func Explore(r Rules, w World) Result {
	type origin struct {
		from state
		name string
	}
	start := state{}
	start.C[0].Sent, start.C[0].Net = true, true
	seen, order := map[state]origin{start: {}}, []state{start}
	res := Result{Broken: map[string][]string{}}
	path := func(s state) (p []string) {
		for s != start {
			p = append(p, seen[s].name)
			s = seen[s].from
		}
		slices.Reverse(p)
		return p
	}
	back := map[state][]state{} // over steps without faults
	for i := 0; i < len(order); i++ {
		s := order[i]
		if v := s.violation(); v != "" {
			if res.Broken[v] == nil {
				res.Broken[v] = path(s)
			}
			continue
		}
		res.Once = res.Once || s.over() && s.Exec == 1
		for _, c := range s.C {
			res.Contested = res.Contested || c.Contested
		}
		for _, e := range s.next(r, w) {
			if !e.fault {
				back[e.to] = append(back[e.to], s)
			}
			if _, ok := seen[e.to]; !ok {
				seen[e.to] = origin{s, e.name}
				order = append(order, e.to)
			}
		}
	}
	res.States = len(order)
	can, todo := map[state]bool{}, []state{}
	for _, s := range order {
		if s.over() || s.violation() != "" {
			can[s] = true
			todo = append(todo, s)
		}
	}
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, b := range back[s] {
			if !can[b] {
				can[b] = true
				todo = append(todo, b)
			}
		}
	}
	for _, s := range order {
		if !can[s] {
			res.Stuck = path(s)
			break
		}
	}
	return res
}
