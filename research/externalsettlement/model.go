// Package externalsettlement is a bounded model of one question: what may a
// store conclude about a call whose answer was lost, from what a provider that
// is not an ALAN store says about it?
//
// It models one call, a provider, a network and a reconciler. It imports
// nothing from the executor or from other research packages. The program
// reacts to "not applied" by doing the thing again, which is what makes a
// wrong conclusion harmful.
package externalsettlement

import "fmt"

// Rules are the reconciler's rules. The zero value has them all.
type Rules struct {
	// AbsentIsNo concludes "not applied" from any absence (drops E4).
	AbsentIsNo bool
	// EarlyAbsence ignores that the request may still arrive (drops E4a).
	EarlyAbsence bool
	// StaleAbsence accepts an absence from a read that may lag (drops E4b).
	StaleAbsence bool
	// ExpiredAbsence accepts an absence after the provider may have forgotten
	// the key (drops E4c).
	ExpiredAbsence bool
	// PendingIsNo concludes "not applied" from "still working on it".
	PendingIsNo bool
	// WeakVoid takes a cancellation that found nothing as a fence, although
	// the provider recorded nothing (drops E3).
	WeakVoid bool
	// AnyCall accepts an answer about another call (drops E1).
	AnyCall bool
	// AnyContent accepts a booking whose content is not the call's (drops E2).
	AnyContent bool
	// LastWins lets a later answer replace the settlement (drops E5).
	LastWins bool
	// DropConflicts forgets answers that contradict it (drops E6).
	DropConflicts bool
}

// World holds the assumptions that can fail. The zero value has none failing.
type World struct {
	Lies       bool // the provider may answer anything (T1)
	LateLimit  bool // a request may arrive after its declared lifetime (T2)
	Rollback   bool // the provider may lose a void or a booking (T3)
	OtherBytes bool // the key may already hold a request with other content
}

const (
	lifetime  = 1 // a request arrives within this many ticks of being sent
	retention = 3 // the provider keeps a key at least this long after recording
	horizon   = 5
	maxAsks   = 3
)

type claim uint8

const (
	unknown claim = iota
	applied
	notApplied
)

// answer is what the provider says. A lagging absence is a read that may have
// missed a recent write. Age is when it was given.
type answer struct {
	Kind  string // applied, failed, voided, absent, processing
	Lag   bool
	Age   int
	Other bool // about another call
	Bytes bool // the record under the key has other content
}

// State is one node of the exploration.
type State struct {
	Time     int
	InFlight bool // the request has been sent and has not arrived
	Working  bool // the request arrived and is being executed
	Applied  int  // times the call's effect happened, for this call's content
	Foreign  bool // the key holds a request with other content
	Failed   bool
	Voided   bool
	Forgot   bool
	Recorded int // when the provider recorded the key, -1 if never
	Asks     int
	Wire     answer // one answer on its way, or a zero Kind
	Claim    claim
	Changed  bool // the settlement was replaced after the program used it
	Silent   bool // a contradicting answer arrived and nothing retains it
	Marked   bool // a contradicting answer is retained
	Redone   bool // the program did it again after "not applied"
}

// violation names the broken property, or returns "".
//
//	applied_twice    the program was told "not applied", did it again, and the
//	                 first call took effect too
//	false_applied    the store holds "applied" and the effect never happened
//	changed          a settlement changed after the program had it
//	hidden_conflict  a contradiction reached the store and is not visible
func (s State) violation() string {
	switch {
	case s.Changed:
		return "changed"
	case s.Claim == applied && s.Applied == 0:
		return "false_applied"
	case s.Redone && s.Applied > 0:
		return "applied_twice"
	case s.Silent:
		return "hidden_conflict"
	}
	return ""
}

// classify is the reconciler: it turns one answer into a claim, or unknown.
func (r Rules) classify(a answer) claim {
	if a.Other && !r.AnyCall {
		return unknown
	}
	if a.Bytes && !r.AnyContent {
		return unknown
	}
	switch a.Kind {
	case "applied":
		return applied
	case "failed", "voided":
		return notApplied
	case "nothing_to_void":
		if r.WeakVoid {
			return notApplied
		}
	case "processing":
		if r.PendingIsNo {
			return notApplied
		}
	case "absent":
		late := a.Age > lifetime || r.EarlyAbsence
		fresh := !a.Lag || r.StaleAbsence
		kept := a.Age < retention || r.ExpiredAbsence
		if r.AbsentIsNo || late && fresh && kept {
			return notApplied
		}
	}
	return unknown
}

type edge struct {
	name string
	to   State
}

// next lists every step from s.
func (s State) next(r Rules, w World) []edge {
	var out []edge
	add := func(name string, f func(*State)) {
		n := s
		f(&n)
		out = append(out, edge{name, n})
	}
	// The network and the provider.
	if s.InFlight {
		add("request lost", func(n *State) { n.InFlight = false })
		if s.Time <= lifetime || w.LateLimit {
			add("request arrives", func(n *State) {
				n.InFlight = false
				if n.Voided || n.Foreign && !n.Forgot {
					return // refused under this key
				}
				n.Working, n.Recorded = true, n.Time
			})
		}
	}
	if s.Working {
		add("effect applied", func(n *State) { n.Working = false; n.Applied++ })
		add("effect failed", func(n *State) { n.Working = false; n.Failed = true })
	}
	if s.Time < horizon && !s.Working && !(s.InFlight && s.Time == lifetime && !w.LateLimit) {
		add("a tick passes", func(n *State) { n.Time++ })
	}
	if s.Recorded >= 0 && !s.Forgot && !s.Working && s.Time >= s.Recorded+retention {
		add("provider forgets the key", func(n *State) { n.Forgot = true })
	}
	if w.Rollback && !s.Forgot && (s.Voided || s.Recorded >= 0 && !s.Working) {
		add("provider restored from a backup", func(n *State) { n.Voided = false; n.Forgot = true })
	}
	if w.OtherBytes && s.Time == 0 && s.InFlight && !s.Foreign {
		add("key already holds another request", func(n *State) { n.Foreign, n.Recorded = true, 0 })
	}
	// The reconciler asks. Each question is answered at once by the provider,
	// and the answer may take any time to be admitted.
	if s.Asks < maxAsks && s.Wire.Kind == "" {
		ask := func(name string, a answer, f func(*State)) {
			add(name, func(n *State) {
				n.Asks++
				a.Age = n.Time
				n.Wire = a
				if f != nil {
					f(n)
				}
			})
		}
		held := s.Recorded >= 0 && !s.Forgot
		switch {
		case s.Voided:
			ask("answer: voided", answer{Kind: "voided"}, nil)
		case held && s.Foreign:
			ask("answer: applied, other content", answer{Kind: "applied", Bytes: true}, nil)
		case held && s.Working:
			ask("answer: processing", answer{Kind: "processing"}, nil)
		case held && s.Failed:
			ask("answer: failed", answer{Kind: "failed"}, nil)
		case held:
			ask("answer: applied", answer{Kind: "applied"}, nil)
		default:
			ask("answer: absent", answer{Kind: "absent"}, nil)
			ask("cancel: nothing found", answer{Kind: "nothing_to_void"}, nil)
			if !s.Forgot {
				ask("void: recorded", answer{Kind: "voided"}, func(n *State) { n.Voided = true })
			}
		}
		if held {
			ask("answer: absent, from a lagging copy", answer{Kind: "absent", Lag: true}, nil)
		}
		ask("answer about another call: applied", answer{Kind: "applied", Other: true}, nil)
		ask("answer about another call: failed", answer{Kind: "failed", Other: true}, nil)
		if w.Lies {
			ask("lie: applied", answer{Kind: "applied"}, nil)
			ask("lie: failed", answer{Kind: "failed"}, nil)
		}
	}
	// The store admits the answer, in one commit, or a crash loses it.
	if a := s.Wire; a.Kind != "" {
		add("answer lost in a crash", func(n *State) { n.Wire = answer{} })
		add("store admits: "+a.Kind, func(n *State) {
			n.Wire = answer{}
			c := r.classify(a)
			switch {
			case c == unknown || c == n.Claim:
			case n.Claim == unknown:
				n.Claim = c
			case r.LastWins:
				n.Claim, n.Changed = c, true
			case r.DropConflicts:
				n.Silent = true
			default:
				n.Marked = true
			}
		})
	}
	// The program acts on "not applied".
	if s.Claim == notApplied && !s.Redone {
		add("program does it again", func(n *State) { n.Redone = true })
	}
	return out
}

// Result summarizes one exploration.
type Result struct {
	States     int
	Violations map[string][]string // shortest path to each
	Applied    bool                // some state settled as applied
	NotApplied bool
	ByAbsence  bool // an absence settled the call
	Contested  bool
	Undecided  bool // some final state is still unknown
}

// Explore visits every reachable state, breadth first.
func Explore(r Rules, w World) Result {
	type link struct {
		from State
		name string
	}
	first := State{InFlight: true, Recorded: -1}
	seen := map[State]link{first: {}}
	queue := []State{first}
	res := Result{Violations: map[string][]string{}}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		res.States++
		res.Applied = res.Applied || s.Claim == applied
		res.NotApplied = res.NotApplied || s.Claim == notApplied
		res.Contested = res.Contested || s.Marked
		if v := s.violation(); v != "" {
			if res.Violations[v] == nil {
				var path []string
				for at := s; at != first; at = seen[at].from {
					path = append([]string{seen[at].name}, path...)
				}
				res.Violations[v] = path
			}
			continue
		}
		edges := s.next(r, w)
		if s.Time == horizon && s.Asks == maxAsks && s.Wire.Kind == "" && s.Claim == unknown {
			res.Undecided = true
		}
		for _, e := range edges {
			if s.Claim == unknown && e.to.Claim == notApplied && s.Wire.Kind == "absent" {
				res.ByAbsence = true
			}
			if _, ok := seen[e.to]; !ok {
				seen[e.to] = link{s, e.name}
				queue = append(queue, e.to)
			}
		}
	}
	return res
}

func (r Result) String() string {
	return fmt.Sprintf("%d states, %d kinds of violation", r.States, len(r.Violations))
}
