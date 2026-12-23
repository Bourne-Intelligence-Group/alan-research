package knowledge

import "slices"

// Node is a world together with everything the store retains.
type Node struct {
	W    World
	View string
}

// Fact is what holds in every history that agrees with a view.
type Fact struct {
	Histories int  // worlds that agree with the view
	Executed  bool // the effect was executed
	Never     bool // it was not, and will not be unless the store sends again
	Left      bool // the request left the host
	NotLeft   bool
	Redo      bool // doing it again under a new key cannot make it happen twice
	Resend    bool // sending again under the same key cannot either
}

// Conclusion is a settlement: "", "applied" or "not_applied".
type Conclusion string

const (
	Open       Conclusion = ""
	Applied    Conclusion = "applied"
	NotApplied Conclusion = "not_applied"
)

// Justified is the strongest settlement that a view supports.
func (f Fact) Justified() Conclusion {
	switch {
	case f.Executed:
		return Applied
	case f.Never:
		return NotApplied
	}
	return Open
}

type origin struct {
	from Node
	name string
}

// Space is every reachable node and what each view justifies.
type Space struct {
	P     Provider
	A     Assume
	Facts map[string]Fact
	Nodes map[Node]origin
	Order []Node // breadth first
	send  func(view string) bool
	look  *outlooks
}

func evidence(view string) (n int) {
	for i := range len(view) {
		if view[i] != tick {
			n++
		}
	}
	return n
}

func (s *Space) steps(n Node, items int) (out []step) {
	out = n.W.environment(s.P, s.A)
	out = append(out, n.W.asks(s.P, s.A)...)
	full := evidence(n.View) >= items
	ticks := len(n.View) - evidence(n.View)
	return slices.DeleteFunc(out, func(e step) bool {
		return e.item == tick && ticks >= maxTicks || e.item != 0 && e.item != tick && full || e.item == resent && s.send != nil && !s.send(n.View)
	})
}

func (e step) node(from Node) Node {
	if e.item == 0 {
		return Node{e.to, from.View}
	}
	return Node{e.to, from.View + string(e.item)}
}

// Explore enumerates every history with at most items pieces of evidence, and
// computes the facts of every view. send says when the store may send the call
// again; nil allows it always. The store knows its own rule, so the histories
// that break it do not count.
func Explore(p Provider, a Assume, items int, send func(view string) bool) *Space {
	s := &Space{P: p, A: a, send: send, Facts: map[string]Fact{}, Nodes: map[Node]origin{}, look: &outlooks{p, a, map[World]Outlook{}}}
	start := []Node{{W: World{Unsent: true}}}
	if a.Reused {
		start = append(start, Node{W: World{Unsent: true, Rec: other}})
	}
	for _, n := range start {
		s.Nodes[n] = origin{}
		s.Order = append(s.Order, n)
	}
	for i := 0; i < len(s.Order); i++ {
		n := s.Order[i]
		for _, e := range s.steps(n, items) {
			to := e.node(n)
			if a.Truthful && !s.true(to, e.item) {
				continue
			}
			if _, ok := s.Nodes[to]; !ok {
				s.Nodes[to] = origin{n, e.name}
				s.Order = append(s.Order, to)
			}
		}
	}
	for _, n := range s.Order {
		f, ok := s.Facts[n.View]
		if !ok {
			f = Fact{Executed: true, Never: true, Left: true, NotLeft: true, Redo: true, Resend: true}
		}
		o := s.look.of(n.W)
		f.Histories++
		f.Executed = f.Executed && n.W.Exec > 0
		f.Never = f.Never && o.Max == 0
		f.Left = f.Left && n.W.Left
		f.NotLeft = f.NotLeft && !n.W.Left && !n.W.Unsent
		f.Redo = f.Redo && o.Max == 0
		again := n.W
		free := again.Net[maxCopies-1] == 0 // no judgement beyond the bound
		again.Net[maxCopies-1] = 1
		again.Net = sorted(again.Net)
		f.Resend = f.Resend && free && s.look.of(again).Max <= 1
		s.Facts[n.View] = f
	}
	return s
}

// true says whether a person's statement is so. A person who says "it will not
// happen" is right only if nothing can still make it happen.
func (s *Space) true(n Node, item byte) bool {
	switch item {
	case saysDone:
		return n.W.Exec > 0
	case saysNot:
		return s.look.of(n.W).Max == 0
	}
	return true
}

// Path is the shortest history to a node.
func (s *Space) Path(n Node) (path []string) {
	for {
		o := s.Nodes[n]
		if o.name == "" {
			slices.Reverse(path)
			return path
		}
		path = append(path, o.name)
		n = o.from
	}
}

// Policy turns a view into a settlement.
type Policy func(view string) Conclusion

// Unsound finds the shortest history in which the policy settles and the world
// is, or can still become, different. It is nil if there is none.
func (s *Space) Unsound(p Policy) []string {
	for _, n := range s.Order {
		o := s.look.of(n.W)
		switch p(n.View) {
		case Applied:
			if n.W.Exec == 0 {
				return append(s.Path(n), "settled as applied, and it was not executed")
			}
		case NotApplied:
			if n.W.Exec > 0 {
				return append(s.Path(n), "settled as not applied, and it was executed")
			}
			if o.Max > 0 {
				return append(s.Path(n), "settled as not applied, and it can still be executed")
			}
		}
	}
	return nil
}

// Missed lists the views that justify a settlement which the policy does not
// make, shortest first.
func (s *Space) Missed(p Policy) (views []string) {
	for v, f := range s.Facts {
		if f.Justified() != Open && p(v) == Open {
			views = append(views, v)
		}
	}
	slices.SortFunc(views, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		if a < b {
			return -1
		}
		return 1
	})
	return views
}

// Truth names what really happened to the first request, for a world in which
// nothing is left in motion.
func (w World) Truth() string {
	switch {
	case w.Unsent || w.copies() > 0 || w.Rec == working:
		return ""
	case w.Exec > 0 && w.Bad:
		return "executed, unusable result"
	case w.Exec > 0:
		return "executed"
	case w.Rec == failed:
		return "declined"
	case !w.Left:
		return "never sent"
	case w.Rec == other:
		return "key in use"
	}
	return "lost on the way"
}

// Reach says what can still become of a call once faults have stopped.
type Reach struct {
	AtOnce        bool // the store starts to ask before any time has passed
	Later         bool // it starts at any later time
	WithoutResend bool // at once, and without sending the call again
}

// Settleable says, for every truth, whether the store can reach a view that
// justifies a settlement, starting without evidence.
func (s *Space) Settleable(items int) map[string]Reach {
	out := map[string]Reach{}
	for _, n := range s.Order {
		truth := n.W.Truth()
		if truth == "" || evidence(n.View) > 0 || n.W.Restored || n.W.Lied > 0 {
			continue
		}
		r, ok := out[truth]
		if !ok {
			r = Reach{true, true, true}
		}
		yes := s.settles(n, items, true)
		r.Later = r.Later && yes
		if forgotten := n.W.Exec > 0 && n.W.Rec == none; n.View == "" && n.W.Age == 0 && !forgotten {
			r.AtOnce = r.AtOnce && yes
			r.WithoutResend = r.WithoutResend && s.settles(n, items, false)
		}
		out[truth] = r
	}
	return out
}

func (s *Space) settles(from Node, items int, resend bool) bool {
	seen, stack := map[Node]bool{from: true}, []Node{from}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s.Facts[n.View].Justified() != Open {
			return true
		}
		for _, e := range s.steps(n, items) {
			if e.fault || e.item == resent && !(resend && s.Facts[n.View].Resend) {
				continue
			}
			if s.A.Truthful && !s.true(e.node(n), e.item) {
				continue
			}
			if to := e.node(n); !seen[to] {
				seen[to] = true
				stack = append(stack, to)
			}
		}
	}
	return false
}
