// Package structuredresults_test is the executable witness for Phase 4M
// (docs/foundational/phase4m): a model-proposed tool loop whose tools return
// structured results, an integer field and a bounded list of flat records
// beside the text. It uses only the public author, runtime and effects
// packages and the existing reducer steps.
package structuredresults_test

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
	turns   = 3
	maxLots = 2
)

func text(n int) schema.Field { return schema.Field{Kind: "string", MaxBytes: n} }

// lot is the element of the "lots" output of the inventory tool.
var lot = schema.Record{"lot": text(8), "qty": {Kind: "int"}}

func lotsField() schema.Field {
	return schema.Field{Kind: "list", MaxItems: maxLots, MaxBytes: worstList(lot, maxLots), Element: lot}
}

// rowElement is the transcript row: the Phase 4A fields, the scalar
// arguments of both tools (sku, memo) and the scalar result field (stock).
func rowElement() schema.Record {
	return schema.Record{
		"turn":  {Kind: "int"},
		"kind":  {Kind: "string", MaxBytes: 16, Enum: []string{"proposal", "result"}},
		"tool":  text(16),
		"text":  text(128),
		"sku":   text(16),
		"memo":  text(64),
		"stock": {Kind: "int"},
	}
}

func transcriptBounded(bytes int) schema.Field {
	return schema.Field{Kind: "list", MaxItems: 2 * turns, MaxBytes: bytes, Element: rowElement()}
}

// historyElement is a lot tagged with the turn of the result that returned it.
func historyElement() schema.Record {
	e := schema.Record{"turn": {Kind: "int"}}
	for k, v := range lot {
		e[k] = v
	}
	return e
}

func historyField(bytes int) schema.Field {
	return schema.Field{Kind: "list", MaxItems: turns * maxLots, MaxBytes: bytes, Element: historyElement()}
}

// variant selects the construction.
type variant struct {
	// reset sets every result variable to its typed default at the start of
	// each turn. Without it a row carries whatever the last call bound.
	reset bool
	// shared copies "lots" into the history after the dispatch chain, for
	// whichever tool ran. Otherwise the copy sits in the inventory branch.
	shared          bool
	transcriptBytes int // 0 means the sizing rule
	historyBytes    int // 0 means the sizing rule
}

var (
	naive = variant{shared: true}
	fixed = variant{reset: true}
)

func agent(t *testing.T, v variant) author.Artifact {
	t.Helper()
	if v.transcriptBytes == 0 {
		v.transcriptBytes = worstList(rowElement(), 2*turns)
	}
	if v.historyBytes == 0 {
		v.historyBytes = worstList(historyElement(), turns*maxLots)
	}
	transcript := transcriptBounded(v.transcriptBytes)
	history := historyField(v.historyBytes)
	row := func(kind string, body author.Expr) author.Step {
		return author.Append("transcript", map[string]author.Expr{
			"turn": author.Var("turn"), "kind": author.String(kind), "tool": author.Var("tool"), "text": body,
			"sku": author.Var("sku"), "memo": author.Var("memo"), "stock": author.Var("stock"),
		})
	}
	copyLots := author.ForEach(author.Var("lots"), map[string]string{"lot": "lot_lot", "qty": "lot_qty"},
		author.Append("result_lots", map[string]author.Expr{"turn": author.Var("turn"), "lot": author.Var("lot_lot"), "qty": author.Var("lot_qty")}))
	inventory := []author.Step{
		author.Request("call", "inventory", map[string]author.Expr{"sku": author.Var("sku")}, nil),
		author.Await("inventory", "call", map[string]string{"text": "result", "stock": "stock", "lots": "lots", "valid": "result_valid", "disposition": "result_disposition"}),
	}
	if !v.shared {
		inventory = append(inventory, copyLots)
	}
	note := []author.Step{
		author.Request("call", "note", map[string]author.Expr{"memo": author.Var("memo")}, nil),
		author.Await("note", "call", map[string]string{"text": "result", "valid": "result_valid", "disposition": "result_disposition"}),
	}
	var steps []author.Step
	if v.reset {
		steps = append(steps, author.Set("stock", author.Integer(0)), author.Set("lots", author.Value(schema.List())))
	}
	steps = append(steps,
		author.Request("proposal", "propose", map[string]author.Expr{"task": author.Var("task"), "transcript": author.Var("transcript"), "result_lots": author.Var("result_lots")}, nil),
		author.Await("propose", "proposal", map[string]string{"tool": "tool", "text": "draft", "sku": "sku", "memo": "memo", "valid": "proposal_valid", "disposition": "proposal_disposition"}),
		author.IfEqual(author.Var("proposal_valid"), author.Boolean(false), []author.Step{author.Failure()}, nil),
		row("proposal", author.Var("draft")),
		author.IfEqual(author.Var("tool"), author.String("finish"), []author.Step{author.Set("answer", author.Var("draft")), author.Success()}, nil),
		author.IfEqual(author.Var("tool"), author.String("inventory"), inventory,
			[]author.Step{author.IfEqual(author.Var("tool"), author.String("note"), note, []author.Step{author.Failure()})}),
	)
	if v.shared {
		steps = append(steps, copyLots)
	}
	steps = append(steps,
		author.IfEqual(author.Var("result_valid"), author.Boolean(false), []author.Step{author.Set("result", author.Var("result_disposition"))}, nil),
		row("result", author.Var("result")),
		author.Add("turn", author.Var("turn"), author.Integer(1)),
	)
	d := author.Definition{
		Name:    "structured-results",
		Inputs:  schema.Record{"task": text(128)},
		Outputs: schema.Record{"answer": text(128), "transcript": transcript, "result_lots": history},
		// "lots" is declared as a collection so that it has a type before the
		// first inventory result binds it, and so the reset can assign an
		// empty list to it.
		Collections: map[string]schema.Field{"transcript": transcript, "result_lots": history, "lots": lotsField()},
		Values:      map[string]schema.Value{"turn": schema.Int(0), "stock": schema.Int(0)},
		Effects: map[string]author.Effect{
			"propose": {Capability: "model", Input: schema.Record{"task": text(128), "transcript": transcript, "result_lots": history}, Output: schema.Record{
				"tool": {Kind: "string", MaxBytes: 16, Enum: []string{"finish", "inventory", "note"}}, "text": text(128), "sku": text(16), "memo": text(64)}},
			"inventory": {Capability: "stock", Input: schema.Record{"sku": text(16)}, Output: schema.Record{"text": text(128), "stock": {Kind: "int"}, "lots": lotsField()}},
			"note":      {Capability: "stock", Input: schema.Record{"memo": text(64)}, Output: schema.Record{"text": text(128)}},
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

type proposal struct{ tool, text, sku, memo string }

func rows(v schema.Value) []map[string]schema.Value { r, _ := v.Records(); return r }

// model answers turn n (proposal rows so far) with script[n].
type model struct {
	c      *counter
	script []proposal
}

func (m model) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/model/v1", MaxResponseBytes: 1 << 16}, nil
}
func (m model) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	m.c.hit("model", p.Request.Payload)
	turn := (len(rows(p.Request.Payload["transcript"])) + 1) / 2
	s := m.script[min(turn, len(m.script)-1)]
	return effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "validated", Payload: map[string]schema.Value{
		"tool": schema.Text(s.tool), "text": schema.Text(s.text), "sku": schema.Text(s.sku), "memo": schema.Text(s.memo)}}
}

func lots(pairs ...any) schema.Value {
	var out []map[string]schema.Value
	for i := 0; i < len(pairs); i += 2 {
		var qty int64
		switch n := pairs[i+1].(type) {
		case int:
			qty = int64(n)
		case int64:
			qty = n
		}
		out = append(out, map[string]schema.Value{"lot": schema.Text(pairs[i].(string)), "qty": schema.Int(qty)})
	}
	return schema.List(out...)
}

// shop serves inventory and note. Inventory answers by SKU: a stocked SKU
// returns stock and lots; "many" returns one lot over MaxItems; "<<<..."
// returns the worst-case encoding; anything else is the known "no_such_sku".
type shop struct{ c *counter }

func (s shop) Prepare(r effects.Request) (effects.Prepared, error) {
	if err := r.Input.Record.Validate(r.Payload); err != nil {
		return effects.Prepared{}, err
	}
	return effects.Prepared{Request: effects.Copy(r), Protocol: "test/shop/v1", MaxResponseBytes: 1 << 16}, nil
}

var worstLot = strings.Repeat("<", 8)

func (s shop) Execute(_ context.Context, p effects.Prepared) effects.Candidate {
	r := p.Request
	s.c.hit(r.Effect, r.Payload)
	c := effects.Candidate{ID: r.ID, Key: r.Key, Disposition: "validated"}
	if r.Effect == "note" {
		c.Payload = map[string]schema.Value{"text": schema.Text("noted")}
		return c
	}
	switch sku := r.Payload["sku"].Text; sku {
	case "teapot":
		c.Payload = map[string]schema.Value{"text": schema.Text("2 lots"), "stock": schema.Int(7), "lots": lots("A1", 4, "B2", 3)}
	case "mug":
		c.Payload = map[string]schema.Value{"text": schema.Text("1 lot"), "stock": schema.Int(5), "lots": lots("C3", 5)}
	case "many":
		c.Payload = map[string]schema.Value{"text": schema.Text("3 lots"), "stock": schema.Int(9), "lots": lots("D1", 3, "D2", 3, "D3", 3)}
	case strings.Repeat("<", 16):
		c.Payload = map[string]schema.Value{"text": schema.Text(strings.Repeat("<", 128)), "stock": schema.Int(math.MinInt64), "lots": lots(worstLot, math.MinInt64, worstLot, math.MinInt64)}
	default:
		c.Disposition = "no_such_sku"
	}
	return c
}

type fixture struct {
	t     *testing.T
	path  string
	calls *counter
}

func create(t *testing.T, v variant) fixture {
	t.Helper()
	p, err := author.Application{"agent": {Artifact: agent(t, v), Inputs: map[string]schema.Value{"task": schema.Text("check stock")}}}.Provision()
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

func (f fixture) run(script []proposal, maxSteps, maxDispatch int) (runtime.RunReport, error) {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	defer s.Close()
	return s.Run(context.Background(), runtime.RunOptions{MaxSteps: maxSteps, MaxDispatch: maxDispatch, Adapters: map[string]effects.Adapter{
		"model": model{c: f.calls, script: script}, "stock": shop{c: f.calls}}})
}

func (f fixture) try(script []proposal) error {
	_, err := f.run(script, 1000, 50)
	return err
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

// resultRows returns the transcript's result rows.
func resultRows(transcript schema.Value) []map[string]schema.Value {
	var out []map[string]schema.Value
	for _, r := range rows(transcript) {
		if r["kind"].Text == "result" {
			out = append(out, r)
		}
	}
	return out
}

var inventoryThenNote = []proposal{
	{tool: "inventory", sku: "teapot"},
	{tool: "note", memo: "teapots checked"},
	{tool: "finish", text: "7 teapots."},
}

// M1: a structured result reaches the model. The next request carries the
// result row with stock and the lots, tagged with the turn. Replay agrees and
// dispatches nothing.
func TestStructuredResultReachesModel(t *testing.T) {
	f := create(t, fixed)
	if err := f.try(inventoryThenNote); err != nil {
		t.Fatal(err)
	}
	run, rep := f.final()
	if run.Projection.Status != "succeeded" || f.calls.n("inventory") != 1 || f.calls.n("note") != 1 || f.calls.n("model") != 3 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	second := f.calls.seen["model"][1]
	res := resultRows(second["transcript"])
	hist := rows(second["result_lots"])
	if len(res) != 1 || res[0]["stock"].Number != 7 || res[0]["text"].Text != "2 lots" {
		t.Fatalf("result row seen by the model: %v", res)
	}
	want := []map[string]schema.Value{
		{"turn": schema.Int(0), "lot": schema.Text("A1"), "qty": schema.Int(4)},
		{"turn": schema.Int(0), "lot": schema.Text("B2"), "qty": schema.Int(3)},
	}
	if !reflect.DeepEqual(hist, want) {
		t.Fatalf("lots seen by the model: %v", hist)
	}
	before := f.calls.n("model") + f.calls.n("inventory") + f.calls.n("note")
	if _, err := runtime.Replay(context.Background(), f.path, runtime.DefaultLimits()); err != nil || f.calls.n("model")+f.calls.n("inventory")+f.calls.n("note") != before {
		t.Fatal("replay failed or dispatched", err)
	}
	f.log("structured-result", map[string]any{"intents": rep.IntentCount, "history": rep.HistoryCount, "lots": len(hist)})
}

// M2 (attack): the naive construction shares one row shape and one list copy
// between tools and does not reset them. The note call in turn 1 returns only
// text, yet its result row shows the inventory's stock, and the inventory's
// lots are appended again under turn 1. Nothing is sent twice, but the model
// is shown result data that no call in that turn produced.
func TestNaiveConstructionShowsStaleResults(t *testing.T) {
	f := create(t, naive)
	if err := f.try(inventoryThenNote); err != nil {
		t.Fatal(err)
	}
	run, _ := f.final()
	res := resultRows(run.Projection.Data["transcript"])
	hist := rows(run.Projection.Data["result_lots"])
	f.log("naive", map[string]any{"status": run.Projection.Status, "note_row_stock": res[1]["stock"].Number, "lots_rows": len(hist), "inventory_calls": f.calls.n("inventory")})
	if run.Projection.Status != "succeeded" || f.calls.n("inventory") != 1 || f.calls.n("note") != 1 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	if res[1]["tool"].Text != "note" || res[1]["stock"].Number != 7 {
		t.Fatalf("expected the stale stock on the note row: %v", res[1])
	}
	if len(hist) != 4 || hist[2]["turn"].Number != 1 || hist[2]["lot"].Text != "A1" {
		t.Fatalf("expected the lots re-appended under turn 1: %v", hist)
	}
	// The same proposal row of turn 1 also carries the stale stock.
	if p := rows(run.Projection.Data["transcript"])[2]; p["kind"].Text != "proposal" || p["stock"].Number != 7 {
		t.Fatalf("proposal row %v", p)
	}
}

// M3: with the reset and the per-branch copy, the note turn shows typed
// defaults and adds no lots.
func TestResetKeepsResultsToTheirTurn(t *testing.T) {
	f := create(t, fixed)
	if err := f.try(inventoryThenNote); err != nil {
		t.Fatal(err)
	}
	run, _ := f.final()
	all := rows(run.Projection.Data["transcript"])
	hist := rows(run.Projection.Data["result_lots"])
	for i, r := range all {
		wantStock := int64(0)
		if r["kind"].Text == "result" && r["tool"].Text == "inventory" {
			wantStock = 7
		}
		if r["stock"].Number != wantStock {
			t.Fatalf("row %d %v: stock %d want %d", i, r["tool"].Text, r["stock"].Number, wantStock)
		}
	}
	if len(hist) != 2 {
		t.Fatalf("lots %v", hist)
	}
	f.log("reset", map[string]any{"rows": len(all), "lots": len(hist)})
}

// M4: an invalid result (a known outcome, or a list over MaxItems that the
// runtime refuses as schema_invalid) binds typed defaults. Its row carries
// the disposition and stock 0, no lot is copied, the loop continues, and the
// tool is not called again.
func TestInvalidResultsCarryDefaults(t *testing.T) {
	f := create(t, fixed)
	script := []proposal{{tool: "inventory", sku: "many"}, {tool: "inventory", sku: "kettle"}, {tool: "finish", text: "none"}}
	if err := f.try(script); err != nil {
		t.Fatal(err)
	}
	run, _ := f.final()
	res := resultRows(run.Projection.Data["transcript"])
	hist := rows(run.Projection.Data["result_lots"])
	f.log("invalid", map[string]any{"status": run.Projection.Status, "dispositions": []string{res[0]["text"].Text, res[1]["text"].Text}, "lots": len(hist), "calls": f.calls.calls})
	if run.Projection.Status != "succeeded" || f.calls.n("inventory") != 2 || len(hist) != 0 {
		t.Fatalf("status=%s calls=%v lots=%v", run.Projection.Status, f.calls.calls, hist)
	}
	if res[0]["text"].Text != "schema_invalid" || res[0]["stock"].Number != 0 || res[1]["text"].Text != "no_such_sku" || res[1]["stock"].Number != 0 {
		t.Fatalf("result rows %v", res)
	}
}

// M5: an owner that stops after every committed step (MaxSteps 1, a fresh
// owner each time) reaches the same transcript and lots as an uninterrupted
// run, and each tool is called once per turn.
func TestStopAfterEveryStep(t *testing.T) {
	whole := create(t, fixed)
	if err := whole.try(inventoryThenNote); err != nil {
		t.Fatal(err)
	}
	want, _ := whole.final()

	f := create(t, fixed)
	owners := 0
	for ; owners < 500; owners++ {
		rep, err := f.run(inventoryThenNote, 1, 1)
		if errors.Is(err, runtime.ErrLimit) {
			continue // the owner stopped at its step budget, as intended
		}
		if err != nil {
			t.Fatalf("owner %d: %v", owners, err)
		}
		if len(rep.OpenRuns) == 0 {
			break
		}
	}
	got, _ := f.final()
	if got.Projection.Status != "succeeded" || f.calls.n("inventory") != 1 || f.calls.n("note") != 1 || f.calls.n("model") != 3 {
		t.Fatalf("status=%s calls=%v after %d owners", got.Projection.Status, f.calls.calls, owners)
	}
	for _, name := range []string{"transcript", "result_lots", "answer"} {
		if !got.Projection.Data[name].Equal(want.Projection.Data[name]) {
			t.Fatalf("%s differs after restarts", name)
		}
	}
	f.log("stop-every-step", map[string]any{"owners": owners + 1, "calls": f.calls.calls})
}

// worstRow is the largest encoding the list byte bound can charge for one row
// of element (Phase 4L's sizing rule).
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

func worstList(element schema.Record, n int) int { return 2 + n*worstRow(element) + n - 1 }

// M6: sized by the rule, with the result field in the row element, the
// transcript and the result history take adversarial results without
// overflow: every string at its bound in escaped characters, every int at
// MinInt64, every list at MaxItems. The run ends by the loop's turn rule.
func TestWorstCaseResultsFit(t *testing.T) {
	f := create(t, fixed)
	worst := strings.Repeat("<", 16)
	script := []proposal{
		{tool: "inventory", sku: worst, text: strings.Repeat("<", 128)},
		{tool: "inventory", sku: worst, text: strings.Repeat("<", 128)},
		{tool: "inventory", sku: worst, text: strings.Repeat("<", 128)},
	}
	err := f.try(script)
	run, _ := f.final()
	hist := rows(run.Projection.Data["result_lots"])
	f.log("worst-case", map[string]any{"status": run.Projection.Status, "run_error": errString(err), "lots": len(hist),
		"transcript_bound": worstList(rowElement(), 2*turns), "history_bound": worstList(historyElement(), turns*maxLots)})
	if err != nil || run.Projection.Status != "failed" || len(hist) != turns*maxLots || f.calls.n("inventory") != turns {
		t.Fatalf("err=%v status=%s lots=%d calls=%v", err, run.Projection.Status, len(hist), f.calls.calls)
	}
}

// M7 (attack): the result history sized for the visible text instead of the
// rule strands the loop the way Phase 4L S5 does: the append is a runner
// error, the run stays open, and the committed call is not sent again.
func TestUndersizedResultHistoryStrands(t *testing.T) {
	f := create(t, variant{reset: true, historyBytes: 200})
	worst := strings.Repeat("<", 16)
	script := []proposal{{tool: "inventory", sku: worst}, {tool: "inventory", sku: worst}, {tool: "finish"}}
	err := f.try(script)
	again := f.try(script)
	run, _ := f.final()
	f.log("strand", map[string]any{"run_error": errString(err), "again": errString(again), "status": run.Projection.Status, "calls": f.calls.calls})
	if err == nil || again == nil || run.Projection.Status != "open" || f.calls.n("inventory") != 1 {
		t.Fatalf("err=%v again=%v status=%s calls=%v", err, again, run.Projection.Status, f.calls.calls)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
