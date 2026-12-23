// Package knowledge computes what a store can know about one external call whose
// answer was lost, and which settlements that knowledge justifies.
//
// It differs from the parent package in kind. The parent checks a fixed set of
// rules. This package has no rules: it enumerates every external history that
// agrees with the retained evidence (the view) and asks what is true in all of
// them. Rules and policies are then compared with that answer.
//
// It imports nothing from the executor or from other research packages.
package knowledge

// Provider is what a provider offers and promises. The zero value offers
// nothing (class 1).
type Provider struct {
	Lookup    bool // answers a read by key
	Tentative bool // what a read says can still change (class 2)
	Lag       bool // a read may miss a recent write
	Receipts  bool // pushes a receipt after the effect; it may be lost
	Closes    bool // ends the key by itself at some time and says so
	Fence     bool // ends the key on request, in one step with the check
	Keys      bool // executes a key at most once while it keeps the key
	Keep      int8 // ticks a record is kept at least; 0 = for ever
	People    bool // a person can state the outcome
	Drops     bool // work that has begun may end without an effect and without a record
}

// Assume is the trust the store places in the rest of the world. The zero value
// trusts nothing about time and has no failing assumption.
type Assume struct {
	Life     int8 // a request arrives within this many ticks or never; 0 = any time
	Clock    bool // the store sees every tick
	Truthful bool // a person's statement is true
	Lies     int8 // this many answers of the provider may be false
	Restore  bool // the provider may lose its records once
	Reused   bool // the key may already hold a request with other content
	Stray    bool // evidence about another call may reach the store
	Unbound  bool // the store does not notice that it is about another call
}

type record uint8

const (
	none record = iota
	working
	done
	failed
	other
	closed
)

const (
	maxCopies = 3
	maxTicks  = 5
)

// World is the part of the state that the store cannot see.
type World struct {
	Unsent   bool            // recorded, and the bytes have not left the host
	Left     bool            // some copy has left the host
	Net      [maxCopies]int8 // age+1 of each copy on the network, 0 = no copy
	Rec      record          // what the provider holds under the key
	Age      int8            // of the record, capped
	Bad      bool            // the effect's result does not fit the declared output
	Exec     int8            // times the effect was executed
	Again    bool            // the store has sent the call again
	Pending  int8            // arrivals since then that have not been answered
	Restored bool
	Lied     int8
}

// Items of evidence, as they stand in a view.
const (
	tick       = '.' // the clock moved on
	absent     = '-' // nothing under this key
	processing = 'p'
	seemsDone  = 'q' // reported as done, may still change
	seemsNot   = 'd' // reported as declined, may still change
	isDone     = 'a' // executed, with a usable result
	isDoneBad  = 'b' // executed, and the result does not fit the output
	isFailed   = 'f' // declined for good
	isClosed   = 'c' // the provider will refuse this key from now on
	mismatch   = 'm' // the key holds a request with other content
	refused    = 'R' // this one request was not executed
	resent     = 'S' // the store sent the call again
	strayDone  = 'o' // another call was executed
	strayNot   = 'x' // another call was not
	saysDone   = 'Y' // a person says that it happened
	saysNot    = 'N' // a person says that it did not and will not
)

// step is one edge. Item is what the store retains, or 0. Fault marks steps that
// have to stop before progress is promised.
type step struct {
	name  string
	to    World
	item  byte
	fault bool
}

func sorted(n [maxCopies]int8) [maxCopies]int8 {
	for i := 1; i < maxCopies; i++ {
		for j := i; j > 0 && n[j] > n[j-1]; j-- {
			n[j], n[j-1] = n[j-1], n[j]
		}
	}
	return n
}

func (w World) copies() (n int) {
	for _, a := range w.Net {
		if a > 0 {
			n++
		}
	}
	return n
}

// environment lists the steps that need no action by the store.
func (w World) environment(p Provider, a Assume) (out []step) {
	add := func(name string, item byte, fault bool, f func(*World)) {
		n := w
		f(&n)
		n.Net = sorted(n.Net)
		out = append(out, step{name, n, item, fault})
	}
	if w.Unsent {
		add("the bytes leave the host", 0, false, func(n *World) { n.Unsent, n.Left, n.Net[maxCopies-1] = false, true, 1 })
		add("the host dies before sending", 0, true, func(n *World) { n.Unsent = false })
	}
	for i, age := range w.Net {
		if age == 0 || i > 0 && w.Net[i-1] == age {
			continue // the same as the copy before it
		}
		add("a request is lost", 0, true, func(n *World) { n.Net[i] = 0 })
		if p.Keys {
			add("a request is refused before execution", 0, true, func(n *World) { n.Net[i] = 0 })
			if w.Again { // only a resend has a caller that hears this
				add("a resend is refused before execution", refused, true, func(n *World) { n.Net[i] = 0 })
			}
		}
		add("a request arrives", 0, false, func(n *World) {
			n.Net[i] = 0
			if n.Again {
				n.Pending = min(n.Pending+1, 2)
			}
			if p.Keys && n.Rec != none {
				return // deduplicated, or a mismatch
			}
			switch n.Rec {
			case none, failed:
				n.Rec, n.Age = working, 0
			case closed:
			default: // no deduplication: it is executed beside the first
				n.Exec++
			}
		})
	}
	if w.Rec == working {
		add("the effect is executed", 0, false, func(n *World) { n.Rec, n.Exec = done, n.Exec+1 })
		add("the effect is executed, unusable result", 0, false, func(n *World) { n.Rec, n.Exec, n.Bad = done, n.Exec+1, true })
		add("the effect is declined for good", 0, false, func(n *World) { n.Rec = failed })
		if p.Drops {
			add("the work ends without a trace", 0, false, func(n *World) { n.Rec, n.Age = none, 0 })
		}
	}
	if p.Closes && w.Rec == none {
		add("the provider closes the key", 0, false, func(n *World) { n.Rec = closed })
	}
	if p.Keep > 0 && w.Rec != none && w.Rec != working && w.Age >= p.Keep {
		add("the provider forgets the key", 0, true, func(n *World) { n.Rec, n.Age = none, 0 })
	}
	if a.Restore && !w.Restored && w.Rec != none {
		add("the provider is restored from a backup", 0, true, func(n *World) { n.Rec, n.Age, n.Restored = none, 0, true })
	}
	// A tick. A request that has outlived its lifetime is gone.
	var item byte
	if a.Clock {
		item = tick
	}
	if t := w.tick(p, a); (a.Clock || t != w) && !(a.Life > 0 && w.Unsent) {
		add("a tick passes", item, false, func(n *World) { *n = t })
	}
	return out
}

func (w World) tick(p Provider, a Assume) World {
	for i, age := range w.Net {
		if age > 0 && a.Life > 0 {
			if w.Net[i]++; w.Net[i] > a.Life+1 {
				w.Net[i] = 0
			}
		}
	}
	if w.Rec != none && p.Keep > 0 {
		w.Age = min(w.Age+1, p.Keep)
	}
	w.Net = sorted(w.Net)
	return w
}

func (w World) truth() byte {
	switch w.Rec {
	case working:
		return processing
	case done:
		if w.Bad {
			return isDoneBad
		}
		return isDone
	case failed:
		return isFailed
	case other:
		return mismatch
	case closed:
		return isClosed
	}
	return absent
}

// asks lists the ways in which the store can get evidence, and the resend.
func (w World) asks(p Provider, a Assume) (out []step) {
	add := func(name string, to World, item byte, fault bool) { out = append(out, step{name, to, item, fault}) }
	t := w.truth()
	if p.Lookup {
		switch {
		case p.Tentative && w.Rec == working:
			add("read: processing", w, processing, false)
			add("read: done, not final", w, seemsDone, false)
			add("read: declined, not final", w, seemsNot, false)
		case p.Tentative && w.Rec == done:
			add("read: done, not final", w, seemsDone, false)
		case p.Tentative && w.Rec == failed:
			add("read: declined, not final", w, seemsNot, false)
		default:
			add("read: "+name(t), w, t, false)
		}
		if p.Lag && w.Rec != none {
			add("read of a lagging copy: nothing found", w, absent, true)
		}
	}
	if p.Receipts && w.Rec == done {
		add("receipt: "+name(t), w, t, false)
	}
	if p.Fence {
		n := w
		if n.Rec == none {
			n.Rec = closed
		}
		add("fence: "+name(n.truth()), n, n.truth(), false)
		if n != w {
			add("fence recorded, answer lost", n, 0, true)
		}
	}
	if p.Keys {
		if w.copies() < maxCopies-1 && !w.Unsent {
			n := w
			n.Net[maxCopies-1], n.Left, n.Again = 1, true, true
			n.Net = sorted(n.Net)
			add("the store sends again under the key", n, resent, false)
		}
		if w.Pending > 0 && t != absent {
			n := w
			n.Pending--
			add("answer to a resend: "+name(t), n, t, false)
		}
	}
	if p.People {
		add("a person says: it happened", w, saysDone, false)
		add("a person says: it did not and will not", w, saysNot, false)
	}
	// What the provider could say if it were not true, or about another call.
	var yes, no []byte
	if p.Lookup && !p.Tentative || p.Receipts || p.Fence || p.Keys {
		yes = []byte{isDone, isDoneBad}
	}
	if p.Lookup && !p.Tentative || p.Fence || p.Keys {
		no = []byte{isFailed}
	}
	if p.Closes || p.Fence {
		no = append(no, isClosed)
	}
	if a.Lies > w.Lied {
		n := w
		n.Lied++
		for _, i := range append(yes, no...) {
			add("false answer: "+name(i), n, i, true)
		}
	}
	if a.Stray {
		for _, i := range yes {
			if !a.Unbound {
				i = strayDone
			}
			add("evidence about another call: executed", w, i, true)
		}
		for _, i := range no {
			if !a.Unbound {
				i = strayNot
			}
			add("evidence about another call: not executed", w, i, true)
		}
	}
	return out
}

func name(item byte) string {
	return map[byte]string{absent: "nothing found", processing: "processing", seemsDone: "done, not final", seemsNot: "declined, not final",
		isDone: "executed", isDoneBad: "executed, unusable result", isFailed: "declined for good", isClosed: "key closed", mismatch: "other content"}[item]
}

// Outlook is the range of executions that the world can still end with if the
// store does nothing more.
type Outlook struct{ Min, Max int8 }

// outlooks computes Outlook by a search over the environment alone.
type outlooks struct {
	p    Provider
	a    Assume
	memo map[World]Outlook
}

func (o *outlooks) of(w World) Outlook {
	if r, ok := o.memo[w]; ok {
		return r
	}
	seen, stack := map[World]bool{w: true}, []World{w}
	r := Outlook{w.Exec, w.Exec}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		r.Max = max(r.Max, s.Exec)
		if s.Exec > 3 {
			continue
		}
		for _, e := range s.environment(o.p, o.a) {
			if !seen[e.to] {
				seen[e.to] = true
				stack = append(stack, e.to)
			}
		}
	}
	o.memo[w] = r
	return r
}
