package programevolution

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

func familyLen(t *testing.T) int {
	n := 3
	if v := os.Getenv("PROGEVO_MAXLEN"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	return n
}

// TestFamily runs the enumerated family. The default bound (length 3) keeps
// the smoke run short; PROGEVO_MAXLEN=5 is the bound the report cites, and
// PROGEVO_OUT writes the report as JSON.
func TestFamily(t *testing.T) {
	rep := RunFamily(familyLen(t))
	t.Log("\n" + rep.Text())
	if out := os.Getenv("PROGEVO_OUT"); out != "" {
		b, err := json.MarshalIndent(rep, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rep.Truncated != 0 {
		t.Fatalf("%d scenarios hit the state limit", rep.Truncated)
	}
	byName := map[string]GuardSummary{}
	for _, g := range rep.Guards {
		byName[g.Guard] = g
	}
	for _, name := range []string{"naive", "hypothesis"} {
		if byName[name].Violating == 0 {
			t.Errorf("%s: expected counterexamples, found none", name)
		}
	}
	for _, name := range []string{"sufficient", "minimal"} {
		g := byName[name]
		if g.Scenarios == 0 {
			t.Errorf("%s admits no upgrade: vacuous", name)
		}
		if g.Violating != 0 {
			t.Errorf("%s: %d violating scenarios: %v %v", name, g.Violating, g.Kinds, g.Examples)
		}
	}
}

// TestDerivedFamily is bounded check 1 of the production design (§12): the
// derived guard must admit upgrades, violate nothing, and never fail the two
// claims it rests on (derive_not_aligned, derive_obligation_mismatch).
// PROGEVO_MAXLEN and PROGEVO_DERIVED_OUT work as for TestFamily.
func TestDerivedFamily(t *testing.T) {
	rep := RunDerivedFamily(familyLen(t))
	t.Log("\n" + rep.Text())
	if out := os.Getenv("PROGEVO_DERIVED_OUT"); out != "" {
		b, err := json.MarshalIndent(rep, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rep.Truncated != 0 {
		t.Fatalf("%d scenarios hit the state limit", rep.Truncated)
	}
	byName := map[string]GuardSummary{}
	for _, g := range rep.Guards {
		byName[g.Guard] = g
	}
	d := byName["derived"]
	if d.Scenarios == 0 {
		t.Fatal("derived admits no upgrade: vacuous")
	}
	if d.Violating != 0 {
		t.Errorf("derived: %d violating scenarios: %v %v", d.Violating, d.Kinds, d.Examples)
	}
	if rep.Both != rep.DerivedPoints {
		t.Errorf("derived admits at %d points where minimal does not", rep.DerivedPoints-rep.Both)
	}
}
