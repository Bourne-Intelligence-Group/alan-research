package toolchoice_test

// Runtime witnesses for the Phase 4E release (docs/foundational/phase4e).
// The model rows M4-M8 refer to research/unknowncontinuation; these tests
// check the same designs on the research executor through the public
// runtime API, on store format 120.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

func releasable(p *runtime.Provision) { p.UnknownRelease = true }

// seqTool answers its n-th call with dispositions[n], then "validated".
type seqTool struct {
	name         string
	c            *counter
	mu           *sync.Mutex
	n            *int
	dispositions []string
}

func newSeqTool(name string, c *counter, dispositions ...string) seqTool {
	return seqTool{name: name, c: c, mu: &sync.Mutex{}, n: new(int), dispositions: dispositions}
}
func (a seqTool) Prepare(r effects.Request) (effects.Prepared, error) {
	return tool{name: a.name}.Prepare(r)
}
func (a seqTool) Execute(ctx context.Context, p effects.Prepared) effects.Candidate {
	a.mu.Lock()
	d := "validated"
	if *a.n < len(a.dispositions) {
		d = a.dispositions[*a.n]
	}
	*a.n++
	a.mu.Unlock()
	return tool{name: a.name, c: a.c, disposition: d}.Execute(ctx, p)
}

func (f fixture) adapters(script []proposal, search effects.Adapter) map[string]effects.Adapter {
	a := f.all(script, "")
	a["corpus"] = search
	return a
}

func (f fixture) open() *runtime.Store {
	f.t.Helper()
	s, err := runtime.Open(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

// unresolved returns the gated operations that have no retained result.
func (f fixture) unresolved() []string {
	f.t.Helper()
	in, err := runtime.Inspect(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		f.t.Fatalf("inspect: %v", err)
	}
	done := map[string]bool{}
	for _, r := range in.Tables["adapter_results"] {
		done[r["intent_id"].(string)] = true
	}
	var out []string
	for _, g := range in.Tables["dispatch_gates"] {
		if id := g["intent_id"].(string); !done[id] {
			out = append(out, id)
		}
	}
	return out
}

// release opens a new owner, reads the basis of the single unresolved
// operation and releases it.
func (f fixture) release(reason string) runtime.UnknownRelease {
	f.t.Helper()
	ops := f.unresolved()
	if len(ops) != 1 {
		f.t.Fatalf("unresolved=%v", ops)
	}
	s := f.open()
	defer s.Close()
	basis, err := s.UnknownBasis(context.Background(), ops[0])
	if err != nil {
		f.t.Fatal(err)
	}
	r, err := s.ReleaseUnknown(context.Background(), basis, reason)
	if err != nil {
		f.t.Fatalf("release: %v", err)
	}
	return r
}

func (f fixture) searches() []string {
	var out []string
	for _, p := range f.calls.seen {
		if q, ok := p["query"]; ok && len(p) == 1 {
			out = append(out, q.Text)
		}
	}
	return out
}

func lastTranscript(t *testing.T, c *counter) []map[string]schema.Value {
	t.Helper()
	rows, err := c.seen[len(c.seen)-1]["transcript"].Records()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// M7 (selected design): after an unknown search, a later owner releases the
// await. The model sees released_unknown on its next turn and the loop
// finishes. The search is sent once. Replay and inspection accept the store.
func TestReleaseLetsLoopFinish(t *testing.T) {
	f := create(t, true, releasable)
	script := []proposal{{tool: "search", query: "opening date"}, {tool: "finish", text: "could not confirm the date"}}
	search := newSeqTool("search", f.calls, "unknown")
	f.run(f.adapters(script, search))
	if run, _ := f.final(); run.Projection.Status != "open" {
		t.Fatalf("status before release=%s", run.Projection.Status)
	}
	r := f.release("operator checked the search service log; outcome unknown")
	f.run(f.adapters(script, search))
	run, rep := f.final()
	seen := lastTranscript(t, f.calls)
	if run.Projection.Status != "succeeded" || f.calls.n("search") != 1 || f.calls.n("model") != 2 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	if len(seen) != 2 || seen[1]["text"].Text != "released_unknown" {
		t.Fatalf("model did not see the release: %+v", seen)
	}
	if r.Epoch <= r.Basis.GateEpoch {
		t.Fatalf("release epoch %d not after gate epoch %d", r.Epoch, r.Basis.GateEpoch)
	}
	in, err := runtime.Inspect(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Releases) != 1 || !in.Releases[0].Consumed || in.Releases[0].LateResult {
		t.Fatalf("inspection releases=%+v", in.Releases)
	}
	if v := in.Tables["metadata"][0]["schema_version"]; v != int64(120) {
		t.Fatalf("schema_version=%v", v)
	}
	f.log("release-finish", map[string]any{"release": r, "calls": f.calls.calls, "history": rep.HistoryCount})
}

// M8: the fence. After the release the model proposes the identical search.
// The runtime refuses it as unresolved_duplicate before any send, and the
// model sees that. A rephrased search is not refused: the fence is not
// business deduplication.
func TestReleaseFencesIdenticalCall(t *testing.T) {
	f := create(t, true, releasable)
	script := []proposal{
		{tool: "search", query: "opening date"},
		{tool: "search", query: "opening date"},
		{tool: "search", query: "date it opens"},
		{tool: "finish", text: "opens 2027-01-04"},
	}
	search := newSeqTool("search", f.calls, "unknown")
	f.run(f.adapters(script, search))
	f.release("operator accepts the first search as unknown")
	f.run(f.adapters(script, search))
	run, _ := f.final()
	seen := lastTranscript(t, f.calls)
	queries := f.searches()
	if run.Projection.Status != "succeeded" || f.calls.n("search") != 2 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
	if len(queries) != 2 || queries[0] != "opening date" || queries[1] != "date it opens" {
		t.Fatalf("queries sent=%q", queries)
	}
	if len(seen) != 6 || seen[1]["text"].Text != "released_unknown" || seen[3]["text"].Text != "unresolved_duplicate" || seen[5]["text"].Text != "search ok" {
		t.Fatalf("transcript=%+v", seen)
	}
	f.log("fence", map[string]any{"queries": queries, "calls": f.calls.calls})
}

// M4: the gate is not the send. While the gating owner is still sending, it
// cannot release the call, and neither can it after the transport ends: only
// a later owner epoch can.
func TestReleaseRefusedToGatingOwner(t *testing.T) {
	f := create(t, true, releasable)
	entered, proceed := make(chan struct{}), make(chan struct{})
	blocking := blockingTool{entered: entered, proceed: proceed, inner: newSeqTool("search", f.calls, "unknown")}
	s := f.open()
	done := make(chan error, 1)
	go func() {
		_, err := s.Run(context.Background(), runtime.RunOptions{MaxSteps: 500, MaxDispatch: 50, Adapters: f.adapters(happy, blocking)})
		done <- err
	}()
	<-entered
	basis := onlyBasis(t, s)
	_, inFlight := s.ReleaseUnknown(context.Background(), basis, "too early")
	close(proceed)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, ended := s.ReleaseUnknown(context.Background(), basis, "still the same owner")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{inFlight, ended} {
		if !errors.Is(err, runtime.ErrReleaseRefused) || !strings.Contains(err.Error(), "gate_owner_current") {
			t.Fatalf("gating owner released: %v", err)
		}
	}
	r := f.release("later owner")
	if r.Basis != basis {
		t.Fatalf("basis changed: %+v vs %+v", r.Basis, basis)
	}
	f.log("gating-owner", map[string]any{"in_flight": inFlight.Error(), "after_transport": ended.Error()})
}

type blockingTool struct {
	entered, proceed chan struct{}
	inner            effects.Adapter
}

func (b blockingTool) Prepare(r effects.Request) (effects.Prepared, error) { return b.inner.Prepare(r) }
func (b blockingTool) Execute(ctx context.Context, p effects.Prepared) effects.Candidate {
	close(b.entered)
	<-b.proceed
	return b.inner.Execute(ctx, p)
}

func onlyBasis(t *testing.T, s *runtime.Store) runtime.ReleaseBasis {
	t.Helper()
	bases, err := s.UnknownBases(context.Background())
	if err != nil || len(bases) != 1 {
		t.Fatalf("unresolved bases=%+v err=%v", bases, err)
	}
	return bases[0]
}

// M5: a release before the gate exists is refused. Here the search intent is
// committed but the owner stops before gating it (its adapter is missing).
func TestReleaseRefusedBeforeGate(t *testing.T) {
	f := create(t, true, releasable)
	adapters := f.all(happy, "")
	delete(adapters, "corpus")
	if _, err := f.try(adapters); err == nil {
		t.Fatal("run without the corpus adapter succeeded")
	}
	in, err := runtime.Inspect(context.Background(), f.path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	var search string
	for _, row := range in.Tables["intents"] {
		if strings.Contains(row["descriptor"].(string), `"Obligation":"search"`) {
			search = row["id"].(string)
		}
	}
	if search == "" || len(in.Tables["dispatch_gates"]) != 1 {
		t.Fatalf("search intent=%q gates=%v", search, in.Tables["dispatch_gates"])
	}
	s := f.open()
	defer s.Close()
	if bases, err := s.UnknownBases(context.Background()); err != nil || len(bases) != 0 {
		t.Fatalf("ungated search listed: %+v %v", bases, err)
	}
	guess := runtime.ReleaseBasis{Run: runtime.RunID{Subject: "agent", Generation: 1}, Operation: search, GateEpoch: 1}
	_, refused := s.ReleaseUnknown(context.Background(), guess, "before the gate")
	if !errors.Is(refused, runtime.ErrReleaseRefused) || !strings.Contains(refused.Error(), "not_gated") {
		t.Fatalf("release before gate: %v", refused)
	}
	f.log("before-gate", map[string]any{"refused": refused.Error()})
}

// R2: a basis that no longer matches is stale, and a repeated identical
// release returns the original decision.
func TestReleaseBasisIsRecheckedAndIdempotent(t *testing.T) {
	f := create(t, true, releasable)
	f.run(f.adapters(happy, newSeqTool("search", f.calls, "unknown")))
	s := f.open()
	defer s.Close()
	basis := onlyBasis(t, s)
	wrong := basis
	wrong.GateEpoch++
	if _, err := s.ReleaseUnknown(context.Background(), wrong, "wrong epoch"); !errors.Is(err, runtime.ErrStale) {
		t.Fatalf("wrong gate epoch: %v", err)
	}
	wrong = basis
	wrong.PreparedDigest = "0"
	if _, err := s.ReleaseUnknown(context.Background(), wrong, "wrong digest"); !errors.Is(err, runtime.ErrStale) {
		t.Fatalf("wrong digest: %v", err)
	}
	first, err := s.ReleaseUnknown(context.Background(), basis, "reason")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.ReleaseUnknown(context.Background(), basis, "reason")
	if err != nil || again != first {
		t.Fatalf("repeat=%+v err=%v", again, err)
	}
	if _, err = s.ReleaseUnknown(context.Background(), basis, "another reason"); !errors.Is(err, runtime.ErrStale) {
		t.Fatalf("different reason: %v", err)
	}
}

// Crash after the release commits and before the run consumes it: the next
// owner consumes the release, and the search is never sent again.
func TestReleaseSurvivesRestartBeforeConsumption(t *testing.T) {
	f := create(t, true, releasable)
	script := []proposal{{tool: "search", query: "opening date"}, {tool: "finish", text: "unknown"}}
	f.run(f.adapters(script, newSeqTool("search", f.calls, "unknown")))
	f.release("released, then the host stopped")
	if run, _ := f.final(); run.Projection.Status != "open" {
		t.Fatal("release advanced the run by itself")
	}
	f.run(f.adapters(script, newSeqTool("search", f.calls)))
	run, _ := f.final()
	if run.Projection.Status != "succeeded" || f.calls.n("search") != 1 {
		t.Fatalf("status=%s calls=%v", run.Projection.Status, f.calls.calls)
	}
}

// A store created without the release line refuses releases.
func TestReleaseNeedsReleaseFormat(t *testing.T) {
	f := create(t, true, nil)
	f.run(f.all(happy, "unknown"))
	s := f.open()
	defer s.Close()
	if _, err := s.ReleaseUnknown(context.Background(), runtime.ReleaseBasis{}, "x"); !errors.Is(err, runtime.ErrVersion) {
		t.Fatalf("release on format 100: %v", err)
	}
}
