// Package shutdownmodel is a bounded model of stopping a process while
// external calls are in flight. It is independent of the runtime: it shares
// no code with it, and it explores every interleaving within its bounds.
//
// One process owns a store with two independent effects. A first signal, a
// kill (SIGKILL, a crash or a second signal) and a restart can happen at any
// step. Local steps take no time; the provider and the adapters take any time.
package shutdownmodel

import (
	"fmt"
	"strings"
)

const effects = 2

// Bounds are in ticks.
type Bounds struct {
	Call    int8 // each call's own time limit, from the start of the call
	Grace   int8 // from the first signal to cancellation
	Abandon int8 // from the end of a call's context until the runner gives up on it
}

// Policy is one way to stop. The zero value plus Name is the proposed drain.
type Policy struct {
	Name string
	// CancelAtSignal ends every call's context at the first signal (today).
	CancelAtSignal bool
	// Detached adapters ignore that cancellation and use only the call's own
	// limit (adapter-managed draining).
	Detached bool
	// JoinFirst stores no result, once the loop has ended, before every call
	// has returned (the gate built from the public API).
	JoinFirst bool

	// Each of these removes one rule of the proposed drain.
	AdmitWhileDraining bool // D1.2
	CancelIsFailure    bool // a cancelled call is stored as failed
	RetryAfterRestart  bool // a reserved effect without a result is sent again
	ReportBeforeStore  bool // a result is used before it is stored
	NoAbandon          bool // wait for ever for an adapter that does not return
	NoGrace            bool // drain without a limit of its own
	NoCallLimit        bool // a drained call loses its own limit
}

type phase int8

const (
	idle     phase = iota
	calling        // given to the adapter, nothing sent
	waiting        // sent
	returned       // the adapter returned, nothing stored
	over           // stored, or returned without a result, or abandoned
)

type outcome int8

const (
	none outcome = iota
	success
	notCalled
	failed
)

func (o outcome) String() string {
	return [...]string{"unresolved", "success", "not_called", "failed"}[o]
}

type effect struct {
	// Durable.
	ready    bool // the program has requested it
	reserved bool
	result   outcome
	// Volatile.
	phase     phase
	candidate outcome
	used      bool // the program acted on the result
	left      int8 // of the call's own limit
	giveUp    int8 // ticks since the call's context ended, or -1
	// The provider. A request in transit can still be applied after the
	// client has gone.
	sent, transit, applied, answer int8
}

type loop int8

const (
	turn      loop = iota // about to read the stop signal
	checked               // read it as open; admitting effect s.at
	reservedL             // the attempt is committed; not yet given to the adapter
	draining              // the boundary: the loop has read the stop signal
	left                  // left the loop on a cancelled context
	down
)

type state struct {
	e         [effects]effect
	loop      loop
	at        int8
	epoch     int8
	signaled  bool
	cancelled bool
	killed    bool // some process was killed
	since     int8 // ticks since the signal
	log       string
}

type move struct {
	name  string
	next  state
	bad   string // the invariant that this move breaks
	local bool   // takes no time, so the clock cannot pass it
}

// The two moves by which a cancellation spoils a call that is being admitted.
const (
	cutOff     = "cancelled between reservation and call"
	calledLate = "call with its context already over"
)

type machine struct {
	p Policy
	b Bounds
}

func (m machine) start() state {
	s := state{epoch: 1, log: "open"}
	for i := range s.e {
		s.e[i].giveUp = -1
	}
	return s
}

func (s state) active() (n int) {
	for _, e := range s.e {
		if e.phase == calling || e.phase == waiting || e.phase == returned {
			n++
		}
	}
	return n
}

func (s state) running() (n int) {
	for _, e := range s.e {
		if e.phase == calling || e.phase == waiting {
			n++
		}
	}
	return n
}

// contextOver reports whether e's own context has ended.
func (m machine) contextOver(s state, e effect) bool {
	if e.left <= 0 && !(m.p.NoCallLimit && s.signaled) {
		return true
	}
	return s.cancelled
}

// adapterSeesEnd is contextOver as the adapter sees it.
func (m machine) adapterSeesEnd(s state, e effect) bool {
	if m.p.Detached {
		return e.left <= 0
	}
	return m.contextOver(s, e)
}

func (m machine) moves(s state) (out []move) {
	add := func(name string, local bool, bad string, f func(*state)) {
		n := s
		f(&n)
		out = append(out, move{name, n, bad, local})
	}
	// The remote side goes on whatever happens to the process.
	for i := range s.e {
		if s.e[i].transit > 0 {
			add(fmt.Sprintf("provider applies %d", i), false, "", func(n *state) {
				n.e[i].transit--
				n.e[i].applied++
				n.e[i].answer++
			})
			add(fmt.Sprintf("request %d is lost", i), false, "", func(n *state) { n.e[i].transit-- })
		}
	}
	if s.loop == down {
		if s.epoch == 1 {
			add("restart", false, "", func(n *state) {
				n.epoch, n.loop, n.signaled, n.cancelled, n.since = 2, turn, false, false, 0
				n.log += " open"
				for i := range n.e {
					n.e[i].phase, n.e[i].candidate, n.e[i].left, n.e[i].giveUp = idle, none, 0, -1
					// An answer to a dead process reaches nobody.
					n.e[i].answer = 0
				}
			})
		}
		return out
	}
	// The first process can be stopped and killed. The second runs in peace.
	if s.epoch == 1 {
		if !s.signaled {
			add("signal", false, "", func(n *state) {
				n.signaled = true
				n.cancelled = m.p.CancelAtSignal
				for i, e := range n.e {
					if n.cancelled && e.giveUp < 0 && (e.phase == calling || e.phase == waiting) {
						n.e[i].giveUp = 0
					}
				}
			})
		}
		add("kill", false, "", func(n *state) { n.loop, n.killed = down, true })
	}
	for i := range s.e {
		if !s.e[i].ready {
			add(fmt.Sprintf("request %d", i), false, "", func(n *state) { n.e[i].ready = true })
		}
	}
	// The scheduling loop.
	eligible := func(e effect) bool {
		return e.ready && e.phase == idle && e.result == none && (!e.reserved || m.p.RetryAfterRestart && s.epoch == 2)
	}
	switch s.loop {
	case turn, draining:
		stop := s.signaled
		switch {
		case s.loop == turn && stop && s.cancelled:
			add("loop ends on cancellation", true, "", func(n *state) { n.loop = left })
		case s.loop == turn && stop:
			add("boundary", true, "", func(n *state) { n.loop = draining })
		}
		if s.loop == turn && !stop || m.p.AdmitWhileDraining && !s.cancelled {
			for i, e := range s.e {
				if eligible(e) {
					bad := ""
					if s.loop == draining {
						bad = "a call is admitted after the boundary"
					}
					add(fmt.Sprintf("admit %d", i), true, bad, func(n *state) { n.loop, n.at = checked, int8(i) })
				}
			}
		}
	case checked:
		i := s.at
		if s.cancelled {
			add("admission ends on cancellation", true, "", func(n *state) { n.loop = left })
			break
		}
		add(fmt.Sprintf("reserve %d", i), true, "", func(n *state) {
			n.e[i].reserved = true
			n.loop = reservedL
			n.log += fmt.Sprintf(" reserve%d", i)
		})
	case reservedL:
		i := s.at
		if s.cancelled {
			add(fmt.Sprintf("%s %d", cutOff, i), true, "", func(n *state) { n.loop = left })
		}
		name := "call"
		if s.cancelled && !m.p.Detached {
			name = calledLate
		}
		add(fmt.Sprintf("%s %d", name, i), true, "", func(n *state) {
			n.loop = turn
			n.e[i].phase, n.e[i].left, n.e[i].giveUp = calling, m.b.Call, -1
			if s.cancelled {
				n.e[i].giveUp = 0
			}
		})
	}
	// The adapters.
	for i, e := range s.e {
		if e.phase != calling && e.phase != waiting {
			continue
		}
		end := m.adapterSeesEnd(s, e)
		if e.phase == calling {
			if end {
				add(fmt.Sprintf("adapter %d finds its context over", i), false, "", func(n *state) {
					n.e[i].phase, n.e[i].candidate = returned, notCalled
				})
			} else {
				bad := ""
				if e.sent > 0 {
					bad = "an effect is sent twice"
				}
				add(fmt.Sprintf("send %d", i), false, bad, func(n *state) {
					n.e[i].phase = waiting
					n.e[i].sent++
					n.e[i].transit++
				})
			}
		}
		if e.phase == waiting {
			if e.answer > 0 {
				add(fmt.Sprintf("answer %d arrives", i), false, "", func(n *state) {
					n.e[i].answer--
					n.e[i].phase, n.e[i].candidate = returned, success
				})
			}
			if end {
				add(fmt.Sprintf("adapter %d gives up", i), false, "", func(n *state) {
					n.e[i].phase, n.e[i].candidate = returned, none
					if m.p.CancelIsFailure {
						n.e[i].candidate = failed
					}
				})
			}
		}
		if m.contextOver(s, e) && e.giveUp >= m.b.Abandon && !m.p.NoAbandon {
			add(fmt.Sprintf("runner abandons %d", i), true, "", func(n *state) { n.e[i].phase = over })
		}
	}
	// The runner stores what came back.
	for i, e := range s.e {
		if e.phase != returned || s.loop == left && s.running() > 0 {
			continue // Run joins its calls once it has left its loop.
		}
		if s.loop == draining && m.p.JoinFirst && s.running() > 0 {
			continue
		}
		if m.p.ReportBeforeStore && e.candidate != none && !e.used {
			add(fmt.Sprintf("use result %d", i), true, "a result is used before it is stored", func(n *state) { n.e[i].used = true })
		}
		add(fmt.Sprintf("store %d", i), true, m.untrue(e), func(n *state) {
			n.e[i].phase = over
			if e.candidate != none {
				n.e[i].result = e.candidate
				n.log += fmt.Sprintf(" result%d=%s", i, e.candidate)
			}
		})
	}
	if s.active() == 0 {
		switch s.loop {
		case draining, left:
			add("exit", true, "", func(n *state) { n.loop = down })
		case turn:
			more := false
			for _, e := range s.e {
				more = more || eligible(e)
			}
			if !more && !s.signaled {
				add("finish", true, "", func(n *state) { n.loop, n.epoch = down, 2 })
			}
		}
	}
	// Time passes when no local step is due.
	for _, mv := range out {
		if mv.local {
			return out
		}
	}
	bad := ""
	limit := m.b.Grace
	if m.p.CancelAtSignal {
		limit = 0
	}
	if s.signaled && s.since >= limit+m.b.Abandon {
		bad = "the process outlives its limit"
	}
	add("tick", false, bad, func(n *state) {
		for i, e := range s.e {
			if e.phase != calling && e.phase != waiting {
				continue
			}
			if m.contextOver(s, e) && e.giveUp < m.b.Abandon {
				n.e[i].giveUp++
			}
			if e.left > 0 {
				n.e[i].left--
			}
		}
		if s.signaled {
			if n.since < limit+m.b.Abandon {
				n.since++
			}
			if n.since >= m.b.Grace && !m.p.NoGrace {
				n.cancelled = true
			}
		}
		for i, e := range n.e {
			if (e.phase == calling || e.phase == waiting) && e.giveUp < 0 && m.contextOver(*n, e) {
				n.e[i].giveUp = 0
			}
		}
	})
	return out
}

// untrue names the false claim that storing e's candidate would make.
func (m machine) untrue(e effect) string {
	switch {
	case e.candidate == success && e.applied == 0:
		return "a success is stored for an effect that was not applied"
	case e.candidate == failed && (e.applied > 0 || e.transit > 0):
		return "a failure is stored for an effect that was or can still be applied"
	case e.candidate == notCalled && e.sent > 0:
		return "not_called is stored for an effect that was sent"
	}
	return ""
}

// Report is one exploration.
type Report struct {
	States int
	// Broken maps each broken invariant to a shortest path that breaks it. A
	// broken path is not followed further.
	Broken map[string]string
	// CutOff and CalledLate report whether those moves can happen.
	CutOff, CalledLate bool
	// Lost counts, among the final states of runs that were signaled or
	// killed, how each effect can end. The numbers count states, not
	// likelihoods: only zero and non-zero mean anything.
	Lost map[string]int
	Logs map[string]bool
}

// The ways an effect can end that a stop could have avoided.
const (
	NeverSent    = "never sent, unresolved for good"
	NotCalled    = "never sent, stored as not_called"
	AnswerLost   = "the answer had reached the process, and is lost"
	AppliedLost  = "applied, unresolved"
	FullySettled = "stored success"
)

// Explore visits every state. When signalOnly is set, nothing is killed.
// When killOnly is set, nothing is signaled.
func Explore(p Policy, b Bounds, signalOnly, killOnly bool) Report {
	m := machine{p, b}
	r := Report{Broken: map[string]string{}, Lost: map[string]int{}, Logs: map[string]bool{}}
	type visit struct {
		parent int
		name   string
	}
	first := m.start()
	order, visits, seen := []state{first}, []visit{{-1, ""}}, map[state]bool{first: true}
	path := func(at int, last string) string {
		names := []string{last}
		for ; at > 0; at = visits[at].parent {
			names = append(names, visits[at].name)
		}
		for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
			names[i], names[j] = names[j], names[i]
		}
		return strings.Join(names, "; ")
	}
	for at := 0; at < len(order); at++ {
		s := order[at]
		r.Logs[s.log] = true
		if s.loop == down && s.epoch == 2 {
			for _, e := range s.e {
				switch {
				case e.result == success:
					r.Lost[FullySettled]++
				case e.result == notCalled:
					r.Lost[NotCalled]++
				case e.reserved && e.result == none && e.sent == 0:
					r.Lost[NeverSent]++
				case e.reserved && e.result == none && e.applied > 0:
					r.Lost[AppliedLost]++
				}
			}
		}
		for _, mv := range m.moves(s) {
			if signalOnly && mv.name == "kill" || killOnly && mv.name == "signal" {
				continue
			}
			r.CutOff = r.CutOff || strings.HasPrefix(mv.name, cutOff)
			r.CalledLate = r.CalledLate || strings.HasPrefix(mv.name, calledLate)
			if mv.name == "kill" {
				for _, e := range s.e {
					if e.phase == returned && e.candidate == success && s.signaled && s.running() > 0 && (s.loop == left || s.loop == draining) {
						// Local steps take no time, so this answer is
						// still here only because the runner waits for
						// another call before it stores anything.
						if m.waitsToStore(s) {
							r.Lost[AnswerLost]++
						}
					}
				}
			}
			if mv.bad != "" {
				if _, ok := r.Broken[mv.bad]; !ok {
					r.Broken[mv.bad] = path(at, mv.name)
				}
				continue
			}
			if !seen[mv.next] {
				seen[mv.next] = true
				order = append(order, mv.next)
				visits = append(visits, visit{at, mv.name})
			}
		}
	}
	r.States = len(order)
	return r
}

func (m machine) waitsToStore(s state) bool {
	for _, mv := range m.moves(s) {
		if strings.HasPrefix(mv.name, "store") {
			return false
		}
	}
	return true
}

// longestDrain is the most ticks from a signal to the exit over all paths, up
// to a cap well beyond the bounds.
func (m machine) longestDrain() int {
	const most = 20
	type timed struct {
		s state
		n int
	}
	start := timed{m.start(), 0}
	queue, seen, longest := []timed{start}, map[timed]bool{start: true}, 0
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		for _, mv := range m.moves(at.s) {
			next := timed{mv.next, at.n}
			if at.s.epoch != 1 || mv.name == "kill" || mv.name == "restart" {
				continue
			}
			if mv.name == "tick" && at.s.signaled {
				next.n++
				longest = max(longest, next.n)
			}
			if next.n < most && !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return longest
}
