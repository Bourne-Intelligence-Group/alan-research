package durabletimers

import (
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// This file checks the stage 2 design
// (docs/foundational/phase5b/03-call-deadlines-design.md): a deadline on the
// wait for a call to a model or a tool.
//
// It has its own state and moves, because stage 2 has more of both than the
// Phase 5B family: a run may wait again for a call that timed out, may ask for
// the same action again at any point, and may have an operator release a call
// whose owner is gone. Every request in a program is for the same external
// action, byte for byte.

// Op2 is an instruction of the stage 2 language.
type Op2 uint8

const (
	// Ask2 commits a new call for the one external action.
	Ask2 Op2 = iota + 1
	// Last2 waits for the newest call, First2 for the oldest.
	Last2
	First2
	// Nap2 waits for its deadline only, so that a call is also dispatched and
	// answered while the run waits for something else.
	Nap2
)

// Instr2 is one instruction. Timed gives a wait a deadline of Duration ticks.
type Instr2 struct {
	Op    Op2
	Timed bool
}

// Program2 is straight-line; both branches of a wait go to the next
// instruction.
type Program2 []Instr2

func (p Program2) String() string {
	names := map[Op2]string{Ask2: "ask", Last2: "await", First2: "await-first", Nap2: "sleep"}
	parts := make([]string, len(p))
	for i, in := range p {
		parts[i] = names[in.Op]
		if in.Timed && in.Op != Nap2 {
			parts[i] += "/D"
		}
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// Policy2 names a rule set. The zero value is the design; each field drops or
// changes one of its rules.
type Policy2 struct {
	Name          string
	LateGate      bool // a call is dispatched without looking at the deadline
	NoWithdraw    bool // a timeout leaves an unsent call to be sent later
	NoRecheck     bool // the dispatch does not look for a withdrawal
	Settles       bool // a timeout records "not applied" for a sent call
	NoFence       bool // an identical repeat is sent
	FenceArrival  bool // the fence lifts when a result arrives, not when the run reads it
	FenceRelease  bool // a release lifts the fence, as if it were a result
	FenceForever  bool // the fence never lifts
	SplitResult   bool // a result is recorded in one commit and admitted in another
	ReleaseAlways bool // a release does not look at the deadline or at a firing
}

// Policies2 is the set the record cites.
func Policies2() []Policy2 {
	return []Policy2{
		{Name: "stage 2"},
		{Name: "dispatch ignores the deadline", LateGate: true},
		{Name: "no withdrawal", NoWithdraw: true},
		{Name: "dispatch ignores a withdrawal", NoRecheck: true},
		{Name: "timeout settles a sent call", Settles: true},
		{Name: "no fence", NoFence: true},
		{Name: "fence lifts on arrival", FenceArrival: true},
		{Name: "fence lifts on release", FenceRelease: true},
		{Name: "fence never lifts", FenceForever: true},
		{Name: "result in two commits", SplitResult: true},
		{Name: "release ignores the timeout", ReleaseAlways: true},
	}
}

// Violations that only stage 2 can have. The others are those of model.go.
const (
	VPastGate = "sent_after_deadline"       // dispatched at a reading past the deadline of the wait for it
	VNotSent  = "told_not_sent_but_applied" // the run was told a call was not sent, and the world applied it
	VInTime   = "recorded_in_time_and_lost" // a result recorded before the deadline lost to the timeout
	VStranded = "release_not_consumed"      // a release that the wait it was made for does not consume
	VOverFull = "refused_a_known_repeat"    // a repeat refused although the run knew the first outcome
)

// Call states of the stage 2 model.
const (
	c2None uint8 = iota
	c2Asked
	c2Sent      // gated by the current owner; the bytes may be out or not
	c2Orphan    // gated by an owner that has ended without a result
	c2Recorded  // SplitResult: recorded, not yet admitted
	c2Known     // a result was admitted
	c2Withdrawn // never sent, by a timeout
	c2Refused   // never sent, by the fence
)

type call2 struct {
	St       uint8
	Applied  bool
	TimedOut bool // the run has been told that a sent call timed out
	NotSent  bool // the run has been told that the call was not sent
	Released bool
	Late     bool // the result came after the release and is never consumed
	Read     bool // the run has consumed a result
	Fenced   bool // the design refuses it
	Unsure   bool // when it was asked for, the run did not know an earlier outcome
	InTime   bool // recorded before the deadline of a wait for it
}

const (
	o2Firing uint8 = iota + 1
	o2Result
	o2Release
)

type obs2 struct {
	Kind, For uint8
	Sent      bool // firing: the call had been sent
	Late      bool // admitted for this wait at or past its deadline
}

type state2 struct {
	Real     uint8
	Offset   int8
	Faults   uint8
	Up       bool
	Crashes  uint8
	PC       uint8
	Deadline int8
	ArmReal  uint8
	ArmOff   int8
	Fired    bool
	NCalls   uint8
	Calls    [maxCalls]call2
	NObs     uint8
	Obs      [maxObs]obs2
	Stranded bool // a release is pending that this wait must consume next
	// Vacuity counters.
	Timeouts, Consumed, Withdrew, Refused, Releases, LateReads, Repeats bool
}

type kind2 uint8

const (
	k2Tick kind2 = iota
	k2Fault
	k2Crash
	k2Open
	k2Fire
	k2Gate
	k2Apply
	k2Result
	k2Admit
	k2Release
	k2Step
)

type move2 struct {
	K   kind2
	Arg uint8
}

func (m move2) String() string {
	name := [...]string{"tick", "clock-fault", "crash", "open", "fire", "dispatch", "world-applies", "record-result", "admit-result", "release", "step"}[m.K]
	switch m.K {
	case k2Gate, k2Apply, k2Result, k2Admit, k2Release:
		return fmt.Sprintf("%s(call%d)", name, m.Arg)
	}
	return name
}

// Entry2 is one retained log record.
type Entry2 struct {
	Kind      string // create, open, step, fire, gate, result, release
	Arg       uint8  // the call, or the program counter of a step
	Reading   int8   // noReading when the commit retains none
	Deadline  int8   // create, step: the deadline armed, 0 for none
	Sent      bool   // fire: the call had been sent
	Withdrawn bool   // fire: the call was withdrawn in this commit
	Refused   bool   // gate: refused by the fence, with its known result
	Consumed  uint8  // step: the kind consumed, 0 for none
}

type machine2 struct {
	p     Program2
	pol   Policy2
	clock Clock
	log   *[]Entry2
}

func (m *machine2) emit(e Entry2) {
	if m.log != nil {
		*m.log = append(*m.log, e)
	}
}

func (s *state2) reading() int8 { return epoch + int8(s.Real) + s.Offset }

// target returns the call the current wait is for.
func (m *machine2) target(s *state2) (uint8, bool) {
	if int(s.PC) >= len(m.p) || s.NCalls == 0 {
		return 0, false
	}
	switch m.p[s.PC].Op {
	case Last2:
		return s.NCalls - 1, true
	case First2:
		return 0, true
	}
	return 0, false
}

func (m *machine2) timed(s *state2) bool { return int(s.PC) < len(m.p) && m.p[s.PC].Timed }

func (m *machine2) eligible(s *state2, o obs2) bool {
	if o.Kind == o2Firing {
		return true // a wait's firing is consumed before the run moves on
	}
	at, ok := m.target(s)
	if !ok || at != o.For {
		return false
	}
	return o.Kind == o2Release || !s.Calls[at].Late
}

func (m *machine2) decided(s *state2) bool {
	for _, o := range s.Obs[:s.NObs] {
		if m.eligible(s, o) {
			return true
		}
	}
	return false
}

func (m *machine2) due(s *state2) bool {
	return m.timed(s) && !s.Fired && s.reading() >= s.Deadline && !m.decided(s)
}

func (m *machine2) enter(s *state2, pc uint8) (reading, deadline int8) {
	s.PC, s.Deadline, s.ArmReal, s.ArmOff, s.Fired = pc, 0, 0, 0, false
	if !m.timed(s) {
		return noReading, 0
	}
	s.Deadline, s.ArmReal, s.ArmOff = s.reading()+Duration, s.Real, s.Offset
	return s.reading(), s.Deadline
}

func (m *machine2) initial() state2 {
	s := state2{Up: true}
	r, d := m.enter(&s, 0)
	m.emit(Entry2{Kind: "create", Reading: r, Deadline: d})
	return s
}

func (m *machine2) moves(s *state2) []move2 {
	var out []move2
	if s.Real < MaxReal {
		out = append(out, move2{K: k2Tick})
	}
	if s.Faults < [...]uint8{0, 1, 2}[m.clock] {
		out = append(out, move2{K: k2Fault})
	}
	for i := uint8(0); i < s.NCalls; i++ {
		if c := s.Calls[i]; !c.Applied && (c.St == c2Sent || c.St == c2Orphan) {
			out = append(out, move2{k2Apply, i})
		}
	}
	if !s.Up {
		return append(out, move2{K: k2Open})
	}
	if s.Crashes < 1 {
		out = append(out, move2{K: k2Crash})
	}
	if m.due(s) {
		out = append(out, move2{K: k2Fire})
	}
	at, waits := m.target(s)
	for i := uint8(0); i < s.NCalls; i++ {
		switch c := s.Calls[i]; c.St {
		case c2Asked:
			out = append(out, move2{k2Gate, i})
		case c2Withdrawn:
			if m.pol.NoRecheck && s.Crashes == 0 {
				out = append(out, move2{k2Gate, i})
			}
		case c2Sent:
			if c.Applied {
				out = append(out, move2{k2Result, i})
			}
		case c2Recorded:
			out = append(out, move2{k2Admit, i})
		case c2Orphan:
			if !c.Released && waits && at == i && (m.pol.ReleaseAlways || !m.decided(s) && !m.due(s)) {
				out = append(out, move2{k2Release, i})
			}
		}
	}
	if int(s.PC) < len(m.p) && (m.p[s.PC].Op == Ask2 || m.decided(s)) {
		out = append(out, move2{K: k2Step})
	}
	return out
}

func (s *state2) admit(o obs2) {
	if s.NObs == maxObs {
		panic("observation bound reached")
	}
	s.Obs[s.NObs] = o
	s.NObs++
}

// admitFor admits o, which decides the current wait if it is undecided, and
// returns the reading the commit retains.
func (m *machine2) admitFor(s *state2, o obs2) int8 {
	r := noReading
	if m.timed(s) && !s.Fired {
		r = s.reading()
		o.Late = m.eligible(s, o) && !m.decided(s) && r >= s.Deadline
	}
	s.admit(o)
	return r
}

func (m *machine2) fire(s *state2) (vs []string) {
	r := s.reading()
	if r < s.Deadline {
		vs = append(vs, VEarly)
	}
	s.Fired = true
	o, e := obs2{Kind: o2Firing}, Entry2{Kind: "fire", Reading: r}
	at, waits := m.target(s)
	if !waits {
		s.admit(o)
		m.emit(e)
		return vs
	}
	c := &s.Calls[at]
	o.For, e.Arg = at, at
	o.Sent = c.St != c2Asked && c.St != c2Withdrawn && c.St != c2Refused
	e.Sent = o.Sent
	if c.InTime {
		vs = append(vs, VInTime)
	}
	s.admit(o)
	if c.St == c2Asked && !m.pol.NoWithdraw {
		c.St, e.Withdrawn, s.Withdrew = c2Withdrawn, true, true
		s.admit(obs2{Kind: o2Result, For: at})
	}
	if m.pol.Settles && (c.St == c2Sent || c.St == c2Orphan) {
		c.NotSent = true // "it did not happen", which nobody knows
	}
	m.emit(e)
	return vs
}

func (m *machine2) apply(s *state2, mv move2) (vs []string) {
	c := &s.Calls[mv.Arg%maxCalls]
	switch mv.K {
	case k2Tick:
		s.Real++
	case k2Fault:
		if m.clock == Glitch && s.Faults == 0 {
			s.Offset += Jump
		} else {
			s.Offset -= Jump
		}
		s.Faults++
	case k2Crash:
		s.Up = false
		s.Crashes++
		for i := range s.Calls {
			if s.Calls[i].St == c2Sent {
				s.Calls[i].St = c2Orphan
			}
		}
	case k2Open:
		s.Up = true
		m.emit(Entry2{Kind: "open", Reading: noReading})
	case k2Fire:
		return m.fire(s)
	case k2Gate:
		at, waits := m.target(s)
		awaited := waits && at == mv.Arg && m.timed(s) && !s.Fired
		if m.due(s) && (awaited || c.Fenced && !m.pol.NoFence) && !m.pol.LateGate {
			// The timeout is due. An awaited call is withdrawn by it; a
			// refusal for another call follows it in the same commit.
			vs = m.fire(s)
			if awaited {
				return vs
			}
		}
		if c.Fenced {
			c.St, s.Refused = c2Refused, true
			if !c.Unsure {
				vs = append(vs, VOverFull)
			}
			m.emit(Entry2{Kind: "gate", Arg: mv.Arg, Refused: true, Reading: m.admitFor(s, obs2{Kind: o2Result, For: mv.Arg})})
			return vs
		}
		r := noReading
		if awaited {
			if r = s.reading(); r >= s.Deadline {
				vs = append(vs, VPastGate)
			}
		}
		if c.TimedOut || c.NotSent {
			vs = append(vs, VSentAfter)
		}
		c.St = c2Sent
		m.emit(Entry2{Kind: "gate", Arg: mv.Arg, Reading: r})
	case k2Apply:
		c.Applied = true
		if c.NotSent {
			if m.pol.Settles {
				vs = append(vs, VInvented)
			} else {
				vs = append(vs, VNotSent)
			}
		}
		for i := range s.Calls[:s.NCalls] {
			if uint8(i) != mv.Arg && s.Calls[i].Applied && s.Calls[max(uint8(i), mv.Arg)].Unsure {
				vs = append(vs, VDuplicate)
			}
		}
	case k2Result:
		if m.pol.SplitResult {
			at, waits := m.target(s)
			c.St = c2Recorded
			c.InTime = waits && at == mv.Arg && m.timed(s) && !m.decided(s) && s.reading() < s.Deadline
			return nil
		}
		if m.due(s) {
			vs = m.fire(s)
		}
		c.St = c2Known
		m.emit(Entry2{Kind: "result", Arg: mv.Arg, Reading: m.admitFor(s, obs2{Kind: o2Result, For: mv.Arg})})
	case k2Admit:
		if m.due(s) {
			vs = m.fire(s)
		}
		c.St, c.InTime = c2Known, false
		m.admitFor(s, obs2{Kind: o2Result, For: mv.Arg})
	case k2Release:
		c.Released, c.Late, s.Releases, s.Stranded = true, true, true, true
		m.emit(Entry2{Kind: "release", Arg: mv.Arg, Reading: m.admitFor(s, obs2{Kind: o2Release, For: mv.Arg})})
	case k2Step:
		return m.step(s)
	}
	return vs
}

func (m *machine2) step(s *state2) (vs []string) {
	e := Entry2{Kind: "step", Arg: s.PC}
	if m.p[s.PC].Op == Ask2 {
		var n call2
		n.St = c2Asked
		for _, c := range s.Calls[:s.NCalls] {
			unread := (c.TimedOut || c.Released) && !c.Read
			n.Unsure = n.Unsure || unread
			switch {
			case m.pol.NoFence:
			case m.pol.FenceForever:
				n.Fenced = n.Fenced || c.TimedOut || c.Released
			case m.pol.FenceArrival:
				n.Fenced = n.Fenced || unread && c.St != c2Known
			case m.pol.FenceRelease:
				n.Fenced = n.Fenced || unread && !c.Released
			default:
				n.Fenced = n.Fenced || unread
			}
			s.Repeats = s.Repeats || (c.TimedOut || c.Released) && !unread
		}
		s.Calls[s.NCalls] = n
		s.NCalls++
	} else {
		pick := 0
		for !m.eligible(s, s.Obs[pick]) {
			pick++
		}
		o := s.Obs[pick]
		if o.Late {
			vs = append(vs, VLateWins)
		}
		if s.Stranded && o.Kind != o2Release {
			vs = append(vs, VStranded)
		}
		s.Stranded = false
		copy(s.Obs[pick:], s.Obs[pick+1:s.NObs])
		s.NObs--
		s.Obs[s.NObs] = obs2{}
		e.Consumed = o.Kind
		_, waits := m.target(s)
		switch c := &s.Calls[o.For]; {
		case o.Kind == o2Firing && waits:
			s.Timeouts = true
			c.TimedOut = c.TimedOut || o.Sent
			c.NotSent = c.NotSent || !o.Sent
		case o.Kind == o2Result:
			s.Consumed = true
			s.LateReads = s.LateReads || c.TimedOut
			c.Read = true
		}
	}
	e.Reading, e.Deadline = m.enter(s, s.PC+1)
	m.emit(e)
	return vs
}

func (m *machine2) standing(s *state2) (vs []string) {
	if m.timed(s) && !m.decided(s) && s.Up && s.Real == MaxReal && s.Offset == 0 && s.ArmOff == 0 && s.Real-s.ArmReal >= Duration && !m.due(s) {
		vs = append(vs, VLate)
	}
	return vs
}

// Stage2Programs enumerates every program of up to n instructions with a
// deadline on a call. There are at most three calls.
func Stage2Programs(n int) []Program2 {
	var out []Program2
	var grow func(p Program2, calls int, timed bool)
	grow = func(p Program2, calls int, timed bool) {
		if timed {
			out = append(out, append(Program2(nil), p...))
		}
		if len(p) == n {
			return
		}
		for _, in := range []Instr2{{Op: Ask2}, {Op: Last2}, {Op: Last2, Timed: true}, {Op: First2}, {Op: First2, Timed: true}, {Op: Nap2, Timed: true}} {
			c := calls
			switch {
			case in.Op == Ask2 && calls == maxCalls, in.Op == Last2 && calls == 0, in.Op == First2 && calls < 2:
				continue
			case in.Op == Ask2:
				c++
			}
			grow(append(p[:len(p):len(p)], in), c, timed || in.Timed && in.Op != Nap2)
		}
	}
	grow(nil, 0, false)
	return out
}

// LogOf2 returns what the store would retain after path.
func LogOf2(p Program2, clock Clock, path []move2) []Entry2 {
	var log []Entry2
	m := &machine2{p: p, clock: clock, log: &log}
	s := m.initial()
	for _, mv := range path {
		m.apply(&s, mv)
	}
	return log
}

// Summary2 is the outcome of one policy over the family.
type Summary2 struct {
	Policy                       string
	Scenarios, Violating, States int
	Kinds                        map[string]int
	Examples                     map[string]Example
	Reached                      map[string]int // scenarios in which some path did this
	Replayed                     int
	ReplayErrors                 []string
	Forged                       map[string]int
	Accepted                     []string
}

func newSummary2(name string) Summary2 {
	return Summary2{Policy: name, Kinds: map[string]int{}, Examples: map[string]Example{}, Reached: map[string]int{}, Forged: map[string]int{}}
}

func explore2(p Program2, pol Policy2, clock Clock) Summary2 {
	m := &machine2{p: p, pol: pol, clock: clock}
	type node struct {
		s      state2
		parent int32
		by     move2
	}
	out := newSummary2(pol.Name)
	out.Scenarios = 1
	first := m.initial()
	nodes, seen := []node{{s: first, parent: -1}}, map[state2]bool{first: true}
	pathTo := func(i int32, last ...move2) []move2 {
		var path []move2
		for ; nodes[i].parent >= 0; i = nodes[i].parent {
			path = append(path, nodes[i].by)
		}
		for a, b := 0, len(path)-1; a < b; a, b = a+1, b-1 {
			path[a], path[b] = path[b], path[a]
		}
		return append(path, last...)
	}
	found := func(kinds []string, i int32, last ...move2) {
		for _, k := range kinds {
			if out.Kinds[k] == 0 {
				out.Kinds[k] = 1
				ex := Example{Program: p.String(), Clock: clock.String()}
				for _, mv := range pathTo(i, last...) {
					ex.Path = append(ex.Path, mv.String())
				}
				out.Examples[k] = ex
			}
		}
	}
	design := pol == Policy2{Name: pol.Name}
	for i := 0; i < len(nodes); i++ {
		s := nodes[i].s
		found(m.standing(&s), int32(i))
		for name, hit := range map[string]bool{"timeout": s.Timeouts, "result": s.Consumed, "withdrawal": s.Withdrew, "refusal": s.Refused, "release": s.Releases, "late result read": s.LateReads, "repeat after knowing": s.Repeats} {
			if hit {
				out.Reached[name] = 1
			}
		}
		if design && s.Real == MaxReal {
			path := pathTo(int32(i))
			log := LogOf2(p, clock, path)
			out.Replayed++
			if err := ReplayStage2(p, log); err != nil && len(out.ReplayErrors) < 3 {
				out.ReplayErrors = append(out.ReplayErrors, fmt.Sprintf("%v %v: %v", p, path, err))
			}
			for name, forged := range forgeries2(log) {
				for _, l := range forged {
					out.Forged[name]++
					if ReplayStage2(p, l) == nil && len(out.Accepted) < 3 {
						out.Accepted = append(out.Accepted, fmt.Sprintf("%s: %v %v", name, p, path))
					}
				}
			}
		}
		for _, mv := range m.moves(&s) {
			n := s
			found(m.apply(&n, mv), int32(i), mv)
			if !seen[n] {
				seen[n] = true
				nodes = append(nodes, node{n, int32(i), mv})
			}
		}
	}
	out.States = len(nodes)
	if len(out.Kinds) > 0 {
		out.Violating = 1
	}
	return out
}

func (a *Summary2) add(b Summary2) {
	a.Scenarios += b.Scenarios
	a.Violating += b.Violating
	a.States += b.States
	a.Replayed += b.Replayed
	for _, pair := range [][2]map[string]int{{a.Kinds, b.Kinds}, {a.Reached, b.Reached}, {a.Forged, b.Forged}} {
		for k, n := range pair[1] {
			pair[0][k] += n
		}
	}
	for k, ex := range b.Examples {
		if old, ok := a.Examples[k]; !ok || smaller(ex, old) {
			a.Examples[k] = ex
		}
	}
	a.ReplayErrors = append(a.ReplayErrors, b.ReplayErrors...)
	a.Accepted = append(a.Accepted, b.Accepted...)
}

// RunStage2 explores every program of up to maxLen instructions under every
// policy and clock mode.
func RunStage2(maxLen int, policies []Policy2) []Summary2 {
	programs := Stage2Programs(maxLen)
	out := make([]Summary2, len(policies))
	for i, pol := range policies {
		out[i] = newSummary2(pol.Name)
	}
	type job struct {
		pol, prog int
		clock     Clock
	}
	jobs := make(chan job)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for j := range jobs {
				one := explore2(programs[j.prog], policies[j.pol], j.clock)
				mu.Lock()
				out[j.pol].add(one)
				mu.Unlock()
			}
		})
	}
	for pol := range policies {
		for prog := range programs {
			for c := Steady; c <= Glitch; c++ {
				jobs <- job{pol, prog, c}
			}
		}
	}
	close(jobs)
	wg.Wait()
	for i := range out {
		sort.Strings(out[i].ReplayErrors)
		sort.Strings(out[i].Accepted)
	}
	return out
}

// Text2 renders the summaries.
func Text2(all []Summary2) string {
	var b strings.Builder
	for _, s := range all {
		fmt.Fprintf(&b, "%s: violating %d of %d, %d states; reached %v\n", s.Policy, s.Violating, s.Scenarios, s.States, s.Reached)
		kinds := make([]string, 0, len(s.Kinds))
		for k := range s.Kinds {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, k := range kinds {
			ex := s.Examples[k]
			fmt.Fprintf(&b, "    %-28s %5d  %s %s: %s\n", k, s.Kinds[k], ex.Program, ex.Clock, strings.Join(ex.Path, ", "))
		}
		if s.Replayed > 0 {
			fmt.Fprintf(&b, "    replayed %d logs, %d errors; forged %v, %d accepted\n", s.Replayed, len(s.ReplayErrors), s.Forged, len(s.Accepted))
			for i, e := range append(append([]string(nil), s.ReplayErrors...), s.Accepted...) {
				if i < 10 {
					fmt.Fprintln(&b, "      !", e)
				}
			}
		}
	}
	return b.String()
}

// ReplayStage2 checks a log from the program and what the design retains. It
// shares no code with the explorer.
func ReplayStage2(p Program2, log []Entry2) error {
	type item struct {
		kind uint8
		call int
	}
	type call struct {
		gated, refused, withdrawn, answered, released bool
		gateOwner                                     int
		unknown                                       bool // the run was told: sent, no outcome
		read                                          bool
		fenced                                        bool
	}
	var (
		pc, owner int
		deadline  int8
		fired     bool
		sent      bool // what the pending firing says
		queue     []item
		calls     []call
	)
	timed := func() bool { return pc < len(p) && p[pc].Timed }
	target := func() int {
		if pc < len(p) && len(calls) > 0 {
			switch p[pc].Op {
			case Last2:
				return len(calls) - 1
			case First2:
				return 0
			}
		}
		return -1
	}
	next := func() int {
		for i, q := range queue {
			if q.kind == o2Firing || q.call == target() && (q.kind == o2Release || !calls[q.call].released) {
				return i
			}
		}
		return -1
	}
	// admitted checks the reading of an observation and queues it.
	admitted := func(e Entry2, it item) error {
		if (timed() && !fired) != (e.Reading != noReading) {
			return errors.New("a reading is missing or misplaced")
		}
		before := next()
		queue = append(queue, it)
		if e.Reading != noReading && before < 0 && next() >= 0 && e.Reading >= deadline {
			return errors.New("a late observation decided the wait")
		}
		return nil
	}
	reach := func(e Entry2) error {
		fired, deadline = false, e.Deadline
		switch {
		case !timed() && (e.Reading != noReading || e.Deadline != 0):
			return errors.New("a deadline without a timed wait")
		case timed() && (e.Reading == noReading || e.Deadline != e.Reading+Duration):
			return errors.New("the deadline is not the reading plus the duration")
		}
		return nil
	}
	one := func(n int, e Entry2) error {
		if (n == 0) != (e.Kind == "create") {
			return errors.New("misplaced")
		}
		if e.Kind == "gate" || e.Kind == "result" || e.Kind == "release" {
			if int(e.Arg) >= len(calls) {
				return errors.New("no such call")
			}
		}
		switch e.Kind {
		case "create":
			return reach(e)
		case "open":
			owner++
		case "fire":
			if !timed() || fired || next() >= 0 {
				return errors.New("no undecided timed wait")
			}
			if e.Reading == noReading || e.Reading < deadline {
				return errors.New("before the deadline")
			}
			fired = true
			queue = append(queue, item{o2Firing, max(target(), 0)})
			at := target()
			if at < 0 {
				if e.Sent || e.Withdrawn {
					return errors.New("a sleep has no call")
				}
				return nil
			}
			c := &calls[at]
			if int(e.Arg) != at || e.Sent != c.gated {
				return errors.New("the firing misstates whether the call was sent")
			}
			unsent := !c.gated && !c.refused && !c.withdrawn
			if e.Withdrawn != unsent {
				return errors.New("withdrawal")
			}
			sent = c.gated
			if unsent {
				c.withdrawn = true
				queue = append(queue, item{o2Result, at})
			}
		case "gate":
			c := &calls[e.Arg]
			if c.gated || c.refused || c.withdrawn {
				return errors.New("the call is not waiting for dispatch")
			}
			if e.Refused != c.fenced {
				return errors.New("the fence decides otherwise")
			}
			if c.fenced {
				c.refused = true
				return admitted(e, item{o2Result, int(e.Arg)})
			}
			if (timed() && !fired && target() == int(e.Arg)) != (e.Reading != noReading) {
				return errors.New("a dispatch reading is missing or misplaced")
			}
			if e.Reading != noReading && e.Reading >= deadline {
				return errors.New("sent past the deadline")
			}
			c.gated, c.gateOwner = true, owner
		case "result":
			c := &calls[e.Arg]
			if !c.gated || c.answered || c.gateOwner != owner {
				return errors.New("no such call in flight")
			}
			c.answered = true
			return admitted(e, item{o2Result, int(e.Arg)})
		case "release":
			c := &calls[e.Arg]
			if !c.gated || c.answered || c.released || c.gateOwner == owner || target() != int(e.Arg) || next() >= 0 {
				return errors.New("the call cannot be released")
			}
			c.released = true
			return admitted(e, item{o2Release, int(e.Arg)})
		case "step":
			if pc >= len(p) || int(e.Arg) != pc {
				return errors.New("out of place")
			}
			if p[pc].Op == Ask2 {
				if e.Consumed != 0 {
					return errors.New("a request consumes nothing")
				}
				repeat := call{}
				for _, c := range calls {
					repeat.fenced = repeat.fenced || c.unknown && !c.read
				}
				calls = append(calls, repeat)
			} else {
				i := next()
				if i < 0 || queue[i].kind != e.Consumed {
					return errors.New("the wait did not consume what decided it")
				}
				if at := target(); at >= 0 {
					c := &calls[at]
					switch queue[i].kind {
					case o2Firing:
						c.unknown = c.unknown || sent
					case o2Release:
						c.unknown = true
					case o2Result:
						c.read = true
					}
				}
				queue = append(queue[:i:i], queue[i+1:]...)
			}
			pc++
			return reach(e)
		default:
			return errors.New("unknown kind")
		}
		return nil
	}
	for n, e := range log {
		if err := one(n, e); err != nil {
			return fmt.Errorf("entry %d (%s): %w", n, e.Kind, err)
		}
	}
	return nil
}

// forgeries2 returns single edits of a valid log that Replay must reject.
func forgeries2(log []Entry2) map[string][][]Entry2 {
	out := map[string][][]Entry2{}
	armed := int8(0)
	for i, e := range log {
		edit := func(name string, f func(e *Entry2)) {
			l := append([]Entry2(nil), log...)
			f(&l[i])
			out[name] = append(out[name], l)
		}
		if e.Kind == "create" || e.Kind == "step" {
			armed = e.Deadline
			if armed != 0 {
				edit("deadline moved", func(e *Entry2) { e.Deadline++ })
			}
		}
		switch e.Kind {
		case "fire":
			edit("fired early", func(e *Entry2) { e.Reading = armed - 1 })
			edit("sent flag flipped", func(e *Entry2) { e.Sent = !e.Sent })
			edit("withdrawal flipped", func(e *Entry2) { e.Withdrawn = !e.Withdrawn })
			for _, later := range log[i+1:] {
				if later.Kind == "step" {
					out["firing deleted"] = append(out["firing deleted"], append(append([]Entry2(nil), log[:i]...), log[i+1:]...))
					break
				}
			}
			if e.Withdrawn {
				l := append(append([]Entry2(nil), log[:i+1]...), Entry2{Kind: "gate", Arg: e.Arg, Reading: noReading})
				out["withdrawn call sent"] = append(out["withdrawn call sent"], append(l, log[i+1:]...))
			}
		case "gate":
			edit("fence flipped", func(e *Entry2) { e.Refused = !e.Refused })
			if !e.Refused && e.Reading != noReading {
				edit("sent past the deadline", func(e *Entry2) { e.Reading = armed })
				edit("dispatch reading dropped", func(e *Entry2) { e.Reading = noReading })
			}
		case "release":
			if e.Reading != noReading {
				edit("release past the deadline", func(e *Entry2) { e.Reading = armed })
			}
		}
	}
	return out
}
