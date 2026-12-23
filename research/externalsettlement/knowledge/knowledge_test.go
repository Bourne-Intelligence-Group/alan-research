package knowledge

import (
	"slices"
	"strings"
	"testing"
)

const items = 3

func (r Reach) String() string {
	switch {
	case r.Later && r.WithoutResend:
		return "yes"
	case r.Later:
		return "resend"
	case r.AtOnce:
		return "resend in time"
	}
	return "no"
}

// The answer for each provider class: whether a call that really ended in this
// way can be settled with justification once faults have stopped.
func TestWhatEachClassCanSettle(t *testing.T) {
	truths := []string{"never sent", "lost on the way", "declined", "executed", "executed, unusable result"}
	want := map[string]string{
		"1 nothing / no time bound":                           "no, no, no, no, no",
		"1 nothing / known lifetime, true clock":              "no, no, no, no, no",
		"2 read, not final / no time bound":                   "no, no, no, no, no",
		"2 read, not final / known lifetime, true clock":      "yes, yes, no, no, no",
		"3 read, may lag / no time bound":                     "no, no, yes, yes, yes",
		"3 read, may lag / known lifetime, true clock":        "no, no, yes, yes, yes",
		"4 receipts / no time bound":                          "no, no, no, yes, yes",
		"4 receipts / known lifetime, true clock":             "no, no, no, yes, yes",
		"5 final no, by itself / no time bound":               "yes, yes, yes, yes, yes",
		"5 final no, by itself / known lifetime, true clock":  "yes, yes, yes, yes, yes",
		"6 fence on request / no time bound":                  "yes, yes, yes, yes, yes",
		"6 fence on request / known lifetime, true clock":     "yes, yes, yes, yes, yes",
		"7 keys kept for ever / no time bound":                "resend, resend, resend, resend, resend",
		"7 keys kept for ever / known lifetime, true clock":   "resend, resend, resend, resend, resend",
		"8 keys kept for a time / no time bound":              "no, no, no, no, no",
		"8 keys kept for a time / known lifetime, true clock": "resend in time, resend in time, resend in time, resend in time, resend in time",
		"9 people / no time bound":                            "no, no, no, no, no",
		"9 people / known lifetime, true clock":               "no, no, no, no, no",
	}
	for _, c := range Classes {
		for _, e := range Environments {
			s := Explore(c.P, e.A, items, Send(c.P, e.A))
			reach := s.Settleable(items)
			var got []string
			for _, truth := range truths {
				got = append(got, reach[truth].String())
			}
			name := c.Name + " / " + e.Name
			t.Logf("%-52s %6d nodes, %5d views | %s", name, len(s.Order), len(s.Facts), strings.Join(got, ", "))
			if strings.Join(got, ", ") != want[name] {
				t.Errorf("%s: want %s", name, want[name])
			}
		}
	}
}

// The rule never settles without justification. Views that justify a
// settlement and that it leaves open are of three kinds:
//
//	refused   every copy is known to have been refused
//	bound     a read that cannot lag, by a provider that forgets nothing,
//	          finds nothing after the lifetime
//	traceless the only copy is known to have arrived, and such a read then
//	          finds nothing; only if work can end without a record
func TestRuleIsSoundAndWhatItLeavesOut(t *testing.T) {
	kind := func(s *Space, v string) string {
		sends := 1 + strings.Count(v, "S")
		if strings.Count(v, "R") >= sends {
			return "refused"
		}
		i := strings.LastIndexByte(v, absent)
		if !s.P.Lookup || s.P.Lag || s.P.Keep > 0 || i < 0 {
			return ""
		}
		if s.A.Clock && strings.Count(v[:i], ".") > int(s.A.Life) {
			return "bound"
		}
		if s.P.Drops && sends == 1 && strings.ContainsAny(v[:i], "pqd") {
			return "traceless"
		}
		return ""
	}
	for _, drops := range []bool{false, true} {
		seen := map[string]int{}
		for _, c := range Classes {
			c.P.Drops = drops
			for _, e := range Environments {
				for _, n := range []int{2, 3, 4} {
					if n == 4 && e.A.Clock {
						continue // large
					}
					s := Explore(c.P, e.A, n, Send(c.P, e.A))
					if path := s.Unsound(Rule); path != nil {
						t.Errorf("%s, %s: %s", c.Name, e.Name, strings.Join(path, "; "))
					}
					for _, v := range s.Missed(Rule) {
						k := kind(s, v)
						if k == "" {
							t.Errorf("%s, %s, drops=%v: %q justifies %q and the rule leaves it open", c.Name, e.Name, drops, v, s.Facts[v].Justified())
						}
						seen[k]++
					}
				}
			}
		}
		t.Logf("work may end without a trace: %v; views left open: %v", drops, seen)
		if seen["refused"] == 0 || seen["bound"] == 0 || (seen["traceless"] > 0) != drops {
			t.Errorf("drops=%v: %v", drops, seen)
		}
	}
}

// The second kind needs a provider that forgets nothing. If records are kept
// for a time, or can be lost, "nothing found" after the bound is no proof.
func TestNothingFoundNeedsCompleteRecords(t *testing.T) {
	afterBound := first(func(before string, i byte) Conclusion {
		if i == absent && strings.Count(before, ".") > int(timed.Life) {
			return NotApplied
		}
		return Open
	})
	p := Provider{Lookup: true}
	if path := Explore(p, timed, items, nil).Unsound(afterBound); path != nil {
		t.Errorf("complete records: %v", path)
	}
	p.Keep = 2
	path := Explore(p, timed, items, nil).Unsound(afterBound)
	if path == nil || !strings.HasSuffix(path[len(path)-1], "it was executed") {
		t.Errorf("records kept for a time: %v", path)
	}
	t.Log(strings.Join(path, "; "))
	p.Keep = 0
	path = Explore(p, with(timed, func(a *Assume) { a.Restore = true }), items, nil).Unsound(afterBound)
	if path == nil {
		t.Error("restored provider: no counterexample")
	}
	t.Log(strings.Join(path, "; "))
}

// A closed key is evidence only if the provider still held every record of the
// key when it closed it. With keys kept for a time, the rule itself is unsound.
func TestFenceNeedsCompleteRecords(t *testing.T) {
	for _, p := range []Provider{{Fence: true}, {Lookup: true, Closes: true}} {
		if path := Explore(p, timed, items, nil).Unsound(Rule); path != nil {
			t.Errorf("complete records: %v", path)
		}
		p.Keep = 3
		path := Explore(p, timed, items, nil).Unsound(Rule)
		if path == nil || !strings.HasSuffix(path[len(path)-1], "it was executed") {
			t.Errorf("records kept for a time: %v", path)
		}
		t.Log(strings.Join(path, "; "))
	}
}

// Every rejected policy has a counterexample.
func TestRejectedPolicies(t *testing.T) {
	for _, c := range Candidates {
		s := Explore(Classes[c.Class].P, c.Assume, items, nil)
		path := s.Unsound(c.Policy)
		if path == nil {
			t.Errorf("%s: no counterexample in %d nodes", c.Name, len(s.Order))
			continue
		}
		t.Logf("%s | class %s | %s", c.Name, Classes[c.Class].Name, strings.Join(path, "; "))
	}
}

// What survives when one assumption fails: the least evidence that still
// justifies each conclusion, or "-".
func TestFailedAssumptions(t *testing.T) {
	assume := []struct {
		name string
		a    Assume
	}{
		{"none", Assume{}},
		{"restore", Assume{Restore: true}},
		{"one false answer", Assume{Lies: 1}},
		{"not bound", Assume{Stray: true, Unbound: true}},
	}
	want := map[string]string{
		"3 read, may lag / none":                   "a f",
		"3 read, may lag / restore":                "a f",
		"3 read, may lag / one false answer":       "aa ff",
		"3 read, may lag / not bound":              "- -",
		"4 receipts / none":                        "a -",
		"4 receipts / restore":                     "a -",
		"4 receipts / one false answer":            "aa -",
		"4 receipts / not bound":                   "- -",
		"5 final no, by itself / none":             "a c",
		"5 final no, by itself / restore":          "a f",
		"5 final no, by itself / one false answer": "aa cc",
		"5 final no, by itself / not bound":        "- -",
		"6 fence on request / none":                "a c",
		"6 fence on request / restore":             "a f",
		"6 fence on request / one false answer":    "aa cc",
		"6 fence on request / not bound":           "- -",
		"7 keys kept for ever / none":              "Sa Sf",
		"7 keys kept for ever / restore":           "Sa SRR",
		"7 keys kept for ever / one false answer":  "Saa SRR",
		"7 keys kept for ever / not bound":         "- SRR",
	}
	for _, c := range Classes[2:7] {
		for _, e := range assume {
			s := Explore(c.P, e.a, items, Send(c.P, e.a))
			least := map[Conclusion]string{Applied: "-", NotApplied: "-"}
			for v, f := range s.Facts {
				if j := f.Justified(); j != Open && (least[j] == "-" || len(v) < len(least[j]) || len(v) == len(least[j]) && v < least[j]) {
					least[j] = v
				}
			}
			name, got := c.Name+" / "+e.name, least[Applied]+" "+least[NotApplied]
			t.Logf("%-45s %s", name, got)
			if got != want[name] {
				t.Errorf("%s: got %q, want %q", name, got, want[name])
			}
		}
	}
}

// A person's statement settles only under the added assumption that it is true.
func TestPeople(t *testing.T) {
	p := Classes[8].P
	for v, f := range Explore(p, Assume{}, items, nil).Facts {
		if f.Justified() != Open {
			t.Errorf("%q justifies %q without trust in the person", v, f.Justified())
		}
	}
	s := Explore(p, Assume{Truthful: true}, items, nil)
	if s.Facts["Y"].Justified() != Applied || s.Facts["N"].Justified() != NotApplied {
		t.Error("a true statement settles nothing")
	}
}

// Knowledge only grows, as long as the assumptions hold and the store does not
// send again after it knows that the effect did not happen.
func TestKnowledgeIsMonotone(t *testing.T) {
	broken := false
	for _, c := range Classes {
		for _, e := range Environments {
			for _, send := range []func(string) bool{Send(c.P, e.A), nil} {
				s := Explore(c.P, e.A, items, send)
				for _, n := range s.Order {
					was := s.Facts[n.View]
					for _, st := range s.steps(n, items) {
						now := s.Facts[st.node(n).View]
						if was.Executed && !now.Executed || was.Never && !now.Never {
							if st.item != resent || send != nil {
								t.Fatalf("%s: %q then %c", c.Name, n.View, st.item)
							}
							broken = true
						}
					}
				}
			}
		}
	}
	if !broken {
		t.Error("sending again after a settlement never broke it")
	}
}

// Evidence that no trusted history explains shows that an assumption is false.
// Before that point the same views can look perfectly normal.
func TestContradictionRefutesAnAssumption(t *testing.T) {
	p := Classes[5].P
	trusted, real := Explore(p, Assume{}, items, nil), Explore(p, Assume{Lies: 1, Restore: true}, items, nil)
	if _, ok := trusted.Facts["ac"]; ok {
		t.Error("executed and then closed has a trusted history")
	}
	if _, ok := real.Facts["ac"]; !ok {
		t.Error("the contradiction is not reachable")
	}
	quiet := false
	for _, n := range real.Order {
		f, normal := trusted.Facts[n.View]
		if normal && f.Never && real.look.of(n.W).Max > 0 || normal && f.Executed && n.W.Exec == 0 {
			quiet = true
		}
	}
	if !quiet {
		t.Error("every failed assumption shows itself")
	}
}

// The window for resending, computed from the histories alone, is that of
// Phase 5C: now + lifetime < first send + retention.
func TestResendWindow(t *testing.T) {
	p := Classes[7].P
	for _, w := range []struct{ keep, life int8 }{{2, 1}, {3, 1}, {4, 1}, {4, 2}, {5, 2}} {
		p.Keep = w.keep
		s := Explore(p, Assume{Life: w.life, Clock: true}, 2, nil)
		for now := int8(0); now <= maxTicks; now++ {
			view := strings.Repeat(string(tick), int(now))
			if got, want := s.Facts[view].Resend, now+w.life < w.keep; got != want {
				t.Errorf("kept %d, lifetime %d, now %d: safe=%v, window says %v", w.keep, w.life, now, got, want)
			}
		}
	}
	if Explore(p, Assume{}, 2, nil).Facts[""].Resend {
		t.Error("a resend is safe although requests can be late without bound")
	}
	if s := Explore(Classes[0].P, Assume{}, 2, nil); s.Facts[""].Resend || s.Facts[""].Redo {
		t.Error("something is safe with a provider that offers nothing")
	}
}

// The notions differ: there are views in which one is known and the next is not.
func TestNotionsAreSeparate(t *testing.T) {
	s := Explore(Classes[1].P, Assume{}, items, nil)
	if f := s.Facts[""]; f.Left || f.NotLeft {
		t.Error("the record of a dispatch says whether the bytes left")
	}
	if f := s.Facts["p"]; !f.Left || f.Executed || f.Never {
		t.Error("'processing' shows transmission and nothing about execution")
	}
	if f := s.Facts["-"]; f.Left || f.NotLeft || f.Never {
		t.Error("'nothing found' shows something")
	}
	// Doing it again is safe exactly when "not applied" is justified.
	for _, c := range Classes {
		for v, f := range Explore(c.P, Assume{}, items, nil).Facts {
			if f.Redo != f.Never {
				t.Errorf("%s %q: %+v", c.Name, v, f)
			}
		}
	}
}

// The results do not depend on the number of pieces of evidence, at 2 and 4.
func TestOtherBounds(t *testing.T) {
	for _, c := range Classes {
		for _, e := range Environments {
			base := Explore(c.P, e.A, items, Send(c.P, e.A)).Settleable(items)
			for _, n := range []int{2, 4} {
				if n == 4 && e.A.Clock {
					continue // large; the untimed rows are enough for this check
				}
				s := Explore(c.P, e.A, n, Send(c.P, e.A))
				if path := s.Unsound(Rule); path != nil {
					t.Errorf("%s with %d items: %v", c.Name, n, path)
				}
				got := s.Settleable(n)
				for truth, r := range base {
					if got[truth] != r {
						t.Errorf("%s, %s, %d items, %s: %v, was %v", c.Name, e.Name, n, truth, got[truth], r)
					}
				}
			}
		}
	}
	if !slices.IsSortedFunc(Classes, func(a, b Class) int { return strings.Compare(a.Name, b.Name) }) {
		t.Error("the classes are out of order")
	}
}
