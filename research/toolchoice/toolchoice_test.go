// Package toolchoice_test is the executable witness for the model-proposed
// tool-choice loop (docs/foundational/phase4a). It uses only the public author,
// runtime and effects packages and the existing reducer steps.
package toolchoice_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

const turns = 4

func text(n int) schema.Field { return schema.Field{Kind: "string", MaxBytes: n} }

var tools = []string{"search", "note", "finish"}

func transcriptField() schema.Field {
	return schema.Field{Kind: "list", MaxItems: 2 * turns, MaxBytes: 8192, Element: schema.Record{
		"turn": {Kind: "int"},
		"kind": {Kind: "string", MaxBytes: 16, Enum: []string{"proposal", "result"}},
		"tool": text(32),
		"text": text(256),
	}}
}

// proposalOutput is the closed proposal contract. With closedTools, the tool
// name is an enum of the declared tools; otherwise it is an unconstrained string
// and only the program's branches decide.
func proposalOutput(closedTools bool) schema.Record {
	tool := text(32)
	if closedTools {
		tool.Enum = tools
	}
	return schema.Record{"tool": tool, "query": text(128), "text": text(256)}
}

func agent(t *testing.T, closedTools bool) author.Artifact {
	t.Helper()
	appendRow := func(kind string, tool, body author.Expr) author.Step {
		return author.Append("transcript", map[string]author.Expr{"turn": author.Var("turn"), "kind": author.String(kind), "tool": tool, "text": body})
	}
	d := author.Definition{
		Name:        "tool-agent",
		Inputs:      schema.Record{"task": text(256)},
		Outputs:     schema.Record{"answer": text(256), "transcript": transcriptField()},
		Collections: map[string]schema.Field{"transcript": transcriptField()},
		Values:      map[string]schema.Value{"turn": schema.Int(0)},
		Effects: map[string]author.Effect{
			"propose": {Capability: "model", Input: schema.Record{"task": text(256), "transcript": transcriptField()}, Output: proposalOutput(closedTools)},
			"search":  {Capability: "corpus", Input: schema.Record{"query": text(128)}, Output: schema.Record{"text": text(256)}},
			"note":    {Capability: "notebook", Input: schema.Record{"text": text(256)}, Output: schema.Record{"text": text(256)}},
		},
		Steps: []author.Step{
			author.Repeat(turns,
				author.Request("proposal", "propose", map[string]author.Expr{"task": author.Var("task"), "transcript": author.Var("transcript")}, nil),
				author.Await("propose", "proposal", map[string]string{"tool": "tool", "query": "query", "text": "draft", "valid": "proposal_valid"}),
				// An invalid proposal (malformed, refused, or outside the closed
				// tool set) ends the run before any tool intent exists.
				author.IfEqual(author.Var("proposal_valid"), author.Boolean(false), []author.Step{author.Failure()}, nil),
				appendRow("proposal", author.Var("tool"), author.Var("query")),
				author.IfEqual(author.Var("tool"), author.String("finish"), []author.Step{author.Set("answer", author.Var("draft")), author.Success()}, nil),
				author.IfEqual(author.Var("tool"), author.String("search"),
					[]author.Step{
						author.Request("call", "search", map[string]author.Expr{"query": author.Var("query")}, nil),
						author.Await("search", "call", map[string]string{"text": "result", "valid": "result_valid", "disposition": "result_disposition"}),
					},
					[]author.Step{author.IfEqual(author.Var("tool"), author.String("note"),
						[]author.Step{
							author.Request("call", "note", map[string]author.Expr{"text": author.Var("draft")}, nil),
							author.Await("note", "call", map[string]string{"text": "result", "valid": "result_valid", "disposition": "result_disposition"}),
						},
						// A tool name the program does not declare is never dispatched.
						[]author.Step{author.Failure()})}),
				// A known rejection, including a refused authorization, is a value: its
				// disposition is what the model sees on its next turn.
				author.IfEqual(author.Var("result_valid"), author.Boolean(false), []author.Step{author.Set("result", author.Var("result_disposition"))}, nil),
				appendRow("result", author.Var("tool"), author.Var("result")),
				author.Add("turn", author.Var("turn"), author.Integer(1)),
			),
			// The turn budget is exhausted without a finish proposal.
			author.Failure(),
		},
	}
	a, err := author.Compile(d)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return a
}

// counter records what each fake adapter was asked to do.
type counter struct {
	mu    sync.Mutex
	calls map[string]int
	seen  []map[string]schema.Value
}

func (c *counter) hit(name string, payload map[string]schema.Value) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls == nil {
		c.calls = map[string]int{}
	}
	c.calls[name]++
	c.seen = append(c.seen, effects.Copy(payload))
}
func (c *counter) n(name string) int { c.mu.Lock(); defer c.mu.Unlock(); return c.calls[name] }

type proposal struct{ tool, query, text, disposition string }

// scriptedModel answers by transcript length, so a replayed or repeated request
// for the same turn would be visible as a second call for that turn.
type scriptedModel struct {
	c      *counter
	script []proposal
}

func (m scriptedModel) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/model/v1", MaxResponseBytes: 4096}, nil
}
func (m scriptedModel) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	m.c.hit("model", p.Request.Payload)
	turn := rows(p.Request.Payload["transcript"]) / 2
	c := effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated"}
	if turn >= len(m.script) {
		c.Payload = map[string]schema.Value{"tool": schema.Text("search"), "query": schema.Text("again"), "text": schema.Text("")}
		return c
	}
	s := m.script[turn]
	if s.disposition != "" {
		c.Disposition = s.disposition
	}
	c.Payload = map[string]schema.Value{"tool": schema.Text(s.tool), "query": schema.Text(s.query), "text": schema.Text(s.text)}
	return c
}

type tool struct {
	name        string
	c           *counter
	disposition string
}

func (a tool) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/" + a.name + "/v1", MaxResponseBytes: 4096}, nil
}
func (a tool) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	a.c.hit(a.name, p.Request.Payload)
	c := effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated", Payload: map[string]schema.Value{"text": schema.Text(a.name + " ok")}}
	if a.disposition != "" {
		c.Disposition = a.disposition
		if a.disposition != "validated" {
			c.Payload = nil
		}
	}
	return c
}

type fixture struct {
	t     *testing.T
	path  string
	calls *counter
}

func create(t *testing.T, closedTools bool, edit func(*runtime.Provision)) fixture {
	t.Helper()
	app := author.Application{"agent": {Artifact: agent(t, closedTools), Inputs: map[string]schema.Value{"task": schema.Text("find the opening date and note it")}}}
	p, err := app.Provision()
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(&p)
	}
	path := filepath.Join(t.TempDir(), "agent.sqlite")
	s, err := runtime.Create(context.Background(), path, p, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	return fixture{t: t, path: path, calls: &counter{}}
}

func (f fixture) run(adapters map[string]effects.Adapter) runtime.RunReport {
	f.t.Helper()
	r, err := f.try(adapters)
	if err != nil {
		f.t.Fatalf("run: %v", err)
	}
	return r
}

func (f fixture) try(adapters map[string]effects.Adapter) (runtime.RunReport, error) {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	defer s.Close()
	return s.Run(context.Background(), runtime.RunOptions{MaxSteps: 500, MaxDispatch: 50, Adapters: adapters})
}

func (f fixture) all(script []proposal, toolDisposition string) map[string]effects.Adapter {
	return map[string]effects.Adapter{
		"model":    scriptedModel{c: f.calls, script: script},
		"corpus":   tool{name: "search", c: f.calls, disposition: toolDisposition},
		"notebook": tool{name: "note", c: f.calls},
	}
}

func (f fixture) final() (runtime.RunState, runtime.ReplayReport) {
	f.t.Helper()
	rep, err := runtime.Replay(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatalf("replay: %v", err)
	}
	if len(rep.Runs) != 1 {
		f.t.Fatalf("runs=%d", len(rep.Runs))
	}
	return rep.Runs[0], rep
}

func (f fixture) log(name string, v any) {
	raw, _ := json.Marshal(v)
	f.t.Logf("WITNESS %s %s", name, raw)
}

var happy = []proposal{
	{tool: "search", query: "opening date"},
	{tool: "note", text: "opens 2027-01-04"},
	{tool: "finish", text: "The reading room opens on 2027-01-04."},
}

// W1: the model chooses among declared tools across turns; the transcript the
// model sees grows by one proposal and one result per turn; replay dispatches
// nothing and agrees with the run.
func TestToolLoopCompletes(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all(happy, ""))
	run, rep := f.final()
	if run.Projection.Status != "succeeded" || run.Projection.Data["answer"].Text != happy[2].text {
		t.Fatalf("final=%+v", run.Projection)
	}
	if got := rows(run.Projection.Data["transcript"]); got != 5 {
		t.Fatalf("transcript rows=%d", got)
	}
	if f.calls.n("model") != 3 || f.calls.n("search") != 1 || f.calls.n("note") != 1 {
		t.Fatalf("calls=%v", f.calls.calls)
	}
	before := f.calls.calls["model"]
	if _, err := runtime.Replay(context.Background(), f.path, runtime.DefaultLimits()); err != nil || f.calls.n("model") != before {
		t.Fatal("replay dispatched or failed", err)
	}
	f.log("complete", map[string]any{"intents": rep.IntentCount, "history": rep.HistoryCount, "calls": f.calls.calls})
}

// W2: a host stops after the proposal is consumed and the tool intent is
// committed but before the tool is dispatched (its adapter is not registered).
// A fresh owner dispatches the committed tool request once and never asks the
// model to propose that turn again.
func TestCommittedProposalSurvivesRestart(t *testing.T) {
	f := create(t, true, nil)
	adapters := f.all(happy, "")
	delete(adapters, "corpus")
	first, err := f.try(adapters)
	if err == nil || f.calls.n("model") != 1 || f.calls.n("search") != 0 {
		t.Fatalf("first=%+v err=%v calls=%v", first, err, f.calls.calls)
	}
	f.run(f.all(happy, ""))
	run, _ := f.final()
	if run.Projection.Status != "succeeded" || f.calls.n("model") != 3 || f.calls.n("search") != 1 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	f.log("restart", map[string]any{"first_error": err.Error(), "calls": f.calls.calls})
}

// W3: with a closed tool contract, a proposal naming an undeclared tool is an
// invalid observation. The run fails before any tool intent is committed.
func TestUndeclaredToolIsInvalidObservation(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all([]proposal{{tool: "delete_everything", query: "*"}}, ""))
	run, rep := f.final()
	if run.Projection.Status != "failed" || f.calls.n("search")+f.calls.n("note") != 0 || rep.IntentCount != 1 {
		t.Fatalf("status=%s intents=%d calls=%v", run.Projection.Status, rep.IntentCount, f.calls.calls)
	}
	f.log("undeclared-closed", map[string]any{"intents": rep.IntentCount, "data": run.Projection.Data["tool"]})
}

// W4: without the enum, the same proposal is a valid observation, and only the
// program's branch structure keeps it from reaching a tool.
func TestUndeclaredToolWithoutEnumStopsAtBranch(t *testing.T) {
	f := create(t, false, nil)
	f.run(f.all([]proposal{{tool: "delete_everything", query: "*"}}, ""))
	run, rep := f.final()
	if run.Projection.Status != "failed" || f.calls.n("search")+f.calls.n("note") != 0 || rep.IntentCount != 1 {
		t.Fatalf("status=%s intents=%d", run.Projection.Status, rep.IntentCount)
	}
	if run.Projection.Data["tool"].Text != "delete_everything" {
		t.Fatalf("open string was not retained: %+v", run.Projection.Data["tool"])
	}
	f.log("undeclared-open", map[string]any{"intents": rep.IntentCount, "tool": run.Projection.Data["tool"].Text})
}

// W5: a provider refusal or malformed reply is a known rejection with typed
// defaults, so the run fails deterministically with no tool intent.
func TestRefusedProposalFails(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all([]proposal{{disposition: "refused"}}, ""))
	run, rep := f.final()
	if run.Projection.Status != "failed" || rep.IntentCount != 1 {
		t.Fatalf("status=%s intents=%d", run.Projection.Status, rep.IntentCount)
	}
}

// W6: the turn budget bounds model calls. A model that never finishes is asked
// exactly `turns` times and the run fails.
func TestTurnBudgetBoundsModelCalls(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all(nil, ""))
	run, _ := f.final()
	if run.Projection.Status != "failed" || f.calls.n("model") != turns || f.calls.n("search") != turns {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	if got := rows(run.Projection.Data["transcript"]); got != 2*turns {
		t.Fatalf("transcript rows=%d", got)
	}
}

// W7: a known tool rejection is a value. The model sees it on the next turn.
func TestKnownToolRejectionIsShownToModel(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all([]proposal{{tool: "search", query: "x"}, {tool: "finish", text: "could not find it"}}, "rejected"))
	run, _ := f.final()
	if run.Projection.Status != "succeeded" {
		t.Fatalf("status=%s", run.Projection.Status)
	}
	last, _ := f.calls.seen[len(f.calls.seen)-1]["transcript"].Records()
	if len(last) != 2 || last[1]["text"].Text != "rejected" {
		t.Fatalf("model did not see the rejection: %+v", last)
	}
}

// W8: an unknown tool outcome is not a value. The loop stops at the await, the
// model is not asked again, and a fresh owner neither re-sends the tool call nor
// lets the loop continue. Reporting the unknown to the model needs a new run.
func TestUnknownToolOutcomeBlocksLoop(t *testing.T) {
	f := create(t, true, nil)
	first := f.run(f.all(happy, "unknown"))
	second := f.run(f.all(happy, ""))
	run, _ := f.final()
	if run.Projection.Status != "open" || f.calls.n("model") != 1 || f.calls.n("search") != 1 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	if !first.Quiescent || !second.Quiescent || len(second.OpenRuns) != 1 {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	f.log("unknown", map[string]any{"first": first, "second": second, "calls": f.calls.calls})
}

// Phase 4E C1: an application that "continues" past W8 by starting a fresh
// run from what it knows re-sends the unknown tool call. Nothing links the two
// runs, so no runtime rule can refuse the second send. This is why continuing
// past an unknown outcome needs a runtime construct (docs/foundational/phase4e).
func TestHostCopyResendsUnknownTool(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all(happy, "unknown"))
	if run, _ := f.final(); run.Projection.Status != "open" {
		t.Fatalf("first run status=%s", run.Projection.Status)
	}
	g := create(t, true, nil)
	g.calls = f.calls // one endpoint, two stores
	g.run(g.all(happy, ""))
	var queries []string
	for _, p := range f.calls.seen {
		if q, ok := p["query"]; ok && len(p) == 1 {
			queries = append(queries, q.Text)
		}
	}
	if f.calls.n("search") != 2 || len(queries) != 2 || queries[0] != queries[1] {
		t.Fatalf("expected the same search sent twice, calls=%v queries=%q", f.calls.calls, queries)
	}
	f.log("host-copy", map[string]any{"calls": f.calls.calls, "queries": queries})
}

// W9: withholding a tool's grant at provisioning. A proposal for that tool
// commits an intent that is refused at authorization; the refusal is recorded,
// the tool is never called, and the model is not asked again.
func TestWithheldGrantIsNotDispatched(t *testing.T) {
	f := create(t, true, func(p *runtime.Provision) {
		kept := p.Permissions[:0]
		for _, g := range p.Permissions {
			if g.Target == "notebook" {
				continue
			}
			kept = append(kept, g)
		}
		p.Permissions = kept
	})
	report := f.run(f.all([]proposal{{tool: "note", text: "x"}, {tool: "finish", text: "could not save"}}, ""))
	run, rep := f.final()
	seen, _ := f.calls.seen[len(f.calls.seen)-1]["transcript"].Records()
	if f.calls.n("note") != 0 || run.Projection.Status != "succeeded" || len(seen) != 2 {
		t.Fatalf("withheld tool: status=%s calls=%v seen=%v", run.Projection.Status, f.calls.calls, seen)
	}
	t.Logf("model saw refusal as %q", seen[1]["text"].Text)
	f.log("withheld", map[string]any{"status": run.Projection.Status, "intents": rep.IntentCount, "report": report, "calls": f.calls.calls})
}

func rows(v schema.Value) int { n, _ := v.Len(); return n }
