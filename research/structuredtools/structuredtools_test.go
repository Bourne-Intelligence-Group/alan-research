// Package structuredtools_test is the executable witness for Phase 4L
// (docs/foundational/phase4l): a model-proposed tool call whose argument is a
// bounded list of flat records. It uses only the public author, runtime and
// effects packages and the existing reducer steps.
package structuredtools_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

const (
	turns    = 3
	maxItems = 3
)

func text(n int) schema.Field { return schema.Field{Kind: "string", MaxBytes: n} }

// item is the element of the "items" argument of the order tool.
var item = schema.Record{"sku": text(16), "qty": {Kind: "int"}}

func itemsField(n int) schema.Field {
	return schema.Field{Kind: "list", MaxItems: n, MaxBytes: n * 512, Element: item}
}

func transcriptField() schema.Field { return transcriptBounded(8192) }

func transcriptBounded(bytes int) schema.Field {
	return schema.Field{Kind: "list", MaxItems: 2 * turns, MaxBytes: bytes, Element: schema.Record{
		"turn": {Kind: "int"},
		"kind": {Kind: "string", MaxBytes: 16, Enum: []string{"proposal", "result"}},
		"tool": text(16),
		"text": text(256),
	}}
}

// historyField holds every element of every proposed "items" argument, with
// its turn. Its bounds cover turns proposals of maxItems elements each, so an
// append can never exceed them (S5 shows what happens when they do not).
func historyField(itemsPerTurn, bytes int) schema.Field {
	element := schema.Record{"turn": {Kind: "int"}}
	for k, v := range item {
		element[k] = v
	}
	return schema.Field{Kind: "list", MaxItems: turns * itemsPerTurn, MaxBytes: bytes, Element: element}
}

type variant struct {
	transcriptBytes int  // byte bound of the transcript; 0 means 8192
	historyBytes    int  // byte bound of arg_items; 0 means the safe bound
	withHistory     bool // D2: copy list arguments into arg_items; D1 omits them
}

func agent(t *testing.T, v variant) author.Artifact {
	t.Helper()
	if v.historyBytes == 0 {
		v.historyBytes = turns * maxItems * 512
	}
	history := historyField(maxItems, v.historyBytes)
	if v.transcriptBytes == 0 {
		v.transcriptBytes = 8192
	}
	transcriptField := func() schema.Field { return transcriptBounded(v.transcriptBytes) }
	appendRow := func(kind string, body author.Expr) author.Step {
		return author.Append("transcript", map[string]author.Expr{"turn": author.Var("turn"), "kind": author.String(kind), "tool": author.Var("tool"), "text": body})
	}
	modelInput := schema.Record{"task": text(256), "transcript": transcriptField()}
	modelValues := map[string]author.Expr{"task": author.Var("task"), "transcript": author.Var("transcript")}
	collections := map[string]schema.Field{"transcript": transcriptField()}
	outputs := schema.Record{"answer": text(256), "transcript": transcriptField()}
	record := []author.Step{appendRow("proposal", author.Var("draft"))}
	if v.withHistory {
		modelInput["arg_items"] = history
		modelValues["arg_items"] = author.Var("arg_items")
		collections["arg_items"] = history
		outputs["arg_items"] = history
		record = append(record, author.ForEach(author.Var("items"), map[string]string{"sku": "sku", "qty": "qty"},
			author.Append("arg_items", map[string]author.Expr{"turn": author.Var("turn"), "sku": author.Var("sku"), "qty": author.Var("qty")})))
	}
	steps := []author.Step{
		author.Request("proposal", "propose", modelValues, nil),
		author.Await("propose", "proposal", map[string]string{"tool": "tool", "text": "draft", "items": "items", "valid": "proposal_valid", "disposition": "proposal_disposition"}),
		author.IfEqual(author.Var("proposal_valid"), author.Boolean(false), []author.Step{author.Failure()}, nil),
	}
	steps = append(steps, record...)
	steps = append(steps,
		author.IfEqual(author.Var("tool"), author.String("finish"), []author.Step{author.Set("answer", author.Var("draft")), author.Success()}, nil),
		author.IfEqual(author.Var("tool"), author.String("order"),
			[]author.Step{
				author.Request("call", "order", map[string]author.Expr{"items": author.Var("items")}, nil),
				author.Await("order", "call", map[string]string{"text": "result", "valid": "result_valid", "disposition": "result_disposition"}),
			},
			[]author.Step{author.Failure()}),
		author.IfEqual(author.Var("result_valid"), author.Boolean(false), []author.Step{author.Set("result", author.Var("result_disposition"))}, nil),
		appendRow("result", author.Var("result")),
		author.Add("turn", author.Var("turn"), author.Integer(1)),
	)
	d := author.Definition{
		Name:        "structured-agent",
		Inputs:      schema.Record{"task": text(256)},
		Outputs:     outputs,
		Collections: collections,
		Values:      map[string]schema.Value{"turn": schema.Int(0)},
		Effects: map[string]author.Effect{
			"propose": {Capability: "model", Input: modelInput, Output: schema.Record{
				"tool": {Kind: "string", MaxBytes: 16, Enum: []string{"finish", "order"}}, "text": text(256), "items": itemsField(maxItems)}},
			"order": {Capability: "shop", Input: schema.Record{"items": itemsField(maxItems)}, Output: schema.Record{"text": text(256)}},
		},
		Steps: []author.Step{author.Repeat(turns, steps...), author.Failure()},
	}
	a, err := author.Compile(d)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return a
}

type counter struct {
	mu    sync.Mutex
	calls map[string]int
	seen  map[string][]map[string]schema.Value
}

func (c *counter) hit(name string, payload map[string]schema.Value) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls == nil {
		c.calls, c.seen = map[string]int{}, map[string][]map[string]schema.Value{}
	}
	c.calls[name]++
	c.seen[name] = append(c.seen[name], effects.Copy(payload))
}
func (c *counter) n(name string) int { c.mu.Lock(); defer c.mu.Unlock(); return c.calls[name] }

type proposal struct {
	tool, text string
	items      []map[string]schema.Value
}

func items(pairs ...any) []map[string]schema.Value {
	var out []map[string]schema.Value
	for i := 0; i < len(pairs); i += 2 {
		var qty int64
		switch n := pairs[i+1].(type) {
		case int:
			qty = int64(n)
		case int64:
			qty = n
		}
		out = append(out, map[string]schema.Value{"sku": schema.Text(pairs[i].(string)), "qty": schema.Int(qty)})
	}
	return out
}

func rows(v schema.Value) int { r, _ := v.Records(); return len(r) }

// model answers turn n (the number of proposal rows in the transcript) with
// script[n].
type model struct {
	c      *counter
	script []proposal
}

func (m model) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/model/v1", MaxResponseBytes: 4096}, nil
}
func (m model) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	m.c.hit("model", p.Request.Payload)
	turn := (rows(p.Request.Payload["transcript"]) + 1) / 2
	s := m.script[min(turn, len(m.script)-1)]
	return effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated", Payload: map[string]schema.Value{
		"tool": schema.Text(s.tool), "text": schema.Text(s.text), "items": schema.List(s.items...)}}
}

type shop struct{ c *counter }

func (s shop) Prepare(r effects.Request) (effects.Prepared, error) {
	if err := r.Input.Record.Validate(r.Payload); err != nil {
		return effects.Prepared{}, err
	}
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/shop/v1", MaxResponseBytes: 4096}, nil
}
func (s shop) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	s.c.hit("order", p.Request.Payload)
	return effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated", Payload: map[string]schema.Value{"text": schema.Text("ordered")}}
}

type fixture struct {
	t     *testing.T
	path  string
	calls *counter
}

func create(t *testing.T, v variant) fixture {
	t.Helper()
	p, err := author.Application{"agent": {Artifact: agent(t, v), Inputs: map[string]schema.Value{"task": schema.Text("order two teapots and a mug")}}}.Provision()
	if err != nil {
		t.Fatal(err)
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

func (f fixture) try(adapters map[string]effects.Adapter) (runtime.RunReport, error) {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	defer s.Close()
	return s.Run(context.Background(), runtime.RunOptions{MaxSteps: 500, MaxDispatch: 50, Adapters: adapters})
}

func (f fixture) adapters(script []proposal) map[string]effects.Adapter {
	return map[string]effects.Adapter{"model": model{c: f.calls, script: script}, "shop": shop{c: f.calls}}
}

func (f fixture) final() (runtime.RunState, runtime.ReplayReport) {
	f.t.Helper()
	rep, err := runtime.Replay(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatalf("replay: %v", err)
	}
	return rep.Runs[0], rep
}

func (f fixture) log(name string, v any) {
	raw, _ := json.Marshal(v)
	f.t.Logf("WITNESS %s %s", name, raw)
}

var twoOrders = []proposal{
	{tool: "order", items: items("teapot", 2, "mug", 1)},
	{tool: "order", items: items("saucer", 3)},
	{tool: "finish", text: "Ordered."},
}

// S1: a list argument reaches the tool exactly as proposed, in order.
// S2 (D2): the next model request sees every earlier list argument, by turn.
// Replay agrees and dispatches nothing.
func TestListArgumentReachesToolAndModel(t *testing.T) {
	f := create(t, variant{withHistory: true})
	if _, err := f.try(f.adapters(twoOrders)); err != nil {
		t.Fatal(err)
	}
	run, rep := f.final()
	if run.Projection.Status != "succeeded" || f.calls.n("order") != 2 || f.calls.n("model") != 3 {
		t.Fatalf("status=%s calls=%v data=%v", run.Projection.Status, f.calls.calls, run.Projection.Data["proposal_disposition"])
	}
	for i, want := range [][]map[string]schema.Value{twoOrders[0].items, twoOrders[1].items} {
		got, _ := f.calls.seen["order"][i]["items"].Records()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("order %d got %v want %v", i, got, want)
		}
	}
	third, _ := f.calls.seen["model"][2]["arg_items"].Records()
	if len(third) != 3 || third[0]["turn"].Number != 0 || third[2]["sku"].Text != "saucer" || third[2]["turn"].Number != 1 {
		t.Fatalf("history seen by the model: %v", third)
	}
	before := f.calls.n("model") + f.calls.n("order")
	if _, err := runtime.Replay(context.Background(), f.path, runtime.DefaultLimits()); err != nil || f.calls.n("model")+f.calls.n("order") != before {
		t.Fatal("replay failed or dispatched", err)
	}
	f.log("list-argument", map[string]any{"intents": rep.IntentCount, "history": rep.HistoryCount, "arg_rows": len(third)})
}

// S1 without history (D1): the tool gets the list; the model's later
// requests carry no record of it beyond the transcript's result text.
func TestWithoutHistoryTheModelLosesItsArguments(t *testing.T) {
	f := create(t, variant{})
	if _, err := f.try(f.adapters(twoOrders)); err != nil {
		t.Fatal(err)
	}
	run, rep := f.final()
	if run.Projection.Status != "succeeded" || f.calls.n("order") != 2 {
		t.Fatalf("status=%s calls=%v data=%v", run.Projection.Status, f.calls.calls, run.Projection.Data["proposal_disposition"])
	}
	if _, ok := f.calls.seen["model"][2]["arg_items"]; ok {
		t.Fatal("D1 sent a history")
	}
	f.log("no-history", map[string]any{"intents": rep.IntentCount, "history": rep.HistoryCount})
}

// S3: a proposal whose list exceeds the declared MaxItems is an invalid
// observation. The run fails before any tool intent exists.
func TestOverlongListIsInvalidObservation(t *testing.T) {
	f := create(t, variant{withHistory: true})
	if _, err := f.try(f.adapters([]proposal{{tool: "order", items: items("a", 1, "b", 1, "c", 1, "d", 1)}})); err != nil {
		t.Fatal(err)
	}
	run, rep := f.final()
	if run.Projection.Status != "failed" || f.calls.n("order") != 0 || rep.IntentCount != 1 {
		t.Fatalf("status=%s intents=%d calls=%v", run.Projection.Status, rep.IntentCount, f.calls.calls)
	}
	f.log("overlong", map[string]any{"intents": rep.IntentCount})
}

// S4: the owner stops after the proposal and its history rows commit and the
// tool intent commits, before the tool is dispatched. A fresh owner sends the
// committed list once and does not ask the model again for that turn.
func TestCommittedListSurvivesRestart(t *testing.T) {
	f := create(t, variant{withHistory: true})
	first := f.adapters(twoOrders)
	delete(first, "shop")
	if _, err := f.try(first); err == nil || f.calls.n("model") != 1 || f.calls.n("order") != 0 {
		t.Fatalf("first run err=%v calls=%v", err, f.calls.calls)
	}
	if _, err := f.try(f.adapters(twoOrders)); err != nil {
		t.Fatal(err)
	}
	run, _ := f.final()
	got, _ := f.calls.seen["order"][0]["items"].Records()
	if run.Projection.Status != "succeeded" || f.calls.n("model") != 3 || f.calls.n("order") != 2 || !reflect.DeepEqual(got, twoOrders[0].items) {
		t.Fatalf("status=%s calls=%v first order %v", run.Projection.Status, f.calls.calls, got)
	}
	f.log("restart", map[string]any{"calls": f.calls.calls})
}

// S5 (attack): with a history byte bound smaller than turns x maxItems
// elements, maximum proposals overflow it on append. Record what happens.
func TestUndersizedHistoryOverflows(t *testing.T) {
	f := create(t, variant{withHistory: true, historyBytes: 600})
	full := []proposal{
		{tool: "order", items: items("aaaaaaaaaaaaaaaa", 1, "bbbbbbbbbbbbbbbb", 1, "cccccccccccccccc", 1)},
		{tool: "order", items: items("dddddddddddddddd", 1, "eeeeeeeeeeeeeeee", 1, "ffffffffffffffff", 1)},
		{tool: "finish", text: "Ordered."},
	}
	_, err := f.try(f.adapters(full))
	_, again := f.try(f.adapters(full))
	run, rep := f.final()
	f.log("overflow", map[string]any{"run_error": errString(err), "second_run_error": errString(again), "status": run.Projection.Status, "orders": f.calls.n("order"), "model": f.calls.n("model"), "intents": rep.IntentCount})
	// The append fails as a runner error, not as a program failure: the run
	// stays open at the append, every later Run stops there again, and the
	// committed first order is not sent twice.
	if err == nil || again == nil || run.Projection.Status != "open" || f.calls.n("order") != 1 || f.calls.n("model") != 2 {
		t.Fatalf("err=%v again=%v status=%s calls=%v", err, again, run.Projection.Status, f.calls.calls)
	}
}

// worstRow is the largest encoding the list byte bound can charge for one row
// of element: every string at its byte bound in a character that JSON escapes
// to six bytes ("<" becomes \u003c), every int at its widest value.
func worstRow(element schema.Record) int {
	row := map[string]schema.Value{}
	for k, f := range element {
		switch f.Kind {
		case "string":
			row[k] = schema.Value{Kind: "string", Text: strings.Repeat("<", f.MaxBytes)}
		case "int":
			row[k] = schema.Int(math.MinInt64)
		case "bool":
			row[k] = schema.Bool(false)
		}
	}
	raw, _ := json.Marshal(row)
	return len(raw)
}

// worstList is the byte bound under which n worst-case rows still fit: the
// list check charges 2 bytes for the brackets, each row and n-1 commas.
func worstList(element schema.Record, n int) int { return 2 + n*worstRow(element) + n - 1 }

// S6 (sizing rule): with the history bound set to worstList, adversarial
// proposals (every list at MaxItems, every string at its bound in escaped
// characters) fill the history without overflow, and the run succeeds.
func TestWorstCaseBoundCannotOverflow(t *testing.T) {
	element := historyField(maxItems, 1).Element
	bound := worstList(element, turns*maxItems)
	f := create(t, variant{withHistory: true, historyBytes: bound})
	sku := strings.Repeat("<", 16)
	worst := items(sku, math.MinInt64, sku, math.MinInt64, sku, math.MinInt64)
	script := []proposal{{tool: "order", items: worst}, {tool: "order", items: worst}, {tool: "order", items: worst}}
	_, err := f.try(f.adapters(script))
	run, _ := f.final()
	got, _ := run.Projection.Data["arg_items"].Records()
	f.log("worst-case", map[string]any{"bound": bound, "row": worstRow(element), "rows": len(got), "status": run.Projection.Status, "run_error": errString(err)})
	// Three turns of orders exhaust the turn budget, so the run fails by the
	// loop's rule, not by an append.
	if err != nil || len(got) != turns*maxItems || run.Projection.Status != "failed" {
		t.Fatalf("err=%v rows=%d status=%s", err, len(got), run.Projection.Status)
	}
	// The bound is an upper bound, not a tight one: the real turns (0..2)
	// encode shorter than the widest int. Record the margin.
	raw, _ := json.Marshal(got)
	f.log("worst-case-margin", map[string]any{"used_approx": len(raw), "bound": bound})
}

// S7 (the same hazard without lists): a Phase 4A transcript whose byte bound
// is below its worst case strands the run when the model writes escaped text.
func TestUndersizedTranscriptStrandsTheLoop(t *testing.T) {
	f := create(t, variant{transcriptBytes: 4000})
	long := strings.Repeat("<", 256)
	_, err := f.try(f.adapters([]proposal{{tool: "order", text: long, items: items("a", 1)}, {tool: "order", text: long, items: items("b", 1)}, {tool: "order", text: long, items: items("c", 1)}}))
	run, _ := f.final()
	f.log("transcript-overflow", map[string]any{"status": run.Projection.Status, "run_error": errString(err), "transcript_bound": 4000, "transcript_worst": worstList(transcriptField().Element, 2*turns)})
	if err == nil || run.Projection.Status != "open" {
		t.Fatalf("err=%v status=%s", err, run.Projection.Status)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	var target interface{ Unwrap() error }
	_ = errors.As(err, &target)
	return err.Error()
}
