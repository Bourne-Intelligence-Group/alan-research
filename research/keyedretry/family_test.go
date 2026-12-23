package keyedretry

import (
	"encoding/json"
	"maps"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
)

// grid is the smoke grid, or the one the report cites if KEYEDRETRY_FULL is set.
func grid() []Bounds { return Grid(os.Getenv("KEYEDRETRY_FULL") == "") }

func sum(row Row, f func(Report) int) (n int) {
	for _, r := range row.Runs {
		n += f(r)
	}
	return n
}

func kinds(row Row) map[string][2]int {
	out := map[string][2]int{}
	for _, r := range row.Runs {
		for k, n := range r.Kinds {
			c := out[k]
			out[k] = [2]int{c[0] + n, c[1] + r.LogAccepted[k]}
		}
	}
	return out
}

func show(t *testing.T, row Row) {
	t.Helper()
	t.Logf("%-34s %-32s states %8d failing %d/%d", row.Policy, row.World, sum(row, func(r Report) int { return r.States }), row.Failing, len(row.Runs))
	for _, k := range slices.Sorted(maps.Keys(row.Shortest)) {
		c := kinds(row)[k]
		t.Logf("    %s: %d transitions, log accepted for %d; shortest: %s", k, c[0], c[1], row.Shortest[k])
	}
}

// TestFamily explores every row of the report. KEYEDRETRY_OUT writes it as JSON.
func TestFamily(t *testing.T) {
	var all []Row
	// want names the violation each dropped rule or assumption must reach.
	// A name that is missing here is reported as not shown to be needed.
	want := map[string]string{
		"K1 unrecorded resend":             VUnrecorded,
		"K2 fresh key":                     VTwice,
		"K3 changed bytes":                 VBytes,
		"K4 no window (H0a)":               VTwice,
		"K4 window from latest send (H0b)": VTwice,
		"K4 lifetime ignored":              VTwice,
		"K4 one tick late":                 VTwice,
		"K5 any refusal settles":           VInvented,
		"K6 stored error settles":          VInvented,
		"K5+K6 (H0c)":                      VInvented,
		"K7 resend after release":          VAfter,
		"K7 resend after settlement":       VInvented,
		"K8 release by first send":         VAfter,
		"K9 other scope":                   VTwice,
		"A1 key and effect not atomic":     VTwice,
		"A2 key forgotten early":           VTwice,
		"A3 no bound on lateness":          VTwice,
		"A4 clock steps":                   VTwice,
		"A5 stored answer untrue":          VInvented,
		"A6 concurrent request executes":   VTwice,
		"A7 a send arrives twice":          VInvented,
	}
	check := func(name string, row Row) {
		show(t, row)
		all = append(all, row)
		if kind, ok := want[name]; ok {
			if row.Shortest[kind] == "" {
				t.Errorf("%s: no %s", name, kind)
			}
		} else if row.Failing != 0 {
			t.Errorf("%s: %v", name, row.Shortest)
		}
	}
	type job struct {
		name string
		p    Policy
		w    World
	}
	var jobs []job
	for _, p := range Policies() {
		jobs = append(jobs, job{p.Name, p, World{}})
	}
	for _, w := range Worlds() {
		jobs = append(jobs, job{w.Name, Policy{Name: "full"}, w})
	}
	rows := make([]Row, len(jobs))
	var wait sync.WaitGroup
	slots := make(chan struct{}, runtime.NumCPU())
	for i, j := range jobs {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			rows[i] = Rows(j.p, j.w, grid())
		})
	}
	wait.Wait()
	for i, j := range jobs {
		check(j.name, rows[i])
	}
	full, today := all[0], all[1]
	for name, f := range map[string]func(Report) int{
		"resent":             func(r Report) int { return r.Resent },
		"applied by resend":  func(r Report) int { return r.AppliedByResend },
		"failed by resend":   func(r Report) int { return r.FailedByResend },
		"failed by refusal":  func(r Report) int { return r.FailedByRefusal },
		"released":           func(r Report) int { return r.ReleasedResent },
		"lost, then settles": func(r Report) int { return r.LostButSettles },
	} {
		t.Logf("full: %s %d", name, sum(full, f))
		if sum(full, f) == 0 {
			t.Errorf("the full rule set is vacuous: %s", name)
		}
	}
	lost := func(r Report) int { return r.LostCannotSettle }
	if sum(today, func(r Report) int { return r.LostButSettles }) != 0 || sum(today, lost) == 0 {
		t.Error("without a resend, an answer lost in a crash should never settle")
	}
	t.Logf("applied, answer lost: today %d never settle; full %d settle, %d do not", sum(today, lost), sum(full, func(r Report) int { return r.LostButSettles }), sum(full, lost))
	if out := os.Getenv("KEYEDRETRY_OUT"); out != "" {
		b, err := json.MarshalIndent(all, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDeadlineInTheRequest is the alternative design. It needs neither a bound
// on lateness nor a correct host clock: with both assumptions dropped, which
// allows every schedule that either allows, there is no violation. A send's
// lifetime plays no part, so the bounds differ only in the window.
func TestDeadlineInTheRequest(t *testing.T) {
	bounds := []Bounds{{W: 1, L: 0, Max: 3, Jump: 2}} // a smoke run
	if os.Getenv("KEYEDRETRY_FULL") != "" {
		bounds = Grid(false)[:2]
	}
	p := Policy{Name: "deadline in the request", Deadline: true}
	row := Rows(p, World{Name: "A3 and A4 dropped", Unbounded: true, BadClock: true}, bounds)
	show(t, row)
	if row.Failing != 0 {
		t.Errorf("%v", row.Shortest)
	}
	if sum(row, func(r Report) int { return r.AppliedByResend }) == 0 {
		t.Error("vacuous")
	}
	for _, log := range Logs(p, bounds[0]) {
		if err := Check(log); err != nil {
			t.Fatalf("%v rejected: %v", log, err)
		}
	}
}

// TestRepeatedDeliveryWithoutAResend: the store never sends twice, but
// something below it does, and the answer to the repeat is taken for the
// answer to the only send. This hazard does not need Phase 5C.
func TestRepeatedDeliveryWithoutAResend(t *testing.T) {
	row := Rows(Policy{Name: "never resend (today)", NoResend: true}, World{Name: "A7", Repeats: true}, grid())
	show(t, row)
	if row.Shortest[VInvented] == "" {
		t.Error("expected a counterexample")
	}
}

// TestBackwardCheckIsNotEnough: refusing to resend at a reading below an
// earlier one catches some clock steps, not all.
func TestBackwardCheckIsNotEnough(t *testing.T) {
	row := Rows(Policy{Name: "refuse backward readings", RefuseBackward: true}, World{Name: "A4", BadClock: true}, grid())
	show(t, row)
	if row.Shortest[VTwice] == "" {
		t.Error("expected a counterexample")
	}
}

// TestCheck runs the log check over every log of the full rule set and over
// forgeries of them.
func TestCheck(t *testing.T) {
	valid, forged := 0, map[string]int{}
	forge := func(name string, log []Entry, at int, change func(*Entry)) {
		f := slices.Clone(log)
		change(&f[at])
		forged[name]++
		if Check(f) == nil {
			t.Errorf("%s accepted: %v from %v", name, f, log)
		}
	}
	for _, b := range grid() {
		for _, log := range Logs(Policy{}, b) {
			valid++
			if err := Check(log); err != nil {
				t.Fatalf("%v rejected: %v", log, err)
			}
			sends := 0
			for at, e := range log {
				switch e.Kind {
				case "send":
					sends++
					if e.N > 0 {
						forge("key", log, at, func(e *Entry) { e.Key++ })
						forge("bytes", log, at, func(e *Entry) { e.Bytes++ })
						forge("scope", log, at, func(e *Entry) { e.Scope++ })
						forge("late reading", log, at, func(e *Entry) { e.Reading = log[1].Reading + b.W - b.L })
					}
					if at < len(log)-1 && log[at+1].Kind == "send" {
						f := slices.Delete(slices.Clone(log), at, at+1)
						forged["send removed"]++
						if Check(f) == nil {
							t.Errorf("send removed: accepted %v", f)
						}
					}
				case "settle":
					forge("flipped result", log, at, func(e *Entry) { e.Result = Applied + Failed - e.Result })
					forge("stored error settles", log, at, func(e *Entry) { e.Class = StoredError })
					if sends > 1 {
						forge("refusal settles", log, at, func(e *Entry) { e.Class, e.Result = Refused, Failed })
					}
				case "release":
					forge("released by the sender", log, at, func(e *Entry) { e.OwnerEpoch = log[at-1].OwnerEpoch })
				}
			}
		}
	}
	t.Logf("%d valid logs accepted, forgeries rejected: %v", valid, forged)
	if valid == 0 || len(forged) != 9 {
		t.Errorf("vacuous: %d logs, %v", valid, forged)
	}
}
