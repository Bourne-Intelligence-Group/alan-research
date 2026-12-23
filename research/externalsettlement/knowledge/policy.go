package knowledge

import "strings"

// first settles on the first item for which f has a conclusion. A later item
// never changes it.
func first(f func(before string, item byte) Conclusion) Policy {
	return func(view string) Conclusion {
		for i := range len(view) {
			if c := f(view[:i], view[i]); c != Open {
				return c
			}
		}
		return Open
	}
}

// Rule is the proposed settlement rule. It reads the class of the evidence and
// nothing else: not the clock, not the provider's kind.
//
//	executed            applied, whether the result can be used or not
//	key closed          not applied
//	declined for good   not applied
//	everything else     nothing
//
// It is sound only together with Send.
func Rule(view string) Conclusion {
	return first(func(_ string, item byte) Conclusion {
		switch item {
		case isDone, isDoneBad:
			return Applied
		case isClosed, isFailed:
			return NotApplied
		}
		return Open
	})(view)
}

// Send is the matching rule for sending the call again: never after a
// settlement, and only if the request arrives while the provider still holds
// what it recorded for the first one (Phase 5C, K4 and K7).
func Send(p Provider, a Assume) func(view string) bool {
	return func(view string) bool {
		if !p.Keys || Rule(view) != Open {
			return false
		}
		if p.Keep == 0 {
			return true
		}
		return a.Clock && a.Life > 0 && int8(strings.Count(view, string(tick)))+a.Life < p.Keep
	}
}

func on(item byte, c Conclusion) Policy {
	return first(func(_ string, i byte) Conclusion {
		if i == item {
			return c
		}
		return Open
	})
}

// Candidate is a policy that somebody could propose, with the class and the
// assumptions under which it looks reasonable.
type Candidate struct {
	Name   string
	Class  int // index into Classes
	Assume Assume
	Policy Policy
}

var timed = Assume{Life: 1, Clock: true}

func with(a Assume, f func(*Assume)) Assume { f(&a); return a }

// Candidates are the rejected policies. Each has a counterexample.
var Candidates = []Candidate{
	{"nothing found means that it did not happen", 2, Assume{}, on(absent, NotApplied)},
	{"nothing found twice means that it did not happen", 4, Assume{}, first(func(before string, i byte) Conclusion {
		if i == absent && strings.ContainsRune(before, absent) {
			return NotApplied
		}
		return Open
	})},
	{"nothing found after the lifetime, from a read that may lag", 2, timed, first(func(before string, i byte) Conclusion {
		if i == absent && strings.Count(before, string(tick)) > 1 {
			return NotApplied
		}
		return Open
	})},
	{"a tentative 'done' is final", 1, Assume{}, on(seemsDone, Applied)},
	{"a tentative 'declined' is final", 1, Assume{}, on(seemsNot, NotApplied)},
	{"'processing' means that it did not happen", 4, Assume{}, on(processing, NotApplied)},
	{"no receipt within the lifetime means that it did not happen", 3, timed, func(v string) Conclusion {
		if strings.Count(v, string(tick)) > 2 && evidence(v) == 0 {
			return NotApplied
		}
		return Open
	}},
	{"a refused resend means that it did not happen", 6, Assume{}, on(refused, NotApplied)},
	{"send again at any time", 7, timed, on(isFailed, NotApplied)},
	{"a person's 'it happened' is a fact", 8, Assume{}, on(saysDone, Applied)},
	{"a person's 'it did not' is a fact", 8, Assume{}, on(saysNot, NotApplied)},
	{"evidence need not name this call and its content", 3, Assume{Stray: true, Unbound: true}, on(isDone, Applied)},
	{"a key that holds other content was never used for this call", 4, with(Assume{}, func(a *Assume) { a.Reused = true }), on(mismatch, NotApplied)},
	{"a closed key stays closed when the provider is restored", 5, Assume{Restore: true}, on(isClosed, NotApplied)},
	{"one 'executed' is enough although one answer may be false", 5, Assume{Lies: 1}, on(isDone, Applied)},
}
