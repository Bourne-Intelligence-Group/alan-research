package settlement

import (
	"strings"
	"testing"
)

var honestLog = []Entry{
	{LGate, 0, ""},
	{LEvidence, 0, "not-applied"},
	{LAdopt, 0, "not-applied"},
	{LGate, 1, ""},
	{LEvidence, 1, "applied"},
	{LAdopt, 1, "applied"},
}

func TestReplayAcceptsHonestLog(t *testing.T) {
	if v := CheckLog(honestLog); v != "" {
		t.Fatal(v)
	}
}

// Mutation checks: each tamper of the honest log must be caught.
func TestReplayCatchesTamper(t *testing.T) {
	cases := []struct {
		name string
		edit func([]Entry) []Entry
		want string
	}{
		{"retry before adoption", func(l []Entry) []Entry { return append([]Entry{l[0], l[3]}, l[4:]...) }, "retry without"},
		{"adoption without evidence", func(l []Entry) []Entry { return append(l[:1:1], l[2:]...) }, "not backed"},
		{"adoption flipped", func(l []Entry) []Entry { l[2].Outcome = "applied"; return l }, "not backed"},
		{"contradictory evidence appended", func(l []Entry) []Entry { return append(l, Entry{LEvidence, 1, "not-applied"}) }, "contradictory"},
		{"second adoption", func(l []Entry) []Entry { return append(l, Entry{LAdopt, 1, "applied"}) }, "adopted twice"},
		{"release authorizes a retry", func(l []Entry) []Entry { return []Entry{l[0], {LRelease, 0, ""}, l[3]} }, "retry without"},
		{"evidence for an ungated key", func(l []Entry) []Entry { return append([]Entry{{LEvidence, 2, "applied"}}, l...) }, "never gated"},
	}
	for _, c := range cases {
		l := c.edit(append([]Entry(nil), honestLog...))
		v := CheckLog(l)
		if !strings.Contains(v, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, v, c.want)
		}
	}
}

// TestReplayCannotCheckTruth: a log whose evidence record says not-applied for
// a key B actually admitted (the W5 liar, or a forged record) replays clean.
// Replay validates A's decisions against A's records; whether a record is true
// is a property of B's store, which replay of A never reads.
func TestReplayCannotCheckTruth(t *testing.T) {
	forged := append([]Entry(nil), honestLog...) // B admitted k0; the record says otherwise
	if v := CheckLog(forged); v != "" {
		t.Fatalf("forged log rejected (%s): the checker would need B's store", v)
	}
	// The same log against the model: W5's counterexample commits exactly this
	// sequence for k0 and reaches S2.
	r := run(Design{ID: "W5", Liar: true})
	if !strings.HasPrefix(r.Violation, "S2") {
		t.Fatalf("W5 no longer reaches S2: %q", r.Violation)
	}
}
