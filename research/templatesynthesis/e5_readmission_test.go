package templatesynthesis_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

// E5: what admitting the same bytes again costs. A planner that asks a model
// for a specialist per subtask will often get the same specialist back. F2
// gives it the same ID and the store retains its bytes once (INSERT OR
// IGNORE), but F5 as implemented charges every accepted admission its full
// count and bytes.
func TestE5ReadmissionIsChargedAgain(t *testing.T) {
	text := `{"tools":["search"],"instructions":"x"}`
	type row struct {
		Limit      int64
		Outcome    outcome
		Admissions []string
		Charged    int64
		IDs        []string
	}
	var rows []row
	for _, limit := range []int64{1, 2} {
		f := create(t, 2, limits{admissions: limit, admissionBytes: 4 << 20})
		f.run(modelSays(text), 500)
		o := f.outcome()
		adm := f.admissions()
		r := row{Limit: limit, Outcome: o}
		for _, a := range adm {
			r.Admissions = append(r.Admissions, a.Reason)
			r.Charged += a.Bytes
			r.IDs = append(r.IDs, a.TemplateID)
		}
		rows = append(rows, r)
		f.replay()
		switch limit {
		case 1:
			// The template exists and is visible, yet the second admission of the
			// identical bytes is refused for budget, and the planner, which reads
			// the latest decision, does not spawn.
			if len(adm) != 2 || adm[0].Reason != "accepted" || adm[1].Reason != "admission_limit" || o.Accepted || o.Spawn != "" {
				t.Fatalf("%+v %+v", o, adm)
			}
		case 2:
			// Both accepted, one template, charged twice.
			if len(adm) != 2 || adm[0].TemplateID != adm[1].TemplateID || adm[1].Bytes != adm[0].Bytes || adm[0].Bytes == 0 || !o.Accepted {
				t.Fatalf("%+v %+v", o, adm)
			}
		}
	}
	witness(t, "e5", rows)
}

// spawnFirstPlanner is the pattern that avoids paying again with no runtime
// change: the adapter returns the template's ID with its bundle, and the
// planner tries the spawn first and admits only when the spawn is refused
// because the template is not visible. It does this for two subtasks.
func spawnFirstPlanner(t *testing.T) author.Artifact {
	t.Helper()
	spawn := func(tag string) []author.Step {
		return []author.Step{
			author.InvokeTemplate("pending", "run", author.Var("template"), map[string]author.Expr{"task": author.Var("goal")}, nil),
			author.AwaitTemplate("run", "pending", author.Var("template"), author.InvocationOutcomeBindings{Status: "status", Reason: "why_" + tag, ResponsePresent: "present", Response: map[string]string{"answer": "answer"}}),
		}
	}
	body := []author.Step{
		author.Request("ask", "propose", map[string]author.Expr{"goal": author.Var("goal")}, nil),
		author.Await("propose", "ask", map[string]string{"bundle": "bundle", "template": "template", "valid": "valid"}),
		author.IfEqual(author.Var("valid"), author.Boolean(false), []author.Step{author.Failure()}, nil),
	}
	body = append(body, spawn("first")...)
	// A template that no admission has made visible is refused
	// (template_missing, or template_denied if it exists under another root)
	// before any run is created.
	body = append(body, author.IfEqual(author.Var("status"), author.String("succeeded"), nil, append([]author.Step{
		author.Admit("req", "specialist", author.Var("bundle")),
		author.AwaitAdmission("specialist", "req", map[string]string{"accepted": "accepted", "reason": "reason", "template": "admitted"}),
	}, spawn("second")...)))
	body = append(body, author.Append("log", map[string]author.Expr{"first": author.Var("why_first"), "second": author.Var("why_second")}))
	a, err := author.Compile(author.Definition{
		Name:        "spawn-first-planner",
		Inputs:      schema.Record{"goal": text(256)},
		Collections: map[string]schema.Field{"log": logField},
		Outputs:     schema.Record{"log": logField},
		Values:      map[string]schema.Value{"why_first": schema.Text(""), "why_second": schema.Text(""), "status": schema.Text(""), "answer": schema.Text(""), "reason": schema.Text(""), "admitted": schema.Text(""), "accepted": schema.Bool(false)},
		Effects: map[string]author.Effect{
			"propose": {Capability: "model", Input: schema.Record{"goal": text(256)}, Output: schema.Record{"bundle": bundleField, "template": text(64)}},
		},
		Admissions:         []string{"specialist"},
		DynamicInvocations: map[string]author.Boundary{"run": {Input: taskRecord, Output: answerRecord}},
		Steps:              []author.Step{author.Repeat(2, body...), author.Success()},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return a
}

var logField = schema.Field{Kind: "list", MaxItems: 4, MaxBytes: 1 << 16, Element: schema.Record{"first": text(4096), "second": text(4096)}}

// idModel returns the compiled bundle and its template ID.
type idModel struct{ c *counter }

func (m idModel) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/model/v1", MaxResponseBytes: maxObservedBundle}, nil
}

func (m idModel) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	m.c.hit("model")
	tpl := specialistOrPanic(SpecialistSpec{Tools: []string{"search"}, Instructions: "x"})
	b, err := author.AdmissionBundle(tpl)
	if err != nil {
		panic(err)
	}
	return effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated", Payload: map[string]schema.Value{"bundle": schema.Text(b), "template": schema.Text(tpl.ID())}}
}

func specialistOrPanic(s SpecialistSpec) author.Template {
	tpl, err := specialist(s)
	if err != nil {
		panic(err)
	}
	return tpl
}

func TestE5SpawnFirstAvoidsReadmission(t *testing.T) {
	app := author.Application{"root": {Artifact: spawnFirstPlanner(t), Inputs: map[string]schema.Value{"goal": schema.Text("two subtasks")}}}
	p, err := app.Provision()
	if err != nil {
		t.Fatal(err)
	}
	p.Composition = &runtime.CompositionProvision{Version: "alan/composition/v2", Roots: []runtime.ResourceRoot{{
		Run: runtime.RunID{Subject: "root", Generation: 1}, Members: []runtime.RunID{{Subject: "root", Generation: 1}}, Capabilities: rootCaps,
		// Two invocations suffice: a spawn refused for an unknown template
		// is not charged.
		Limits: runtime.ResourceLimits{MaxInvocations: 2, MaxCreatedRuns: 2, MaxDepth: 1, MaxInFlight: 1, MaxEffects: 16, MaxAdmissions: 1, MaxAdmissionBytes: 1 << 20},
	}}}
	p.TemplateAdmission = true
	path := filepath.Join(t.TempDir(), "spawnfirst.sqlite")
	s, err := runtime.Create(context.Background(), path, p, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	c := &counter{}
	adapters := map[string]effects.Adapter{"model": idModel{c: c}, "search": tool{name: "search", c: c}}
	if _, err = s.Run(context.Background(), runtime.RunOptions{MaxSteps: 1000, MaxDispatch: 100, MaxInFlight: 1, Adapters: adapters}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Snapshot(context.Background(), runtime.RunID{Subject: "root", Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	adm, err := s.TemplateAdmissions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err = runtime.Replay(context.Background(), path, runtime.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	witness(t, "e5-spawn-first", map[string]any{"status": st.Projection.Status, "log": st.Projection.Data["log"], "admissions": len(adm), "calls": c.calls})
	if st.Projection.Status != "succeeded" || len(adm) != 1 || c.n("search") != 2 {
		t.Fatalf("%s admissions=%d calls=%v log=%+v", st.Projection.Status, len(adm), c.calls, st.Projection.Data["log"])
	}
}
