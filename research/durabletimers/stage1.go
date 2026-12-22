package durabletimers

import (
	"errors"
	"fmt"
)

// This file checks what the stage 1 production design
// (docs/foundational/phase5b/02-production-design.md, §10) changes in the
// rules as first modeled: a due firing and the late reply that finds it share
// one commit, and a reading is retained only where stage 1 needs one.
//
// An instruction is one commit, so an instruction's index in a straight-line
// program is its history position. An unrolled loop is therefore an ordinary
// member of the family, and a wait is identified by its position in it.

// noReading marks an entry whose commit retained no clock reading.
const noReading int8 = -128

// Stage1Programs enumerates every program of one to n messages and sleeps with
// at least one deadline. It contains every loop over such a body whose
// unrolled length is at most n.
func Stage1Programs(n int) []Program {
	var out []Program
	var grow func(p Program, timed bool)
	grow = func(p Program, timed bool) {
		if timed {
			out = append(out, append(Program(nil), p...))
		}
		if len(p) == n {
			return
		}
		for _, in := range []Instr{{Op: Recv}, {Op: Recv, Timed: true}, {Op: Sleep, Timed: true}} {
			grow(append(p[:len(p):len(p)], in), timed || in.Timed)
		}
	}
	grow(nil, false)
	return out
}

// ReplayStage1 checks a log from the program and the readings that the stage 1
// design retains. It shares no code with the explorer or with Replay.
func ReplayStage1(p Program, log []Entry) error {
	type arrival struct {
		firing  bool
		wait    int
		reading int8
	}
	pc, deadline, armedAt, firedHere := 0, int8(0), -1, false
	var pending []arrival
	questions := map[int]bool{}
	ends := func(a arrival) bool {
		return pc < len(p) && a.wait == pc && (a.firing || p[pc].Op == Recv)
	}
	decided := func() int {
		for i, a := range pending {
			if ends(a) {
				return i
			}
		}
		return -1
	}
	reach := func(n int, e Entry) error {
		armedAt, deadline, firedHere = -1, 0, false
		if pc < len(p) && p[pc].Op == Recv {
			questions[pc] = true
		}
		if pc >= len(p) || !p[pc].Timed {
			if e.Reading != noReading || e.Deadline != 0 {
				return errors.New("a commit that reaches no deadline retains a reading or a deadline")
			}
			return nil
		}
		if e.Reading == noReading || e.Deadline != e.Reading+Duration {
			return errors.New("the deadline is not the reading plus the duration")
		}
		armedAt, deadline = n, e.Deadline
		return nil
	}
	one := func(n int, e Entry) error {
		if e.Withdrawn || e.Refused || (n == 0) != (e.Kind == "create") {
			return errors.New("misplaced entry or an effect in a stage 1 log")
		}
		switch e.Kind {
		case "create":
			return reach(n, e)
		case "open":
			if e.Reading != noReading {
				return errors.New("an open retains a reading")
			}
		case "fire":
			switch {
			case armedAt < 0 || firedHere || int(e.Arg) != pc:
				return errors.New("a firing without its wait")
			case decided() >= 0:
				return errors.New("a firing for a decided wait")
			case e.Reading == noReading || e.Reading < deadline:
				return errors.New("a firing before its deadline")
			}
			firedHere = true
			pending = append(pending, arrival{true, pc, e.Reading})
		case "reply":
			if !questions[int(e.Arg)] {
				return errors.New("a reply to nothing")
			}
			delete(questions, int(e.Arg))
			if waiting := armedAt >= 0 && !firedHere; waiting != (e.Reading != noReading) {
				return errors.New("a reading is missing or misplaced")
			}
			a := arrival{false, int(e.Arg), e.Reading}
			if armedAt >= 0 && !firedHere && decided() < 0 && ends(a) && e.Reading >= deadline {
				return errors.New("a late reply decided the wait")
			}
			pending = append(pending, a)
		case "step":
			at := decided()
			if int(e.Arg) != pc || at < 0 {
				return errors.New("a step that cannot be taken")
			}
			a := pending[at]
			kind := obsReply
			if a.firing {
				kind = obsFiring
			}
			if int(e.Consumed) != a.wait || e.ConsumedKind != kind {
				return errors.New("a wait that did not consume what decided it")
			}
			pending = append(pending[:at:at], pending[at+1:]...)
			pc++
			return reach(n, e)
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

// stage1Forgeries adds edits of what stage 1 retains to the general ones.
func stage1Forgeries(log []Entry) []Forgery {
	out := Forgeries(log)
	for i, e := range log {
		edit := func(name string, f func([]Entry)) {
			l := append([]Entry(nil), log...)
			f(l)
			out = append(out, Forgery{name, l})
		}
		if e.Kind != "reply" {
			continue
		}
		if e.Reading == noReading {
			edit("reading added", func(l []Entry) { l[i].Reading = epoch })
		} else {
			edit("reading dropped", func(l []Entry) { l[i].Reading = noReading })
		}
		if i > 0 && log[i-1].Kind == "fire" {
			edit("late reply moved ahead", func(l []Entry) { l[i-1], l[i] = l[i], l[i-1] })
			// The design rejects this only for a reply that answers the wait
			// (§6). Any other reply cannot decide it, so its place relative to
			// the firing changes nothing, and Replay accepts it.
			if e.Arg == log[i-1].Arg {
				edit("late reply moved ahead with the firing's reading", func(l []Entry) {
					l[i-1], l[i] = l[i], l[i-1]
					l[i-1].Reading = l[i].Reading
				})
			}
		}
	}
	return out
}
