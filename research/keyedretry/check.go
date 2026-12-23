package keyedretry

import "fmt"

// Entry is one line of the retained log. The check sees nothing else.
type Entry struct {
	Kind string // contract, send, settle, release, timeout or wait

	W, L     int8 // contract
	Deadline bool // contract: the provider enforces the window

	N                   uint8 // send: its number; settle: the send that was answered
	Key, Bytes, Scope   uint8 // send
	Reading, OwnerEpoch int8  // send and release

	Class, Result Class // settle
}

// log projects the state to what the store retains.
func (m machine) log(s *state) []Entry {
	out := []Entry{{Kind: "contract", W: m.W, L: m.L, Deadline: m.Deadline}}
	settle := Entry{Kind: "settle", N: s.resultFrom, Class: s.resultClass, Result: s.result}
	release := Entry{Kind: "release", OwnerEpoch: s.releaseEpoch}
	var n uint8
	for i := range s.n {
		x := s.sends[i]
		if !x.recorded {
			continue
		}
		out = append(out, Entry{Kind: "send", N: i, Key: x.key, Bytes: x.bytes, Scope: x.scope, Reading: x.reading, OwnerEpoch: x.epoch})
		n++
		if s.wait != waiting && s.timeoutAfter == n {
			out = append(out, Entry{Kind: "timeout"})
		}
		if s.wait == waitingAgain && s.waitAfter == n {
			out = append(out, Entry{Kind: "wait"})
		}
		if s.result != NoAnswer && s.resultAfter == n {
			out = append(out, settle)
		}
		if s.released && s.releaseAfter == n {
			out = append(out, release)
		}
	}
	return out
}

// Check replays a log. It is written from the rules and shares no code with
// the explorer. It reads no clock and sends nothing.
func Check(log []Entry) error {
	if len(log) == 0 || log[0].Kind != "contract" {
		return fmt.Errorf("no contract")
	}
	w, l := int(log[0].W), int(log[0].L)
	var sends []Entry
	ended, waits := "", true
	for at, e := range log[1:] {
		if ended != "" && !(ended == "settlement" && e.Kind == "wait") {
			return fmt.Errorf("entry %d follows a %s", at+1, ended)
		}
		switch e.Kind {
		case "send":
			if !waits {
				return fmt.Errorf("send %d after the wait timed out", e.N)
			}
			if int(e.N) != len(sends) {
				return fmt.Errorf("send %d is numbered %d", len(sends), e.N)
			}
			if len(sends) > 0 {
				first, previous := sends[0], sends[len(sends)-1]
				switch {
				case e.Key != first.Key:
					return fmt.Errorf("send %d has another key", e.N)
				case e.Bytes != first.Bytes:
					return fmt.Errorf("send %d has other bytes", e.N)
				case e.Scope != first.Scope:
					return fmt.Errorf("send %d goes elsewhere", e.N)
				case !log[0].Deadline && int(e.Reading)+l >= int(first.Reading)+w:
					return fmt.Errorf("send %d is outside the window", e.N)
				case e.OwnerEpoch < previous.OwnerEpoch:
					return fmt.Errorf("send %d has an earlier owner", e.N)
				}
			}
			sends = append(sends, e)
		case "settle":
			if int(e.N) >= len(sends) {
				return fmt.Errorf("an answer to send %d, which was not made", e.N)
			}
			switch {
			case e.Class == Applied && e.Result == Applied:
			case e.Class == Failed && e.Result == Failed:
			case e.Class == Refused && e.Result == Failed && len(sends) == 1:
			default:
				return fmt.Errorf("%s does not support %s after %d sends", e.Class, e.Result, len(sends))
			}
			ended = "settlement"
		case "release":
			if !waits {
				return fmt.Errorf("released while nothing waits")
			}
			if len(sends) == 0 || e.OwnerEpoch <= sends[len(sends)-1].OwnerEpoch {
				return fmt.Errorf("released by the owner of the latest send")
			}
			ended = "release"
		case "timeout", "wait":
			if waits == (e.Kind == "wait") {
				return fmt.Errorf("misplaced %s", e.Kind)
			}
			waits = !waits
		default:
			return fmt.Errorf("unknown entry %q", e.Kind)
		}
	}
	return nil
}
