// Package durabletimers is an independent bounded model of waits with a
// deadline that survive a restart (Phase 5B).
//
// The model does not import the executor. It has its own small program
// language, effect ledger, host clock and replay, so that a wrong assumption
// about time shows up here as a counterexample instead of being inherited
// from the implementation. It explores every interleaving of run steps,
// replies, effect dispatch and settlement, firings, the passing of real time,
// clock faults, and a crash followed by downtime.
//
// A Policy is a set of rules (R1 to R11 of
// docs/foundational/phase5b/00-paper.md). Each rule can be dropped on its own.
//
// Bounded exploration is evidence about the programs and schedules explored.
// It is not a proof.
package durabletimers

import (
	"fmt"
	"strings"
)

// Op is an instruction of the model language.
type Op uint8

const (
	// Recv waits for a reply. Every Recv asks its own question, and the peer
	// may answer it at any time after the run reached it, also too late.
	Recv Op = iota + 1
	// Sleep waits for its deadline only.
	Sleep
	// Req commits an intent for the external action.
	Req
	// Await waits for the result of the latest intent.
	Await
	// Retry commits a new intent for the same action if the previous wait
	// timed out, and does nothing otherwise.
	Retry
)

// Instr is one instruction. Timed gives a wait a deadline of Duration ticks.
type Instr struct {
	Op    Op
	Timed bool
}

// Program is straight-line. A timeout continues at the next instruction, as
// the consumed observation does; what differs is what the run has learned.
type Program []Instr

func (p Program) String() string {
	names := map[Op]string{Recv: "recv", Sleep: "sleep", Req: "req", Await: "await", Retry: "retry"}
	parts := make([]string, len(p))
	for i, in := range p {
		parts[i] = names[in.Op]
		if in.Timed && in.Op != Sleep {
			parts[i] += "/D"
		}
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// Bounds of the exploration.
const (
	Duration = 2  // every deadline, in ticks
	MaxReal  = 4  // real time runs from 0 to MaxReal
	Jump     = 2  // the size of a clock fault
	epoch    = 10 // the clock's value at real time 0, so that readings stay positive
	maxCalls = 3
	maxObs   = 8
)

// Clock is a clock fault mode. The host clock reads real time plus an offset.
type Clock uint8

const (
	// Steady has offset 0 throughout.
	Steady Clock = iota
	// Back may step back by Jump once, at any point.
	Back
	// Glitch may step forward by Jump once, and later back again.
	Glitch
)

func (c Clock) String() string { return [...]string{"steady", "back", "glitch"}[c] }

// Policy says which rules hold. The zero Policy is the full rule set of H1.
type Policy struct {
	Name string
	// R1 alternatives.
	ArmLate     bool // the clock is read in a commit after the one that reaches the wait
	ArmVolatile bool // the deadline is recomputed from the duration at every open
	EffectTimer bool // H0a: the timer is an effect; a crash in flight makes it unknown
	// R2 alternative, H0b: the step reads the clock and nothing is recorded.
	ClockBranch bool
	AnyFiring   bool // drops R3
	FiringFirst bool // drops R4: a pending firing beats an earlier reply
	NoDueFirst  bool // drops R5
	AnyReply    bool // drops R6
	Settles     bool // drops R7: a timeout records "not applied"
	NoWithdraw  bool // drops R8
	NoFence     bool // drops R9
	HighWater   bool // drops R10: readings are clamped to the highest one so far
	NoDisarm    bool // drops R11 for a wait that is already decided
	// Stage1 is not a dropped rule. It is how the production design of stage 1
	// keeps R5: a reply admitted when the timer is due adds the firing first,
	// in the same commit, and only the commits that need a reading retain one
	// (stage1.go).
	Stage1 bool
	// LoopBody, when set, reads the program as an unrolled loop with a body of
	// that many instructions and identifies a question by its instruction
	// instead of its history position, as a match on the port alone does.
	LoopBody uint8
}

// Policies is the set the report evaluates. AnyFiring and FiringFirst can only
// matter when a firing can coexist with an earlier observation, which R11
// excludes, so each is also evaluated without R11.
func Policies() []Policy {
	return []Policy{
		{Name: "full"},
		{Name: "H0a timer-as-effect", EffectTimer: true},
		{Name: "H0b clock-at-step", ClockBranch: true, NoDueFirst: true},
		{Name: "R1 armed-later", ArmLate: true},
		{Name: "R1 armed-per-open", ArmVolatile: true},
		{Name: "R3 any-firing", AnyFiring: true},
		{Name: "R4 firing-first", FiringFirst: true},
		{Name: "R5 no-due-first", NoDueFirst: true},
		{Name: "R6 any-reply", AnyReply: true},
		{Name: "R7 timeout-settles", Settles: true},
		{Name: "R8 no-withdraw", NoWithdraw: true},
		{Name: "R9 no-fence", NoFence: true},
		{Name: "R10 high-water clock", HighWater: true},
		{Name: "R11 no-disarm", NoDisarm: true},
		{Name: "R3+R11", AnyFiring: true, NoDisarm: true},
		{Name: "R4+R11", FiringFirst: true, NoDisarm: true},
	}
}

// Violation kinds.
const (
	VMoved       = "deadline_moved"            // the deadline is not (reading at the wait) + D
	VLate        = "late_on_a_good_clock"      // D has passed on a correct clock and the timer is not due
	VNever       = "never_fires"               // no later clock reading can make the timer fire
	VEarly       = "fired_before_its_deadline" // the clock had not reached the deadline
	VNoEvidence  = "timeout_without_evidence"  // the log cannot show that the deadline had passed
	VStaleFiring = "stale_firing_consumed"     // a wait ended by another wait's timer
	VOrder       = "log_order_inverted"        // an earlier eligible observation was passed over
	VLateWins    = "accepted_after_deadline"   // an observation admitted at or after the deadline won
	VWrongReply  = "reply_to_another_question" // a wait consumed the answer to an earlier one
	VInvented    = "invented_outcome"          // recorded as not applied, and the world applied it
	VSentAfter   = "sent_after_timeout"        // dispatched after the run was told it timed out
	VDuplicate   = "applied_twice"             // the world applied one logical action twice
)

// Call states.
const (
	callNone uint8 = iota
	callRequested
	callInflight
	callUnknown
	callKnown
	callWithdrawn // settled: never dispatched
	callRefused   // settled: a duplicate of a timed-out call, never dispatched
	callClaimed   // R7 dropped: settled as "not applied" by the timeout
)

type call struct {
	St       uint8
	Applied  bool
	TimedOut bool // a wait on it ended by its deadline
}

// Observation kinds.
const (
	obsReply uint8 = iota + 1
	obsFiring
	obsResult
)

type obs struct {
	Kind uint8
	For  uint8 // the wait (reply, firing) or the call (result)
	Late bool  // admitted for the current wait at or after its deadline
}

// Timer states of the current wait.
const (
	timerNone uint8 = iota
	timerUnarmed
	timerInflight // EffectTimer: dispatched
	timerLost     // EffectTimer: outcome unknown after a crash
	timerArmed
)

// state is comparable, so it is its own key.
type state struct {
	Real     uint8
	Offset   int8
	Faults   uint8 // clock faults used
	Up       bool
	Crashes  uint8
	High     int8 // highest reading committed (HighWater)
	PC       uint8
	Timer    uint8
	Deadline int8 // as the policy keeps it
	TrueDl   int8 // reading at the commit that reached the wait, plus D
	ArmReal  uint8
	ArmOff   int8
	TimedOut bool // outcome of the last wait
	Asked    [6]bool
	Answered [6]bool
	Fired    [6]bool
	NCalls   uint8
	Calls    [maxCalls]call
	NObs     uint8
	Obs      [maxObs]obs // pending, in admission order
	// Counters that keep the family honest about vacuity, saturating at 1.
	Timeouts, Consumed, Withdrew, Refused bool
}

// Move kinds.
type moveKind uint8

const (
	mTick moveKind = iota + 1
	mFault
	mCrash
	mOpen
	mArm
	mTimerDispatch
	mFire
	mReply
	mDispatch
	mApply
	mAnswer
	mStep
)

type move struct {
	K   moveKind
	Arg uint8
}

func (m move) String() string {
	switch m.K {
	case mTick:
		return "tick"
	case mFault:
		return "clock-fault"
	case mCrash:
		return "crash"
	case mOpen:
		return "open"
	case mArm:
		return "arm"
	case mTimerDispatch:
		return "dispatch-timer"
	case mFire:
		return fmt.Sprintf("fire(wait%d)", m.Arg)
	case mReply:
		return fmt.Sprintf("admit-reply(to wait%d)", m.Arg)
	case mDispatch:
		return fmt.Sprintf("dispatch(call%d)", m.Arg)
	case mApply:
		return fmt.Sprintf("world-applies(call%d)", m.Arg)
	case mAnswer:
		return fmt.Sprintf("record-result(call%d)", m.Arg)
	}
	return "step"
}

// machine is one program under one policy and clock mode.
type machine struct {
	p     Program
	pol   Policy
	clock Clock
	log   *[]Entry // when set, apply appends what the store would retain
}

func (m *machine) emit(e Entry) {
	if m.log != nil {
		*m.log = append(*m.log, e)
	}
}

// reading is the clock value a commit made now would use.
func (m *machine) reading(s *state) int8 {
	r := epoch + int8(s.Real) + s.Offset
	if m.pol.HighWater && s.High > r {
		return s.High
	}
	return r
}

func (m *machine) commit(s *state) int8 {
	r := m.reading(s)
	if m.pol.HighWater {
		s.High = max(s.High, r)
	}
	return r
}

func isWait(op Op) bool { return op == Recv || op == Sleep || op == Await }

func (m *machine) waiting(s *state) (Instr, bool) {
	if int(s.PC) >= len(m.p) {
		return Instr{}, false
	}
	in := m.p[s.PC]
	return in, isWait(in.Op)
}

// eligible reports whether the current wait would accept o under the policy.
// Exact uses R3 and R6 whatever the policy says.
func (m *machine) eligible(s *state, o obs, exact bool) bool {
	in, ok := m.waiting(s)
	if !ok {
		return false
	}
	switch o.Kind {
	case obsReply:
		return in.Op == Recv && (o.For == s.PC || !exact && (m.pol.AnyReply || m.pol.LoopBody > 0 && o.For%m.pol.LoopBody == s.PC%m.pol.LoopBody))
	case obsFiring:
		return in.Timed && (o.For == s.PC || m.pol.AnyFiring && !exact)
	case obsResult:
		return in.Op == Await && s.NCalls > 0 && o.For == s.NCalls-1
	}
	return false
}

func (m *machine) decided(s *state) bool {
	for _, o := range s.Obs[:s.NObs] {
		if m.eligible(s, o, false) {
			return true
		}
	}
	return false
}

func (m *machine) due(s *state) bool {
	in, ok := m.waiting(s)
	if !ok || !in.Timed || s.Fired[s.PC] || m.pol.ClockBranch {
		return false
	}
	if s.Timer != timerArmed && s.Timer != timerInflight {
		return false
	}
	return m.reading(s) >= s.Deadline && (m.pol.NoDisarm || !m.decided(s))
}

// enter puts the run at pc in the current commit.
func (m *machine) enter(s *state, pc uint8, r int8) {
	s.PC = pc
	s.Timer, s.Deadline, s.TrueDl, s.ArmReal, s.ArmOff = timerNone, 0, 0, 0, 0
	in, ok := m.waiting(s)
	if !ok {
		return
	}
	if in.Op == Recv {
		s.Asked[pc] = true
	}
	if !in.Timed {
		return
	}
	s.TrueDl, s.ArmReal, s.ArmOff = r+Duration, s.Real, s.Offset
	if m.pol.ArmLate || m.pol.EffectTimer {
		s.Timer = timerUnarmed
		return
	}
	s.Timer, s.Deadline = timerArmed, r+Duration
}

func (m *machine) initial() state {
	s := state{Up: true}
	m.enter(&s, 0, m.commit(&s))
	e := Entry{Kind: "create", Reading: m.reading(&s), Deadline: s.Deadline}
	if m.pol.Stage1 && e.Deadline == 0 {
		e.Reading = noReading
	}
	m.emit(e)
	return s
}

func (m *machine) moves(s *state) []move {
	var out []move
	if s.Real < MaxReal {
		out = append(out, move{K: mTick})
	}
	if limit := [...]uint8{0, 1, 2}[m.clock]; s.Faults < limit {
		out = append(out, move{K: mFault})
	}
	for i := uint8(0); i < s.NCalls; i++ {
		c := s.Calls[i]
		if !c.Applied && (c.St == callInflight || c.St == callUnknown || c.St == callClaimed) {
			out = append(out, move{mApply, i})
		}
	}
	if !s.Up {
		return append(out, move{K: mOpen})
	}
	if s.Crashes < 1 {
		out = append(out, move{K: mCrash})
	}
	if m.due(s) {
		out = append(out, move{mFire, s.PC})
		if m.pol.Stage1 {
			return m.replies(s, out) // a reply brings the firing with it
		}
		if !m.pol.NoDueFirst {
			return out // R5: nothing else commits at this reading
		}
	}
	if s.Timer == timerUnarmed {
		if m.pol.EffectTimer {
			out = append(out, move{K: mTimerDispatch})
		} else {
			out = append(out, move{K: mArm})
		}
	}
	out = m.replies(s, out)
	for i := uint8(0); i < s.NCalls; i++ {
		switch c := s.Calls[i]; {
		case c.St == callRequested:
			out = append(out, move{mDispatch, i})
		case c.St == callInflight && c.Applied:
			out = append(out, move{mAnswer, i})
		}
	}
	if int(s.PC) < len(m.p) {
		if in, wait := m.waiting(s); !wait || m.decided(s) || m.pol.ClockBranch && in.Timed && m.reading(s) >= s.Deadline {
			out = append(out, move{K: mStep})
		}
	}
	return out
}

func (m *machine) replies(s *state, out []move) []move {
	for w := range m.p {
		if s.Asked[w] && !s.Answered[w] {
			out = append(out, move{mReply, uint8(w)})
		}
	}
	return out
}

func (s *state) admit(o obs) {
	if s.NObs == maxObs {
		panic("observation bound reached")
	}
	s.Obs[s.NObs] = o
	s.NObs++
}

// timeOutCall applies a timeout to the call the current wait is on, and
// reports whether it withdrew the call.
func (m *machine) timeOutCall(s *state) bool {
	if m.p[s.PC].Op != Await {
		return false
	}
	i := s.NCalls - 1
	c := &s.Calls[i]
	c.TimedOut = true
	switch {
	case c.St == callRequested && !m.pol.NoWithdraw:
		c.St = callWithdrawn
		s.Withdrew = true
		s.admit(obs{Kind: obsResult, For: i})
		return true
	case m.pol.Settles && (c.St == callInflight || c.St == callUnknown || c.St == callRequested):
		c.St = callClaimed
	}
	return false
}

// apply makes one move and returns the violations it causes.
func (m *machine) apply(s *state, mv move) (vs []string) {
	switch mv.K {
	case mTick:
		s.Real++
	case mFault:
		if m.clock == Glitch && s.Faults == 0 {
			s.Offset += Jump
		} else {
			s.Offset -= Jump
		}
		s.Faults++
	case mCrash:
		// Every earlier commit is durable. A call in flight has no result
		// and never will.
		s.Up = false
		s.Crashes++
		for i := range s.Calls {
			if s.Calls[i].St == callInflight {
				s.Calls[i].St = callUnknown
			}
		}
		if s.Timer == timerInflight {
			s.Timer = timerLost
		}
	case mOpen:
		s.Up = true
		r := m.commit(s)
		if m.pol.Stage1 {
			m.emit(Entry{Kind: "open", Reading: noReading})
		} else {
			m.emit(Entry{Kind: "open", Reading: r})
		}
		if m.pol.ArmVolatile && s.Timer == timerArmed && !s.Fired[s.PC] {
			s.Deadline = r + Duration
			if s.Deadline != s.TrueDl {
				vs = append(vs, VMoved)
			}
		}
	case mArm, mTimerDispatch:
		r := m.commit(s)
		s.Deadline, s.Timer = r+Duration, timerArmed
		if mv.K == mTimerDispatch {
			s.Timer = timerInflight
		}
		if s.Deadline != s.TrueDl {
			vs = append(vs, VMoved)
		}
	case mFire:
		r := m.commit(s)
		if r < s.TrueDl {
			vs = append(vs, VEarly)
		}
		s.Fired[mv.Arg] = true
		s.admit(obs{Kind: obsFiring, For: mv.Arg})
		withdrew := m.timeOutCall(s)
		m.emit(Entry{Kind: "fire", Arg: mv.Arg, Reading: r, Withdrawn: withdrew})
	case mReply:
		if m.pol.Stage1 && m.due(s) {
			vs = m.apply(s, move{mFire, s.PC})
		}
		r := m.commit(s)
		s.Answered[mv.Arg] = true
		o := obs{Kind: obsReply, For: mv.Arg}
		o.Late = m.late(s, o, r)
		s.admit(o)
		if in, ok := m.waiting(s); m.pol.Stage1 && (!ok || !in.Timed || s.Fired[s.PC]) {
			r = noReading
		}
		m.emit(Entry{Kind: "reply", Arg: mv.Arg, Reading: r})
	case mDispatch:
		r := m.commit(s)
		c := &s.Calls[mv.Arg]
		if c.TimedOut {
			vs = append(vs, VSentAfter)
		}
		c.St = callInflight
		m.emit(Entry{Kind: "dispatch", Arg: mv.Arg, Reading: r})
	case mApply:
		s.Calls[mv.Arg].Applied = true
		if s.Calls[mv.Arg].St == callClaimed {
			vs = append(vs, VInvented)
		}
		n := 0
		for _, c := range s.Calls {
			if c.Applied {
				n++
			}
		}
		if n > 1 {
			vs = append(vs, VDuplicate)
		}
	case mAnswer:
		r := m.commit(s)
		s.Calls[mv.Arg].St = callKnown
		o := obs{Kind: obsResult, For: mv.Arg}
		o.Late = m.late(s, o, r)
		s.admit(o)
		m.emit(Entry{Kind: "result", Arg: mv.Arg, Reading: r})
	case mStep:
		vs = m.step(s)
	}
	return vs
}

func (m *machine) late(s *state, o obs, r int8) bool {
	in, ok := m.waiting(s)
	return ok && in.Timed && m.eligible(s, o, false) && !m.decided(s) && r >= s.TrueDl
}

func (m *machine) step(s *state) (vs []string) {
	r := m.commit(s)
	in := m.p[s.PC]
	e := Entry{Kind: "step", Arg: s.PC, Reading: r, Consumed: -1}
	switch in.Op {
	case Req, Retry:
		if in.Op == Retry && !s.TimedOut {
			break
		}
		c := call{St: callRequested}
		if in.Op == Retry {
			prev := s.Calls[s.NCalls-1]
			if prev.TimedOut && prev.St != callWithdrawn && !m.pol.NoFence {
				c.St = callRefused
				s.Refused = true
				s.admit(obs{Kind: obsResult, For: s.NCalls})
				e.Refused = true
			}
		}
		s.Calls[s.NCalls] = c
		s.NCalls++
	default:
		pick := -1
		for i, o := range s.Obs[:s.NObs] {
			if !m.eligible(s, o, false) {
				continue
			}
			if pick < 0 || m.pol.FiringFirst && o.Kind == obsFiring && s.Obs[pick].Kind != obsFiring {
				pick = i
			}
		}
		if pick < 0 { // ClockBranch: the deadline has passed and nothing says so
			vs = append(vs, VNoEvidence)
			m.timeOutCall(s)
			s.TimedOut, s.Timeouts = true, true
			break
		}
		o := s.Obs[pick]
		for _, before := range s.Obs[:pick] {
			if m.eligible(s, before, true) {
				vs = append(vs, VOrder)
			}
		}
		switch {
		case o.Kind == obsFiring && o.For != s.PC:
			vs = append(vs, VStaleFiring)
		case o.Kind == obsReply && o.For != s.PC:
			vs = append(vs, VWrongReply)
		}
		if o.Late {
			vs = append(vs, VLateWins)
		}
		copy(s.Obs[pick:], s.Obs[pick+1:s.NObs])
		s.NObs--
		s.Obs[s.NObs] = obs{}
		s.TimedOut = o.Kind == obsFiring
		s.Timeouts = s.Timeouts || s.TimedOut
		s.Consumed = s.Consumed || !s.TimedOut
		e.Consumed, e.ConsumedKind = int8(o.For), o.Kind
	}
	m.enter(s, s.PC+1, r)
	e.Deadline = s.Deadline
	if m.pol.Stage1 && e.Deadline == 0 {
		e.Reading = noReading
	}
	m.emit(e)
	return vs
}

// standing returns violations of the state itself. A lost timer never fires. A
// timer is late when time is over, the clock is right now and was right when
// the wait began, D has passed, and the timer is still not due.
func (m *machine) standing(s *state) (vs []string) {
	in, ok := m.waiting(s)
	if !ok || !in.Timed || m.decided(s) || m.pol.ClockBranch {
		return nil
	}
	if s.Timer == timerLost {
		vs = append(vs, VNever)
	}
	if s.Up && s.Real == MaxReal && s.Offset == 0 && s.ArmOff == 0 && s.Real-s.ArmReal >= Duration && !m.due(s) {
		vs = append(vs, VLate)
	}
	return vs
}
