// Package templatesynthesis_test holds the Phase 4K experiments
// (docs/foundational/phase4k/00-report.md): how a running computation can
// turn a model's proposal into a template that Phase 4F admits. It uses only
// the public author, runtime, effects and schema packages, and the research
// executor as it is at the base commit. Nothing here changes the executor.
package templatesynthesis_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"testing"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
	_ "github.com/mattn/go-sqlite3"
)

func text(n int) schema.Field { return schema.Field{Kind: "string", MaxBytes: n} }

var (
	taskRecord   = schema.Record{"task": text(256)}
	answerRecord = schema.Record{"answer": text(512)}
	bundleField  = schema.Field{Kind: "string", MaxBytes: schema.MaxStringBytes}
)

// rootCaps is what the operator approved for the planner's root: the model
// and three tools. "payments" is a real capability of the host that this root
// was not given.
var rootCaps = []string{"model", "search", "notebook", "calendar"}

// toolNames are the tools a specialist may be given.
var toolNames = []string{"search", "notebook", "calendar", "payments"}

// SpecialistSpec is what a model proposes in the typed designs (D3, D4): the
// tools a helper should hold and the instructions it carries. It is data, not
// a program.
type SpecialistSpec struct {
	Tools        []string
	Instructions string
}

// specialist is the trusted instantiator: the one operator-written function
// that turns a spec into a template. The template's capabilities are exactly
// the tools named, and its entry program calls each named tool once, in a
// fixed order, then answers with the last tool result and the instructions.
// The instructions are a string literal in the program bytes: they are data
// in a closed position, never code.
func specialist(spec SpecialistSpec) (author.Template, error) {
	tools := slices.Clone(spec.Tools)
	sort.Strings(tools)
	tools = slices.Compact(tools)
	effects := map[string]author.Effect{}
	steps := []author.Step{author.Receive("public", map[string]string{"task": "task"})}
	last := author.String("")
	for _, t := range tools {
		effects[t] = author.Effect{Capability: t, Input: schema.Record{"query": text(256)}, Output: schema.Record{"text": text(256)}}
		steps = append(steps,
			author.Request("call_"+t, t, map[string]author.Expr{"query": author.Var("task")}, nil),
			author.Await(t, "call_"+t, map[string]string{"text": "result_" + t}),
		)
		last = author.Var("result_" + t)
	}
	steps = append(steps,
		author.Set("note", author.String(spec.Instructions)),
		author.Send("public", map[string]author.Expr{"answer": last}),
		author.Success(),
	)
	a, err := author.Compile(author.Definition{
		Name:    "specialist",
		Values:  map[string]schema.Value{"note": schema.Text("")},
		Effects: effects,
		Ports:   map[string]author.Port{"public": {Peer: "caller", Obligation: "work", Receive: taskRecord, Send: answerRecord}},
		Steps:   steps,
	})
	if err != nil {
		return author.Template{}, err
	}
	return author.NewTemplate(author.Application{"entry": {Artifact: a, Inputs: map[string]schema.Value{}}}, "entry", "public")
}

func mustSpecialist(t *testing.T, spec SpecialistSpec) author.Template {
	t.Helper()
	tpl, err := specialist(spec)
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

func mustBundle(t *testing.T, tpl author.Template) string {
	t.Helper()
	b, err := author.AdmissionBundle(tpl)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// planner asks the model for a bundle, admits it, spawns it with the goal as
// its task, and records each outcome. admissions is the number of times it
// admits the same bundle before spawning (E5 uses 2).
func planner(t *testing.T, admissions int) author.Artifact {
	t.Helper()
	sites := []string{}
	steps := []author.Step{
		author.Request("ask", "propose", map[string]author.Expr{"goal": author.Var("goal")}, nil),
		author.Await("propose", "ask", map[string]string{"bundle": "bundle", "valid": "valid"}),
		author.IfEqual(author.Var("valid"), author.Boolean(false), []author.Step{author.Set("stage", author.String("proposal_invalid")), author.Failure()}, nil),
	}
	for i := range admissions {
		site := "specialist"
		if i > 0 {
			site = "again"
		}
		sites = append(sites, site)
		steps = append(steps,
			author.Admit("req_"+site, site, author.Var("bundle")),
			author.AwaitAdmission(site, "req_"+site, map[string]string{"accepted": "accepted", "reason": "reason", "template": "template"}),
		)
	}
	steps = append(steps,
		author.IfEqual(author.Var("accepted"), author.Boolean(true), []author.Step{
			author.InvokeTemplate("pending", "run", author.Var("template"), map[string]author.Expr{"task": author.Var("goal")}, nil),
			author.AwaitTemplate("run", "pending", author.Var("template"), author.InvocationOutcomeBindings{Status: "status", Reason: "why", ResponsePresent: "present", Response: map[string]string{"answer": "answer"}}),
		}, nil),
		author.Success(),
	)
	a, err := author.Compile(author.Definition{
		Name:   "planner",
		Inputs: schema.Record{"goal": text(256)},
		Values: map[string]schema.Value{"stage": schema.Text(""), "why": schema.Text(""), "status": schema.Text(""), "answer": schema.Text(""), "reason": schema.Text(""), "template": schema.Text(""), "accepted": schema.Bool(false)},
		Effects: map[string]author.Effect{
			"propose": {Capability: "model", Input: schema.Record{"goal": text(256)}, Output: schema.Record{"bundle": bundleField}},
		},
		Admissions:         sites,
		DynamicInvocations: map[string]author.Boundary{"run": {Input: taskRecord, Output: answerRecord}},
		Steps:              steps,
	})
	if err != nil {
		t.Fatalf("compile planner: %v", err)
	}
	return a
}

// counter records adapter calls, so that replay dispatching anything would
// be visible.
type counter struct {
	mu    sync.Mutex
	calls map[string]int
}

func (c *counter) hit(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls == nil {
		c.calls = map[string]int{}
	}
	c.calls[name]++
}

func (c *counter) n(name string) int { c.mu.Lock(); defer c.mu.Unlock(); return c.calls[name] }

// model is the provider adapter for the "model" capability. propose maps the
// goal to the bundle text the observation will carry, or to an error that
// becomes an invalid observation. In D1 it returns what a model wrote; in D4
// it is the trusted compile step that runs after the model answered.
type model struct {
	c       *counter
	propose func(goal string) (string, error)
}

func (m model) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/model/v1", MaxResponseBytes: maxObservedBundle}, nil
}

func (m model) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	m.c.hit("model")
	c := effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated"}
	bundle, err := m.propose(p.Request.Payload["goal"].Text)
	if err != nil {
		c.Disposition = "rejected"
		return c
	}
	c.Payload = map[string]schema.Value{"bundle": schema.Text(bundle)}
	return c
}

type tool struct {
	name string
	c    *counter
}

func (a tool) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/" + a.name + "/v1", MaxResponseBytes: 4096}, nil
}

func (a tool) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	a.c.hit(a.name)
	return effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated", Payload: map[string]schema.Value{"text": schema.Text(a.name + " ok")}}
}

type fixture struct {
	t     *testing.T
	path  string
	calls *counter
}

type limits struct{ admissions, admissionBytes int64 }

var defaultLimits = limits{admissions: 4, admissionBytes: 4 << 20}

func create(t *testing.T, admissions int, l limits) fixture {
	t.Helper()
	app := author.Application{"root": {Artifact: planner(t, admissions), Inputs: map[string]schema.Value{"goal": schema.Text("find the reading room's opening date")}}}
	p, err := app.Provision()
	if err != nil {
		t.Fatal(err)
	}
	if p.Composition == nil {
		p.Composition = &runtime.CompositionProvision{}
	}
	p.Composition.Version = "alan/composition/v2"
	p.Composition.Roots = []runtime.ResourceRoot{{
		Run:          runtime.RunID{Subject: "root", Generation: 1},
		Members:      []runtime.RunID{{Subject: "root", Generation: 1}},
		Capabilities: rootCaps,
		Limits:       runtime.ResourceLimits{MaxInvocations: 4, MaxCreatedRuns: 4, MaxDepth: 1, MaxInFlight: 1, MaxEffects: 16, MaxAdmissions: l.admissions, MaxAdmissionBytes: l.admissionBytes},
	}}
	p.TemplateAdmission = true
	path := filepath.Join(t.TempDir(), "synthesis.sqlite")
	s, err := runtime.Create(context.Background(), path, p, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	return fixture{t: t, path: path, calls: &counter{}}
}

func (f fixture) adapters(propose func(string) (string, error)) map[string]effects.Adapter {
	out := map[string]effects.Adapter{"model": model{c: f.calls, propose: propose}}
	for _, n := range toolNames {
		out[n] = tool{name: n, c: f.calls}
	}
	return out
}

func (f fixture) run(propose func(string) (string, error), maxSteps int) runtime.RunReport {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	defer s.Close()
	r, err := s.Run(context.Background(), runtime.RunOptions{MaxSteps: maxSteps, MaxDispatch: 100, MaxInFlight: 1, Adapters: f.adapters(propose)})
	if err != nil {
		f.t.Fatalf("run: %v", err)
	}
	return r
}

// outcome is what the planner recorded.
type outcome struct {
	Status, Stage, Reason, Template, Spawn, Why, Answer string
	Accepted                                            bool
}

func (f fixture) outcome() outcome {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	defer s.Close()
	st, err := s.Snapshot(context.Background(), runtime.RunID{Subject: "root", Generation: 1})
	if err != nil {
		f.t.Fatal(err)
	}
	d := st.Projection.Data
	return outcome{Status: st.Projection.Status, Stage: d["stage"].Text, Reason: d["reason"].Text, Template: d["template"].Text, Spawn: d["status"].Text, Why: d["why"].Text, Answer: d["answer"].Text, Accepted: d["accepted"].Flag}
}

func (f fixture) admissions() []runtime.TemplateAdmission {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	defer s.Close()
	out, err := s.TemplateAdmissions(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// replay checks the store from retained bytes and that it dispatched
// nothing.
func (f fixture) replay() {
	f.t.Helper()
	before := map[string]int{}
	for k, v := range f.calls.calls {
		before[k] = v
	}
	if _, err := runtime.Replay(context.Background(), f.path, runtime.DefaultLimits()); err != nil {
		f.t.Fatalf("replay: %v", err)
	}
	if _, err := runtime.Inspect(context.Background(), f.path, runtime.DefaultLimits()); err != nil {
		f.t.Fatalf("inspect: %v", err)
	}
	for k, v := range f.calls.calls {
		if before[k] != v {
			f.t.Fatalf("replay dispatched %s", k)
		}
	}
}

func witness(t *testing.T, name string, v any) {
	raw, _ := json.Marshal(v)
	t.Logf("WITNESS %s %s", name, raw)
}

// maxObservedBundle is the largest response an adapter may declare under
// runtime.DefaultLimits: MaxObservationBytes/8 (internal/executor/adapters.go).
// A bundle delivered in an observation is bounded by it, not by the 1 MiB
// string limit of an admission payload.
const maxObservedBundle = (1 << 20) / 8

func admissionBundle(tpl author.Template) (string, error) { return author.AdmissionBundle(tpl) }
