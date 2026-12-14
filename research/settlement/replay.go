package settlement

import "fmt"

// Replay of a sender's adoption log (Phase 4J, question 4). The log is what A
// committed: gates, received evidence and adoptions. CheckLog re-derives every
// decision from the evidence records and reports the first entry that the
// records do not justify. It checks internal consistency only: it cannot tell
// a true evidence record from a forged one (see TestReplayCannotCheckTruth).

// Entry kinds.
const (
	LGate     = "gate"     // A gates attempt Key of M
	LEvidence = "evidence" // A recorded B's answer for Key: "applied" or "not-applied"
	LAdopt    = "adopt"    // A adopted Outcome for Key
	LRelease  = "release"  // an operator released Key (unknown stays unknown)
)

type Entry struct {
	Kind    string
	Key     int
	Outcome string // evidence and adopt: "applied" or "not-applied"
}

// CheckLog returns "" for a consistent log, or the index and reason of the
// first unjustified entry.
func CheckLog(log []Entry) string {
	gated := map[int]bool{}
	evidence := map[int]string{}
	adopted := map[int]string{}
	next := 0
	for i, e := range log {
		bad := func(why string) string { return fmt.Sprintf("entry %d (%s k%d): %s", i, e.Kind, e.Key, why) }
		switch e.Kind {
		case LGate:
			if e.Key != next {
				return bad("keys must be gated in order")
			}
			for k := 0; k < next; k++ {
				if adopted[k] != "not-applied" {
					return bad(fmt.Sprintf("retry without a not-applied adoption of k%d", k))
				}
			}
			gated[e.Key] = true
			next++
		case LEvidence:
			if !gated[e.Key] {
				return bad("evidence for a key never gated")
			}
			if prev, ok := evidence[e.Key]; ok && prev != e.Outcome {
				return bad("contradictory evidence")
			}
			evidence[e.Key] = e.Outcome
		case LAdopt:
			if evidence[e.Key] != e.Outcome {
				return bad("adoption not backed by evidence")
			}
			if _, ok := adopted[e.Key]; ok {
				return bad("adopted twice")
			}
			adopted[e.Key] = e.Outcome
		case LRelease:
			if !gated[e.Key] || adopted[e.Key] != "" {
				return bad("release of a key that is not unknown")
			}
			adopted[e.Key] = "released"
		default:
			return bad("unknown entry")
		}
	}
	return ""
}
