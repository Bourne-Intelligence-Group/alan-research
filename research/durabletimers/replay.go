package durabletimers

import "fmt"

// Entry is one retained log record. It holds only what a store would keep.
type Entry struct {
	Kind         string // create, open, step, fire, reply, dispatch, result
	Arg          uint8  // the wait, call or program counter it concerns
	Reading      int8   // the clock reading the commit used
	Deadline     int8   // create, step: the deadline armed by this commit, 0 for none
	Consumed     int8   // step: what the consumed observation is for, -1 for none
	ConsumedKind uint8
	Withdrawn    bool // fire: the call was withdrawn in the same commit
	Refused      bool // step: a retry was refused as a duplicate
}

// Replay checks a log against the full rule set, from the program and the log
// alone. It is written separately from the explorer and reads no clock: it
// compares retained readings with retained deadlines. What it cannot check is
// whether a reading was right.
func Replay(p Program, log []Entry) error {
	type pending struct {
		kind, arg uint8
	}
	var (
		pc       int
		deadline int8
		fired    bool
		queue    []pending
		asked    = map[uint8]bool{}
		calls    []string
		timedOut = map[int]bool{} // calls a wait timed out on
		lastTO   bool
	)
	wants := func(o pending) bool {
		if pc >= len(p) {
			return false
		}
		switch p[pc].Op {
		case Recv:
			return o.kind != obsResult && int(o.arg) == pc
		case Sleep:
			return o.kind == obsFiring && int(o.arg) == pc
		case Await:
			return o.kind == obsFiring && int(o.arg) == pc || o.kind == obsResult && int(o.arg) == len(calls)-1
		}
		return false
	}
	first := func() int {
		for i, o := range queue {
			if wants(o) {
				return i
			}
		}
		return -1
	}
	arrive := func(e Entry) error {
		fired = false
		deadline = 0
		want := int8(0)
		if pc < len(p) && p[pc].Timed {
			want = e.Reading + Duration
		}
		if e.Deadline != want {
			return fmt.Errorf("armed deadline %d, want %d", e.Deadline, want)
		}
		deadline = want
		if pc < len(p) && p[pc].Op == Recv {
			asked[uint8(pc)] = true
		}
		return nil
	}
	timed := func() bool { return pc < len(p) && p[pc].Timed }
	for n, e := range log {
		fail := func(format string, a ...any) error {
			return fmt.Errorf("entry %d (%s): %s", n, e.Kind, fmt.Sprintf(format, a...))
		}
		if (n == 0) != (e.Kind == "create") {
			return fail("misplaced")
		}
		switch e.Kind {
		case "reply", "dispatch", "result", "step":
			if timed() && !fired && first() < 0 && e.Reading >= deadline {
				return fail("reading %d is at or past the deadline %d of wait %d, which has not fired", e.Reading, deadline, pc)
			}
		}
		switch e.Kind {
		case "create":
			if err := arrive(e); err != nil {
				return fail("%v", err)
			}
		case "open":
			for i := range calls {
				if calls[i] == "inflight" {
					calls[i] = "unknown"
				}
			}
		case "fire":
			if !timed() || int(e.Arg) != pc || fired {
				return fail("no such timer is armed")
			}
			if first() >= 0 {
				return fail("the wait was already decided")
			}
			if e.Reading < deadline {
				return fail("reading %d is before the deadline %d", e.Reading, deadline)
			}
			fired = true
			queue = append(queue, pending{obsFiring, e.Arg})
			withdrawn := false
			if p[pc].Op == Await {
				i := len(calls) - 1
				timedOut[i] = true
				if calls[i] == "requested" {
					withdrawn = true
					calls[i] = "withdrawn"
					queue = append(queue, pending{obsResult, uint8(i)})
				}
			}
			if withdrawn != e.Withdrawn {
				return fail("withdrawn is %v, want %v", e.Withdrawn, withdrawn)
			}
		case "reply":
			if !asked[e.Arg] {
				return fail("unasked or repeated")
			}
			delete(asked, e.Arg)
			queue = append(queue, pending{obsReply, e.Arg})
		case "dispatch":
			if int(e.Arg) >= len(calls) || calls[e.Arg] != "requested" {
				return fail("the call is not waiting for dispatch")
			}
			calls[e.Arg] = "inflight"
		case "result":
			if int(e.Arg) >= len(calls) || calls[e.Arg] != "inflight" {
				return fail("the call is not in flight")
			}
			calls[e.Arg] = "known"
			queue = append(queue, pending{obsResult, e.Arg})
		case "step":
			if int(e.Arg) != pc || pc >= len(p) {
				return fail("at %d, want %d", e.Arg, pc)
			}
			refused, got := false, pending{}
			has := false
			switch op := p[pc].Op; {
			case op == Req, op == Retry && lastTO:
				if op == Retry {
					i := len(calls) - 1
					refused = timedOut[i] && calls[i] != "withdrawn"
				}
				if refused {
					calls = append(calls, "refused")
					queue = append(queue, pending{obsResult, uint8(len(calls) - 1)})
				} else {
					calls = append(calls, "requested")
				}
			case op == Retry:
			default:
				i := first()
				if i < 0 {
					return fail("nothing to consume")
				}
				got, has = queue[i], true
				queue = append(queue[:i:i], queue[i+1:]...)
				lastTO = got.kind == obsFiring
			}
			if refused != e.Refused {
				return fail("refused is %v, want %v", e.Refused, refused)
			}
			if has != (e.Consumed >= 0) || has && (uint8(e.Consumed) != got.arg || e.ConsumedKind != got.kind) {
				return fail("consumed (%d,%d), want (%d,%d)", e.ConsumedKind, e.Consumed, got.kind, got.arg)
			}
			pc++
			if err := arrive(e); err != nil {
				return fail("%v", err)
			}
		default:
			return fail("unknown kind")
		}
	}
	return nil
}

// Forgery is one edit of a valid log that Replay must reject.
type Forgery struct {
	Name string
	Log  []Entry
}

// Forgeries returns every single edit of the listed kinds that changes what
// log says about time or order.
func Forgeries(log []Entry) []Forgery {
	edit := func(name string, f func([]Entry) []Entry) Forgery {
		return Forgery{name, f(append([]Entry(nil), log...))}
	}
	var out []Forgery
	for i, e := range log {
		if e.Deadline != 0 {
			for _, d := range []int8{-1, 1} {
				out = append(out, edit("deadline moved", func(l []Entry) []Entry { l[i].Deadline += d; return l }))
			}
		}
		if e.Kind == "fire" {
			armed := int8(0)
			for j := i - 1; j >= 0; j-- {
				if log[j].Deadline != 0 {
					armed = log[j].Deadline
					break
				}
			}
			out = append(out,
				edit("fired early", func(l []Entry) []Entry { l[i].Reading = armed - 1; return l }),
				edit("withdrawal flipped", func(l []Entry) []Entry { l[i].Withdrawn = !l[i].Withdrawn; return l }))
			for j := i + 1; j < len(log); j++ {
				if log[j].Kind == "step" {
					out = append(out, edit("firing deleted", func(l []Entry) []Entry { return append(l[:i:i], l[i+1:]...) }))
					break
				}
			}
		}
	}
	return out
}
