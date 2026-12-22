package programevolution_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/internal/executor"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

// Counterexamples found by the agent review of 06-proofs.md (§7 there) and
// retained. Each runs both versions as ordinary runs with the same past,
// because the executor has no transition.

type steps = []author.Step

func port(peer string) author.Port {
	return author.Port{Peer: peer, Obligation: "talk", Send: str(200), Receive: str(200)}
}

func sendTo(p string, e author.Expr) author.Step {
	return author.Send(p, map[string]author.Expr{"v": e})
}

func art(t *testing.T, d author.Definition) author.Instance {
	t.Helper()
	a, err := author.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	return author.Instance{Artifact: a}
}

func openStore(t *testing.T, app author.Application, l runtime.Limits) *runtime.Store {
	t.Helper()
	pv, err := app.Provision()
	if err != nil {
		t.Fatal(err)
	}
	st, err := runtime.Create(t.Context(), filepath.Join(t.TempDir(), "s.db"), pv, l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func snap(t *testing.T, st *runtime.Store, n string) executor.RunState {
	t.Helper()
	r, err := st.Snapshot(t.Context(), executor.RunID{Subject: n, Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func runStore(t *testing.T, st *runtime.Store) {
	t.Helper()
	if _, err := st.Run(t.Context(), runtime.RunOptions{MaxSteps: 100, MaxDispatch: 10, MaxInFlight: 1, ExternalTimeout: time.Second}); err != nil {
		t.Fatal(err)
	}
}

// expect compares an outcome with the retained one.
func expect(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", name, got, want)
	}
}

// A: source blocks at its own non-slice await; destination does not.
func TestSourceCanStopFirst(t *testing.T) {
	src := compile(t, author.Receive("q", nil), author.Request("h", "e", nil, nil), author.Await("e", "h", nil), send(author.String("reply")), author.Success())
	dst := compile(t, author.Receive("q", nil), send(author.String("reply")), author.Success())
	s, h := record(t, src, 1, message("go"))
	d := mustState(t, dst, h, rules{true, true})
	// continue each with e never answered
	run := func(p executor.Program, s executor.Projection) (out []string) {
		for seq := int64(2); s.Status == "open" && p.Code[s.PC].Op != "receive"; seq++ {
			r, err := executor.Reduce(p, s, nil, self, seq, executor.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range r.Intents {
				out = append(out, i.Kind)
			}
			s = r.Projection
		}
		return append(out, s.Status)
	}
	expect(t, "source", strings.Join(run(src, s), " "), "adapter open")
	expect(t, "destination", strings.Join(run(dst, d), " "), "message succeeded")
}

// B: verdict on q's second message.
func TestVerdictDependsOnOpenStatus(t *testing.T) {
	for name, tail := range map[string]steps{"P": {author.Success()}, "P'": {author.Request("h", "e", nil, nil), author.Await("e", "h", nil), author.Success()}} {
		da := author.Definition{Effects: map[string]author.Effect{"e": {Capability: "cap", Input: schema.Record{}, Output: str(40)}}, Ports: map[string]author.Port{"q": port("q")}, Steps: append(steps{author.Receive("q", nil)}, tail...)}
		dq := author.Definition{Ports: map[string]author.Port{"a": port("a")}, Steps: steps{sendTo("a", author.String("1")), sendTo("a", author.String("2")), author.Success()}}
		st := openStore(t, author.Application{"a": art(t, da), "q": art(t, dq)}, runtime.DefaultLimits())
		step := func(n, obs string) {
			if _, err := st.Commit(t.Context(), snap(t, st, n).Authority(), obs); err != nil {
				t.Fatal(err)
			}
		}
		step("q", "")
		step("q", "")
		r, err := st.DeliverMessage(t.Context(), `["q",1,1,0]`, "t1")
		if err != nil {
			t.Fatal(err)
		}
		step("a", r.ObservationID)
		step("a", "")
		r, err = st.DeliverMessage(t.Context(), `["q",1,2,0]`, "t2")
		if err != nil {
			t.Fatal(err)
		}
		expect(t, name, r.Reason, map[string]string{"P": "target_closed", "P'": "accepted"}[name])
	}
}

// C: receive skipped because of a non-slice variable's size.
func TestSizeLimitChangesSelection(t *testing.T) {
	for name, pre := range map[string]steps{"P": {}, "P'": {author.Set("pad", author.String(strings.Repeat("p", 200)))}} {
		da := author.Definition{Ports: map[string]author.Port{"q": port("q"), "host": {Peer: "local", Local: true, Obligation: "work", Receive: str(200)}},
			Steps: append(append(steps{}, pre...), author.Receive("host", map[string]string{"v": "v"}), sendTo("q", author.Var("v")), author.Success())}
		dq := author.Definition{Ports: map[string]author.Port{"a": port("a")}, Steps: steps{author.Receive("a", map[string]string{"v": "got"}), author.Success()}}
		l := runtime.DefaultLimits()
		l.MaxDataBytes = 480
		st := openStore(t, author.Application{"a": art(t, da), "q": art(t, dq)}, l)
		for id, v := range map[string]string{"1": strings.Repeat("L", 150), "2": "small"} {
			r, err := st.AdmitInput(t.Context(), runtime.Input{TransportID: id, LogicalID: id, Target: "a", Obligation: "work", Payload: map[string]schema.Value{"v": schema.Text(v)}})
			if err != nil || !r.Accepted {
				t.Fatal(r, err)
			}
		}
		runStore(t, st)
		expect(t, name, snap(t, st, "q").Projection.Data["got"].Text, map[string]string{"P": strings.Repeat("L", 150), "P'": "small"}[name])
	}
}

// D: peer's selection order depends on the sender's local step count.
func TestSelectionOrderDependsOnStepCount(t *testing.T) {
	for _, k := range []int{0, 8} {
		da := author.Definition{Ports: map[string]author.Port{"q": port("q")}, Steps: steps{author.Repeat(k, author.Set("x", author.Integer(1))), sendTo("q", author.String("m1")), sendTo("q", author.String("m2")), author.Receive("q", nil), author.Success()}}
		dq := author.Definition{Ports: map[string]author.Port{"a": port("a")}, Steps: steps{author.Receive("a", map[string]string{"v": "first"}), author.Receive("a", nil), sendTo("a", author.String("z")), author.Success()}}
		st := openStore(t, author.Application{"a": art(t, da), "q": art(t, dq)}, runtime.DefaultLimits())
		for i := 0; i < k+2; i++ {
			r := snap(t, st, "a")
			if _, err := st.Commit(t.Context(), r.Authority(), ""); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 2; i++ {
			id := `["a",1,` + string([]string{"1", "2", "9", "10"}[i-1+k/4]) + `,0]`
			if r, err := st.DeliverMessage(t.Context(), id, id); err != nil || !r.Accepted {
				t.Fatal(id, r, err)
			}
		}
		runStore(t, st)
		expect(t, "first consumed", snap(t, st, "q").Projection.Data["first"].Text, map[int]string{0: "m1", 8: "m2"}[k])
	}
}

// E: per-peer projections equal, cross-peer order swapped.
func TestPerPeerProjectionsForgetOrder(t *testing.T) {
	x, y := sendTo("q2", author.String("r")), author.Receive("q1", nil)
	for name, body := range map[string]steps{"P": {x, y, author.Success()}, "P'": {y, x, author.Success()}} {
		app := author.Application{
			"a":  art(t, author.Definition{Ports: map[string]author.Port{"q1": port("q1"), "q2": port("q2")}, Steps: body}),
			"q2": art(t, author.Definition{Ports: map[string]author.Port{"a": port("a"), "q1": port("q1")}, Steps: steps{author.Receive("a", nil), sendTo("q1", author.String("k")), author.Success()}}),
			"q1": art(t, author.Definition{Ports: map[string]author.Port{"a": port("a"), "q2": port("q2")}, Steps: steps{author.Receive("q2", nil), sendTo("a", author.String("k")), author.Success()}}),
		}
		st := openStore(t, app, runtime.DefaultLimits())
		runStore(t, st)
		for _, n := range []string{"a", "q1", "q2"} {
			expect(t, name+" "+n, snap(t, st, n).Projection.Status, map[string]string{"P": "succeeded", "P'": "open"}[name])
		}
	}
}

// F: loop binding does not write on the exhausted exit.
func TestExhaustedLoopKeepsOldBinding(t *testing.T) {
	for _, v := range []string{"a", "b"} {
		row := schema.Field{Kind: "list", MaxItems: 4, MaxBytes: 1000, Element: schema.Record{"f": {Kind: "string", MaxBytes: 40}}}
		in := art(t, author.Definition{Inputs: schema.Record{"xs": row}, Ports: map[string]author.Port{"q": port("q")}, Steps: steps{author.Set("v", author.String(v)), author.ForEach(author.Var("xs"), map[string]string{"f": "v"}), sendTo("q", author.Var("v")), author.Success()}})
		in.Inputs = map[string]schema.Value{"xs": schema.List()}
		st := openStore(t, author.Application{"a": in, "q": art(t, author.Definition{Ports: map[string]author.Port{"a": port("a")}, Steps: steps{author.Receive("a", map[string]string{"v": "got"}), author.Success()}})}, runtime.DefaultLimits())
		runStore(t, st)
		expect(t, "sent", snap(t, st, "q").Projection.Data["got"].Text, v)
	}
}
