package durabletimers

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// TestFamily runs the enumerated family. The default bound (length 3) is a
// smoke run. DURTIMER_MAXLEN=4 is the bound the report cites, and DURTIMER_OUT
// writes the report as JSON.
func TestFamily(t *testing.T) {
	n := 3
	if v := os.Getenv("DURTIMER_MAXLEN"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	rep := RunFamily(n, Policies())
	t.Log("\n" + rep.Text())
	if out := os.Getenv("DURTIMER_OUT"); out != "" {
		b, err := json.MarshalIndent(rep, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	full := rep.Policies[0]
	if full.Violating != 0 {
		t.Errorf("full rule set: %d violating scenarios: %v", full.Violating, full.Examples)
	}
	if full.Timeouts == 0 || full.Consumed == 0 || full.Withdrew == 0 || full.Refused == 0 {
		t.Errorf("full rule set is vacuous: %+v", full)
	}
	if len(full.ReplayErrors) != 0 || len(full.ForgedAccepted) != 0 || full.Replayed == 0 {
		t.Errorf("replay: %d logs, errors %v, forgeries accepted %v", full.Replayed, full.ReplayErrors, full.ForgedAccepted)
	}
	// Every rule that the report calls needed must have a counterexample.
	want := map[string]string{
		"H0a timer-as-effect":  VNever,
		"H0b clock-at-step":    VNoEvidence,
		"R1 armed-later":       VMoved,
		"R1 armed-per-open":    VMoved,
		"R5 no-due-first":      VLateWins,
		"R6 any-reply":         VWrongReply,
		"R7 timeout-settles":   VInvented,
		"R8 no-withdraw":       VSentAfter,
		"R9 no-fence":          VDuplicate,
		"R10 high-water clock": VLate,
		"R3+R11":               VStaleFiring,
		"R4+R11":               VOrder,
	}
	for _, p := range rep.Policies[1:] {
		if kind, ok := want[p.Policy]; ok && p.Kinds[kind] == 0 {
			t.Errorf("%s: no %s", p.Policy, kind)
		} else if !ok && p.Violating != 0 {
			t.Errorf("%s: reported as not shown to be needed, but has violations %v", p.Policy, p.Kinds)
		}
	}
}
