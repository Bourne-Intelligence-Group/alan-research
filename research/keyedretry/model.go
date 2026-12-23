// Package keyedretry is an independent bounded model of sending an effect again
// under the provider's idempotency key after its outcome became unknown
// (Phase 5C).
//
// The model does not import the executor. It has one effect, a store that
// records sends, a network, a provider that keeps keys for a while, a host
// clock and owners that crash. It explores every interleaving of them.
//
// A Policy drops rules (K1 to K9 of docs/foundational/phase5c/00-paper.md) and
// a World drops assumptions about the provider, the network and the clock (A1
// to A7).
//
// Bounded exploration is evidence about the schedules explored. It is not a
// proof.
package keyedretry

import "fmt"

// Policy says which rules are dropped. The zero Policy is the full rule set.
type Policy struct {
	Name           string
	NoResend       bool // today's rule for adapters: an unknown call is never sent again
	Unrecorded     bool // drops K1: a resend leaves no record
	FreshKey       bool // drops K2: a resend gets a new key
	ChangedBytes   bool // drops K3: a resend is built again and differs
	NoWindow       bool // drops K4: H0a
	Sliding        bool // K4 variant, H0b: the window counts from the latest send
	IgnoreLifetime bool // K4 variant: the time a send may spend on its way is ignored
	OneTickLate    bool // K4 variant: the window is one tick longer
	AnyRefusal     bool // drops K5: every refusal settles the effect as not applied
	ErrorSettles   bool // drops K6: a stored error settles the effect as not applied
	SendAfterEnd   bool // drops K7 for a released effect
	SendSettled    bool // drops K7 for a settled effect
	FirstEpoch     bool // drops K8: a release looks at the first send only
	OtherScope     bool // drops K9: a resend goes to another region or account
	RefuseBackward bool // adds a check: no resend at a reading below an earlier one
	// Deadline is the alternative design. Every send carries one absolute
	// deadline, the provider refuses to execute after it and keeps the key
	// until then, and the host checks no window.
	Deadline bool

	// Waits adds the run's side (02-production-design.md): its wait for the
	// call can time out once and be taken up again, it reads a settled result,
	// and it can then ask for the same thing once more under a new key.
	Waits          bool
	SendTimedOut   bool // drops K7 for a wait that has timed out
	FenceOnRefusal bool // a refused resend lifts the fence on asking again

	// The maintainer's conditions of 2026-12-23 (02-production-design.md).
	Mark       bool // K10: an observed clock regression ends resending for good
	MarkPauses bool // K10 variant: only while the reading is below the mark
	OwnReading bool // K10 variant: the check before a call ignores the mark
	Stop       bool // K11: a stored error or a key mismatch ends resending
	SendAnyway bool // drops K11, but still records why sending should have ended
	Contradict bool // reports an answer that contradicts the settlement
}

// World says which assumptions are dropped. The zero World keeps all of them.
type World struct {
	Name       string
	NotAtomic  bool // drops A1: the effect may be applied and its key lost
	EarlyPurge bool // drops A2
	Unbounded  bool // drops A3: a send may arrive at any later time
	BadClock   bool // drops A4: the clock may step once, and may start off
	Untruthful bool // drops A5: a stored answer may be wrong
	Overlap    bool // drops A6: a concurrent request executes too
	Repeats    bool // drops A7: the network or a library may deliver a send twice
	// Observed: with BadClock, the store sees every step back when it happens.
	Observed bool
	// HostPause: a host may sleep between a send's commit and the call. What
	// bounds the send's arrival is then the check before the call, by the
	// host's clock, and what it left of the lifetime.
	HostPause bool
}

// Bounds are the parameters of one exploration, in ticks of real time.
type Bounds struct {
	W, L, Max, Jump int8
}

const (
	maxSends  = 3
	maxEpochs = 3
)

// Class is what an answer says.
type Class uint8

const (
	// NoAnswer is the absence of an answer.
	NoAnswer Class = iota
	// Applied is a stored answer: the effect was applied under this key.
	Applied
	// Failed is a stored answer: it was executed under this key, applied
	// nothing, and never will.
	Failed
	// StoredError is a stored answer that does not say which.
	StoredError
	// Refused says that this one request was not executed: a bad credential, a
	// rate limit, a duplicate in progress, a mismatch, an expired deadline.
	Refused
	// Mismatch says that the key is held by a request with other content.
	Mismatch
)

func (c Class) String() string {
	return [...]string{"none", "applied", "failed", "stored-error", "refused", "mismatch"}[c]
}

// slot is where the provider looks the key up: keys are kept per scope.
func (x send) slot() uint8 { return max(x.key, x.scope) }

type phase uint8

const (
	gone phase = iota
	queued
	wire
)

type send struct {
	reading, epoch, at int8
	key, scope, bytes  uint8
	recorded           bool
	phase              phase
	answer             Class
}

type keyState uint8

const (
	absent keyState = iota
	executing
	stored
)

type record struct {
	state  keyState
	at     int8
	bytes  uint8
	by     uint8
	answer Class
}

// state is comparable, so it is its own key in the visited set.
type state struct {
	now, offset, epoch int8
	up, stepped        bool
	repeated           bool
	n                  uint8
	sends              [maxSends]send
	keys               [maxSends]record
	applied            uint8
	// The store's settlement: what it recorded, from which send and class, and
	// how many sends were recorded before it.
	result, resultClass     Class
	resultFrom, resultAfter uint8
	released                bool
	releaseEpoch            int8
	releaseAfter            uint8

	// Used only with Policy.Waits.
	wait                    waitState
	timeoutAfter, waitAfter uint8 // sends recorded before each
	resendRefused           bool
	read                    Class // the result that the run has read
	askedAgain              bool  // the same action went out as a new call

	// Used only with Policy.Mark, MarkPauses and Stop.
	mark         int8  // the highest reading retained
	regressAfter uint8 // sends recorded before the first observed regression
	stop         Class // the answer that ended resending
	stopFrom     uint8
	stopAfter    uint8
}

type waitState uint8

const (
	waiting waitState = iota
	timedOut
	waitingAgain
)

// Violations.
const (
	VTwice      = "applied_twice"
	VInvented   = "invented_outcome"
	VAfter      = "sent_after_release"
	VBytes      = "applied_other_request"
	VUnrecorded = "send_without_record"
	VUnwaited   = "resent_after_timeout"
	VUnaware    = "applied_again_unaware"
	VStopped    = "resent_after_stop"
	VContradict = "contradictory_answer"
)

type step struct {
	name string
	to   state
	bad  string
}

type machine struct {
	Policy
	World
	Bounds
}

func (m machine) initial() []state {
	offsets := []int8{0}
	if m.BadClock {
		offsets = []int8{0, m.Jump, -m.Jump}
	}
	var out []state
	for _, o := range offsets {
		s := state{offset: o, epoch: 1, up: true, n: 1}
		m.observe(&s)
		s.sends[0] = send{reading: o, epoch: 1, recorded: true, phase: queued}
		out = append(out, s)
	}
	return out
}

func (s *state) reading() int8 { return s.now + s.offset }

func (s *state) recordedSends() (n uint8) {
	for i := range s.n {
		if s.sends[i].recorded {
			n++
		}
	}
	return n
}

// observe retains a clock reading and reports a regression.
func (m machine) observe(s *state) {
	r := s.reading()
	if !m.Mark && !m.MarkPauses {
		return
	}
	if r < s.mark && s.n > 0 && s.regressAfter == 0 {
		s.regressAfter = s.recordedSends()
	}
	if m.Mark {
		s.mark = r
	} else {
		s.mark = max(s.mark, r)
	}
}

func (m machine) clockAllows(s *state) bool {
	switch {
	case m.Mark:
		return s.regressAfter == 0 && s.reading() >= s.mark
	case m.MarkPauses:
		return s.reading() >= s.mark
	}
	return true
}

// windowOpen is K4 and its variants.
func (m machine) windowOpen(s *state) bool {
	if m.RefuseBackward {
		for i := range s.n {
			if s.reading() < s.sends[i].reading {
				return false
			}
		}
	}
	if m.NoWindow || m.Deadline {
		return true
	}
	from, reach := s.sends[0].reading, s.reading()+m.L
	if m.Sliding {
		from = s.sends[s.n-1].reading
	}
	if m.IgnoreLifetime {
		reach = s.reading()
	}
	if m.OneTickLate {
		reach--
	}
	return reach < from+m.W
}

func (m machine) mayResend(s *state) bool {
	return !m.NoResend && s.up && s.n < maxSends &&
		(s.result == NoAnswer || m.SendSettled) &&
		(!s.released || m.SendAfterEnd) && m.windowOpen(s) &&
		(s.wait != timedOut || m.SendTimedOut) && m.clockAllows(s) &&
		(s.stop == NoAnswer || m.SendAnyway)
}

func (m machine) steps(s state) []step {
	var out []step
	add := func(to state, bad string, format string, args ...any) {
		if bad == "" {
			bad = outcomeViolation(&to)
		}
		m.forget(&to)
		out = append(out, step{fmt.Sprintf(format, args...), to, bad})
	}

	if s.now < m.Max {
		t := s
		t.now++
		if !m.Unbounded {
			for i := range t.n {
				if x := &t.sends[i]; x.phase != gone && t.now > x.at+m.L && !(m.HostPause && x.phase == queued) {
					x.phase = gone
				}
			}
		}
		add(t, "", "tick")
	}
	if m.BadClock && !s.stepped {
		for _, j := range []int8{m.Jump, -m.Jump} {
			t := s
			if m.Observed {
				m.observe(&t)
			}
			t.stepped, t.offset = true, t.offset+j
			if m.Observed {
				m.observe(&t)
			}
			add(t, "", "clock %+d", j)
		}
	}
	if s.up && s.epoch < maxEpochs {
		t := s
		t.up = false
		for i := range t.n {
			// A send that has not left dies with its owner. So do the answers
			// the owner was waiting for. A send on the wire does not.
			if t.sends[i].phase == queued {
				t.sends[i].phase = gone
			}
			t.sends[i].answer = NoAnswer
		}
		add(t, "", "crash")
	}
	if !s.up {
		t := s
		t.up = true
		t.epoch++
		m.observe(&t)
		add(t, "", "open")
	}
	if m.mayResend(&s) {
		t := s
		x := send{reading: s.reading(), epoch: s.epoch, at: s.now, recorded: !m.Unrecorded, phase: queued}
		if m.FreshKey {
			x.key = s.n
		}
		if m.OtherScope {
			x.scope = s.n
		}
		if m.ChangedBytes {
			x.bytes = 1
		}
		t.sends[t.n] = x
		t.n++
		bad := ""
		if s.wait == timedOut {
			bad = VUnwaited
		}
		if s.stop != NoAnswer {
			bad = VStopped
		}
		m.observe(&t)
		add(t, bad, "resend %d", t.n)
	}
	if m.Waits && s.up {
		m.run(s, add)
	}
	if s.up && s.result == NoAnswer && !s.released && s.wait != timedOut {
		last := s.sends[0].epoch
		if !m.FirstEpoch {
			for i := range s.n {
				if s.sends[i].recorded {
					last = max(last, s.sends[i].epoch)
				}
			}
		}
		if last < s.epoch {
			t := s
			t.released, t.releaseEpoch, t.releaseAfter = true, s.epoch, s.recordedSends()
			add(t, "", "release")
		}
	}
	for i := range s.n {
		x := s.sends[i]
		if x.phase == queued && s.up {
			t := s
			t.sends[i].phase = wire
			if m.HostPause {
				m.observe(&t)
				age := s.reading() - x.reading
				if age < 0 || age > m.L || t.regressAfter != 0 && !m.OwnReading {
					t.sends[i].phase = gone
					add(t, "", "not called %d", i+1)
					continue
				}
				t.sends[i].at = s.now - age
			}
			bad := ""
			if !x.recorded {
				bad = VUnrecorded
			}
			if s.released {
				bad = VAfter
			}
			add(t, bad, "leave %d", i+1)
		}
		if x.phase == wire {
			m.arrive(s, i, add)
		}
		if x.answer != NoAnswer && s.up && x.epoch == s.epoch {
			t := s
			t.sends[i].answer = NoAnswer
			m.observe(&t)
			bad := ""
			if (x.answer == Applied || x.answer == Failed) && s.result != NoAnswer && x.answer != s.result {
				bad = VContradict
			}
			if m.Stop && (x.answer == StoredError || x.answer == Mismatch) && t.result == NoAnswer && t.stop == NoAnswer && !t.released {
				t.stop, t.stopFrom, t.stopAfter = x.answer, i, t.recordedSends()
			}
			if m.FenceOnRefusal && x.answer == Refused && t.recordedSends() > 1 {
				t.resendRefused = true
			}
			m.account(&t, i, x.answer)
			add(t, bad, "answer %d %s", i+1, x.answer)
		}
	}
	for k := range s.keys {
		if s.keys[k].state == executing {
			m.finish(s, k, add)
		}
	}
	return out
}

// run is what the program can do when its wait can time out. A timeout may come
// at any moment, which covers every deadline.
func (m machine) run(s state, add func(state, string, string, ...any)) {
	if s.wait == waiting && s.result == NoAnswer && !s.released {
		t := s
		t.wait, t.timeoutAfter = timedOut, s.recordedSends()
		add(t, "", "wait times out")
	}
	if s.wait == timedOut {
		t := s
		t.wait, t.waitAfter = waitingAgain, s.recordedSends()
		add(t, "", "waits again")
	}
	if s.wait != timedOut && s.result != NoAnswer && s.read == NoAnswer {
		t := s
		t.read = s.result
		add(t, "", "reads %s", s.result)
	}
	if !s.askedAgain && (s.read != NoAnswer || s.resendRefused) {
		t := s
		t.askedAgain = true
		add(t, "", "asks again")
	}
}

// arrive is the provider receiving one request.
func (m machine) arrive(s state, i uint8, add func(state, string, string, ...any)) {
	bases := []state{s}
	bases[0].sends[i].phase = gone
	if m.Repeats && !s.repeated {
		again := s // the same request will arrive once more
		again.repeated = true
		bases = append(bases, again)
	}
	for _, t := range bases {
		x := t.sends[i]
		key := t.keys[x.slot()]
		reply := func(c Class, what string) {
			u := t
			u.sends[i].answer = c
			add(u, "", "arrive %d: %s", i+1, what)
		}
		// The deadline is the first send's reading plus W, the same in every
		// send. The provider compares it with its own clock.
		deadline := t.sends[0].reading + m.W
		if key.state == executing {
			if m.Overlap {
				u := t
				u.applied++
				u.sends[i].answer = Applied
				add(u, "", "arrive %d: executed beside another", i+1)
			}
			reply(Refused, "in progress")
			continue
		}
		purged := t.now >= key.at+m.W
		if m.Deadline {
			purged = t.now >= deadline
		}
		if key.state == stored {
			if key.bytes != x.bytes {
				if m.Stop {
					reply(Mismatch, "mismatch")
				} else {
					reply(Refused, "mismatch")
				}
			}
			reply(key.answer, "stored "+key.answer.String())
			if !purged && !m.EarlyPurge {
				continue
			}
		}
		// The key is unknown to the provider: never seen, or forgotten.
		reply(Refused, "refused before execution")
		if m.Deadline && t.now >= deadline {
			continue
		}
		u := t
		u.keys[x.slot()] = record{state: executing, at: t.now, bytes: x.bytes, by: i}
		add(u, "", "arrive %d: executes", i+1)
	}
}

// finish ends an execution. Applying the effect and storing its answer is one
// step unless A1 is dropped.
func (m machine) finish(s state, k int, add func(state, string, string, ...any)) {
	key := s.keys[k]
	end := func(answer Class, applies, keep bool, what string) {
		t := s
		bad := ""
		if applies {
			t.applied++
			if key.bytes != 0 {
				bad = VBytes
			}
		}
		if keep {
			t.keys[k].state, t.keys[k].answer = stored, answer
			t.sends[key.by].answer = answer
		} else {
			t.keys[k] = record{}
		}
		add(t, bad, "finish: %s", what)
	}
	end(Applied, true, true, "applied")
	end(Failed, false, true, "failed for good")
	end(StoredError, true, true, "applied, stored an error")
	end(StoredError, false, true, "not applied, stored an error")
	if m.NotAtomic {
		end(NoAnswer, true, false, "applied, key lost")
	}
	if m.Untruthful {
		end(Applied, false, true, "says applied, is not")
		end(Failed, true, true, "says failed, is applied")
	}
}

// account is what the store concludes from an answer.
func (m machine) account(s *state, i uint8, c Class) {
	if s.result != NoAnswer || s.released {
		return
	}
	result := NoAnswer
	switch c {
	case Applied:
		result = Applied
	case Failed:
		result = Failed
	case StoredError:
		if m.ErrorSettles {
			result = Failed
		}
	case Refused:
		if m.AnyRefusal || s.recordedSends() == 1 {
			result = Failed
		}
	}
	if result != NoAnswer {
		s.result, s.resultClass, s.resultFrom, s.resultAfter = result, c, i, s.recordedSends()
	}
}

// forget clears what can no longer matter, so that equal futures are one state:
// the time of a send that is gone, and answers that nobody will act on.
func (m machine) forget(s *state) {
	for i := range s.n {
		x := &s.sends[i]
		if x.phase == gone {
			x.at = 0
		}
		if x.epoch != s.epoch || !s.up || s.released || s.result != NoAnswer && !m.Contradict {
			x.answer = NoAnswer
		}
	}
	if s.released || s.result != NoAnswer {
		s.mark = 0
	}
}

func outcomeViolation(s *state) string {
	switch {
	case s.applied > 1:
		return VTwice
	case s.result == Applied && s.applied == 0, s.result == Failed && s.applied > 0:
		return VInvented
	case s.askedAgain && s.read != Applied && s.applied > 0:
		return VUnaware
	}
	return ""
}
