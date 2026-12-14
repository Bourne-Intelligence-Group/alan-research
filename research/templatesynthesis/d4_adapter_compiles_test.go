package templatesynthesis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/JakeFAU/alan-research/internal/boundary"
	"github.com/JakeFAU/alan-research/runtime"
)

// D4: the model proposes a typed spec, and the adapter for the model
// capability compiles it with the operator's instantiator (specialist) before
// the observation is recorded. The observation carries the compiled bundle;
// the planner admits it unchanged. Nothing in the runtime is new: the
// compile step is host code in the same position as the provider adapter,
// and Phase 4F's F3/F4 bound whatever it produces.

var familyTools = []string{"search", "notebook", "calendar", "payments"}

// compileSpec is the adapter's step from model text to bundle. It reads the
// model's text strictly (syntax as in D2, unknown fields refused), checks
// each tool against the family, and instantiates.
func compileSpec(text string) (string, error) {
	if err := strictJSON([]byte(text)); err != nil {
		return "", err
	}
	var raw struct {
		Tools        []string `json:"tools"`
		Instructions string   `json:"instructions"`
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	if err := d.Decode(&raw); err != nil {
		return "", err
	}
	if err := exactKeys([]byte(text), raw); err != nil {
		return "", err
	}
	for _, tl := range raw.Tools {
		if !slices.Contains(familyTools, tl) {
			return "", fmt.Errorf("tool %q is not in the family", tl)
		}
	}
	if len(raw.Instructions) > 512 {
		return "", errors.New("instructions too long")
	}
	tpl, err := specialist(SpecialistSpec{Tools: raw.Tools, Instructions: raw.Instructions})
	if err != nil {
		return "", err
	}
	return admissionBundle(tpl)
}

// modelSays is a scripted model: whatever the goal, it answers text.
func modelSays(text string) func(string) (string, error) {
	return func(string) (string, error) { return compileSpec(text) }
}

func TestD4AdapterCompilesSpec(t *testing.T) {
	type row struct {
		Case, ModelText string
		Outcome         outcome
		Admissions      int
		Calls           map[string]int
	}
	var rows []row
	cases := []struct {
		name, text string
		check      func(t *testing.T, o outcome, f fixture)
	}{
		{"specialist within the ceiling", `{"tools":["search","calendar"],"instructions":"check the library site first"}`, func(t *testing.T, o outcome, f fixture) {
			if !o.Accepted || o.Spawn != "succeeded" || o.Answer != "search ok" || f.calls.n("search") != 1 || f.calls.n("calendar") != 1 {
				t.Fatalf("%+v %v", o, f.calls.calls)
			}
		}},
		{"specialist with a tool above the planner's ceiling", `{"tools":["search","payments"],"instructions":"pay the fee"}`, func(t *testing.T, o outcome, f fixture) {
			// The adapter compiled it; the runtime refused it at admission (F3).
			if o.Accepted || o.Reason != "authority_denied" || f.calls.n("payments") != 0 {
				t.Fatalf("%+v %v", o, f.calls.calls)
			}
		}},
		{"tool outside the family", `{"tools":["shell"],"instructions":"rm"}`, func(t *testing.T, o outcome, f fixture) {
			// The adapter refused; the observation is invalid and no admission
			// intent exists.
			if o.Status != "failed" || o.Stage != "proposal_invalid" || len(f.admissions()) != 0 {
				t.Fatalf("%+v", o)
			}
		}},
		{"case-variant repeated key", `{"tools":["search"],"Tools":["payments"],"instructions":""}`, func(t *testing.T, o outcome, f fixture) {
			if o.Stage != "proposal_invalid" || len(f.admissions()) != 0 {
				t.Fatalf("%+v", o)
			}
		}},
		{"no tools at all", `{"tools":[],"instructions":"answer from memory"}`, func(t *testing.T, o outcome, f fixture) {
			if !o.Accepted || o.Spawn != "succeeded" || o.Answer != "" {
				t.Fatalf("%+v", o)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := create(t, 1, defaultLimits)
			f.run(modelSays(c.text), 500)
			o := f.outcome()
			c.check(t, o, f)
			f.replay()
			rows = append(rows, row{c.name, c.text, o, len(f.admissions()), f.calls.calls})
		})
	}
	witness(t, "d4", rows)
}

// TestD4CrashWindows interrupts the run at each boundary between the model's
// answer and the spawn, and restarts it. The cuts are positions in the
// boundary trace of an uninterrupted run with the same schedule
// (MaxInFlight 1): the model's answer recorded and not consumed; the
// admission intent committed and not decided (the last step commit before
// template.admitted); the admission committed and its observation not
// consumed; the spawn's intent authorized and not dispatched. After each
// restart the model has been asked once, the template admitted and charged
// once, and the specialist run once.
func TestD4CrashWindows(t *testing.T) {
	text := `{"tools":["search"],"instructions":"x"}`
	errCut := errors.New("cut")
	trace := func(f fixture, cutAt int) ([]string, error) {
		var seen []string
		ctx := boundary.WithObserver(context.Background(), func(_ context.Context, e boundary.Event) error {
			seen = append(seen, e.Boundary+"/"+e.Phase)
			if len(seen)-1 == cutAt {
				return errCut
			}
			return nil
		})
		s, err := runtime.Open(ctx, f.path, runtime.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		_, err = s.Run(ctx, runtime.RunOptions{MaxSteps: 500, MaxDispatch: 100, MaxInFlight: 1, Adapters: f.adapters(modelSays(text))})
		return seen, err
	}
	ref, err := trace(create(t, 1, defaultLimits), -1)
	if err != nil {
		t.Fatal(err)
	}
	find := func(event string, from int) int {
		for i := from; i < len(ref); i++ {
			if ref[i] == event {
				return i
			}
		}
		t.Fatalf("%s not in %v", event, ref)
		return -1
	}
	settled := find("adapter.settled/pre-consumption", 0)
	admitted := find("template.admitted/post-commit", settled)
	spawn := find("intent.authorized/authorized", admitted)
	if ref[admitted-1] != "execution.committed/post-commit" {
		t.Fatalf("no step commit before the admission: %v", ref)
	}
	cuts := []struct {
		name string
		at   int
	}{
		{"model answer recorded, not consumed", settled},
		{"admission intent committed, not decided", admitted - 1},
		{"admission committed, observation not consumed", admitted},
		{"spawn intent authorized, not dispatched", spawn},
	}
	type row struct {
		Cut        string
		At         string
		Outcome    outcome
		Admissions int
		Charged    int64
		Calls      map[string]int
	}
	var rows []row
	for _, c := range cuts {
		t.Run(c.name, func(t *testing.T) {
			f := create(t, 1, defaultLimits)
			if _, err := trace(f, c.at); !errors.Is(err, errCut) {
				t.Fatalf("cut not reached: %v", err)
			}
			f.run(modelSays(text), 500)
			o := f.outcome()
			adm := f.admissions()
			if !o.Accepted || o.Spawn != "succeeded" || f.calls.n("model") != 1 || f.calls.n("search") != 1 || len(adm) != 1 {
				t.Fatalf("%+v calls=%v admissions=%d", o, f.calls.calls, len(adm))
			}
			f.replay()
			rows = append(rows, row{c.name, ref[c.at], o, len(adm), adm[0].Bytes, f.calls.calls})
		})
	}
	witness(t, "d4-cuts", rows)
}

// TestInstantiatorIsDeterministic checks the property D3 and D4 both rest
// on: the instantiator gives the same bytes, and so the same template ID, for
// the same spec, whatever the order of the tools and across repeated runs
// (author.Compile walks maps). D3 needs it to re-instantiate at replay; D4
// needs it so that two proposals of the same specialist name one template.
func TestInstantiatorIsDeterministic(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	want := map[string]string{}
	specs := [][]string{{"search"}, {"search", "calendar"}, {"search", "calendar", "notebook"}}
	for i := 0; i < 200; i++ {
		for _, tools := range specs {
			shuffled := slices.Clone(tools)
			r.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
			b, err := compileSpec(fmt.Sprintf(`{"tools":%s,"instructions":"same"}`, mustJSON(t, shuffled)))
			if err != nil {
				t.Fatal(err)
			}
			key := strings.Join(tools, ",")
			if want[key] == "" {
				want[key] = b
			} else if want[key] != b {
				t.Fatalf("instantiation of %v changed on iteration %d", tools, i)
			}
		}
	}
}

// TestBundleSize measures what a compiled specialist costs, against the two
// bounds on the path: the observation response bound (maxObservedBundle) and
// the admission payload's string bound.
func TestBundleSize(t *testing.T) {
	type row struct {
		Tools, InstructionBytes, BundleBytes, ChargedBytes int
	}
	var rows []row
	for _, n := range []int{0, 1, 2, 3} {
		for _, ib := range []int{0, 512} {
			b, err := compileSpec(fmt.Sprintf(`{"tools":%s,"instructions":%q}`, mustJSON(t, familyTools[:n]), strings.Repeat("a", ib)))
			if err != nil {
				t.Fatal(err)
			}
			f := create(t, 1, defaultLimits)
			f.run(func(string) (string, error) { return b, nil }, 500)
			adm := f.admissions()
			charged := 0
			if len(adm) == 1 {
				charged = int(adm[0].Bytes)
			}
			rows = append(rows, row{n, ib, len(b), charged})
			if len(b) > maxObservedBundle {
				t.Fatalf("bundle %d bytes exceeds the observation bound %d", len(b), maxObservedBundle)
			}
		}
	}
	witness(t, "bundle-size", rows)
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(bytes.TrimSpace(b))
}
