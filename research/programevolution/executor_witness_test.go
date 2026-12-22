package programevolution_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/internal/executor"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

// Witnesses for the proof attempt in docs/foundational/phase5a/06-proofs.md.
// They run compiled programs through the executor's own pure reducer. They
// live in an external test package because the bounded model itself must not
// import the executor. They change nothing in it: no transition exists there.

var self = executor.RunID{Subject: "a", Generation: 1}

func str(max int) schema.Record { return schema.Record{"v": {Kind: "string", MaxBytes: max}} }

func definition(max int, steps ...author.Step) author.Definition {
	return author.Definition{
		Effects: map[string]author.Effect{"e": {Capability: "cap", Input: schema.Record{}, Output: str(40)}},
		Ports: map[string]author.Port{
			"q":    {Peer: "q", Obligation: "talk", Send: str(200), Receive: str(200)},
			"host": {Peer: "local", Local: true, Obligation: "work", Receive: str(max)},
		},
		Steps: steps,
	}
}

func compile(t *testing.T, steps ...author.Step) executor.Program {
	t.Helper()
	a, err := author.Compile(definition(40, steps...))
	if err != nil {
		t.Fatal(err)
	}
	var p executor.Program
	if err := json.Unmarshal(a.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func start() executor.Projection {
	return executor.Projection{Status: "open", Data: map[string]executor.Value{}}
}

// event is one externally meaningful step of a recorded history.
type event struct {
	seq    int64
	obs    *executor.Observation
	intent *executor.Intent
}

// record runs p for n steps, taking the listed observations in order. An
// observation function sees the events so far, so a result can name its intent.
func record(t *testing.T, p executor.Program, n int, obs ...func([]event) executor.Observation) (executor.Projection, []event) {
	t.Helper()
	s := start()
	var h []event
	for seq := int64(1); seq <= int64(n); seq++ {
		var o *executor.Observation
		if p.Code[s.PC].Op == "receive" {
			v := obs[0](h)
			o, obs = &v, obs[1:]
		}
		r, err := executor.Reduce(p, s, o, self, seq, executor.DefaultLimits())
		if err != nil {
			t.Fatalf("source step %d: %v", seq, err)
		}
		if o != nil {
			h = append(h, event{seq: seq, obs: o})
		}
		for i := range r.Intents {
			h = append(h, event{seq: seq, intent: &r.Intents[i]})
		}
		s = r.Projection
	}
	return s, h
}

func message(v string) func([]event) executor.Observation {
	return func([]event) executor.Observation {
		return executor.Observation{ID: "m:" + v, Run: self, Kind: "message", Provenance: "ordinary-message", Source: "q", SourceGeneration: 1, Obligation: "talk", Payload: map[string]executor.Value{"v": executor.Text(v)}}
	}
}

func result(h []event) executor.Observation {
	for _, e := range h {
		if e.intent != nil && e.intent.Kind == "adapter" {
			v, err := schema.ResultRecord(str(40))
			if err != nil {
				panic(err)
			}
			payload := map[string]executor.Value{}
			for name, f := range v {
				switch f.Kind {
				case "bool":
					payload[name] = schema.Bool(true)
				default:
					payload[name] = executor.Text("completed")
				}
			}
			return executor.Observation{ID: "r", Run: self, Kind: "adapter", Provenance: "runtime-adapter", Source: "cap", SourceGeneration: 1, Obligation: "e", Operation: e.intent.ID, Payload: payload}
		}
	}
	panic("no adapter intent")
}

type rules struct {
	recordedSeq bool // §2.1: an emit is evaluated at its recorded sequence
	merged      bool // §2.2: observations and intents interleave as recorded
}

var errRefused = errors.New("derivation refused")

// derive re-executes p over the recorded events (04-production-design.md §2).
// Without rules it is the literal reading: the reducer numbers p's own steps,
// intents are compared on everything but the ID, and observations and intents
// are matched as two separate lists.
func derive(p executor.Program, h []event, ru rules) (executor.Projection, error) {
	s := start()
	var obs, intents []int
	for i, e := range h {
		if e.obs != nil {
			obs = append(obs, i)
		} else {
			intents = append(intents, i)
		}
	}
	next := 0
	for seq := int64(1); ; seq++ {
		in := p.Code[s.PC]
		if len(obs)+len(intents) == 0 && (in.Op == "receive" || in.Op == "emit") {
			return s, nil
		}
		var o *executor.Observation
		at, want := seq, -1
		switch in.Op {
		case "end":
			return s, errRefused
		case "receive":
			if len(obs) == 0 {
				return s, errRefused
			}
			want, obs = obs[0], obs[1:]
			o = h[want].obs
		case "emit":
			if len(intents) == 0 {
				return s, errRefused
			}
			want, intents = intents[0], intents[1:]
			if ru.recordedSeq {
				at = h[want].seq
			}
		}
		if want >= 0 {
			if ru.merged && want != next {
				return s, errRefused
			}
			next++
		}
		r, err := executor.Reduce(p, s, o, self, at, executor.DefaultLimits())
		if err != nil {
			return s, errRefused
		}
		for _, got := range r.Intents {
			rec := *h[want].intent
			if !ru.recordedSeq {
				got.ID, got.Sequence = rec.ID, rec.Sequence
			}
			if !reflect.DeepEqual(got, rec) {
				return s, errRefused
			}
		}
		s = r.Projection
	}
}

func send(v author.Expr) author.Step { return author.Send("q", map[string]author.Expr{"v": v}) }

// §2.1. An intent's ID contains the history sequence at which it was
// committed. A destination with one more local step before the request
// computes another ID, so the derived state awaits an operation that does not
// exist, and the recorded result is ineligible forever.
func TestDerivationMustUseRecordedSequence(t *testing.T) {
	src := compile(t, author.Request("h", "e", nil, nil), author.Await("e", "h", nil), author.Success())
	dst := compile(t, author.Set("x", author.Integer(1)), author.Request("h", "e", nil, nil), author.Await("e", "h", nil), author.Success())
	_, h := record(t, src, 1)
	res := result(h)
	if _, err := executor.Reduce(src, mustState(t, src, h, rules{true, true}), &res, self, 2, executor.DefaultLimits()); err != nil {
		t.Fatalf("source cannot receive its own result: %v", err)
	}
	literal := mustState(t, dst, h, rules{})
	if _, err := executor.Reduce(dst, literal, &res, self, 2, executor.DefaultLimits()); !errors.Is(err, executor.ErrIneligible) {
		t.Fatalf("literal derivation: want ineligible result, got %v", err)
	}
	fixed := mustState(t, dst, h, rules{recordedSeq: true, merged: true})
	if _, err := executor.Reduce(dst, fixed, &res, self, 2, executor.DefaultLimits()); err != nil {
		t.Fatalf("recorded sequence: %v", err)
	}
	if fixed.Data["h"].Text != h[0].intent.ID || literal.Data["h"].Text == h[0].intent.ID {
		t.Fatalf("handles: recorded %s literal %s fixed %s", h[0].intent.ID, literal.Data["h"].Text, fixed.Data["h"].Text)
	}
}

func mustState(t *testing.T, p executor.Program, h []event, ru rules) executor.Projection {
	t.Helper()
	s, err := derive(p, h, ru)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// §2.2. The run asked q and then received q's answer. A destination that
// receives the answer first and asks afterwards reproduces the same
// observations in order and the same intents in order, but no execution of it
// could have received an answer to a question it had not asked.
func TestDerivationMustKeepInterleaving(t *testing.T) {
	src := compile(t, send(author.String("ask")), author.Receive("q", nil), author.Receive("q", nil), author.Success())
	dst := compile(t, author.Receive("q", nil), send(author.String("ask")), author.Receive("q", nil), author.Success())
	_, h := record(t, src, 2, message("answer"))
	if _, err := derive(dst, h, rules{recordedSeq: true}); err != nil {
		t.Fatalf("two-list matching should accept: %v", err)
	}
	if _, err := derive(dst, h, rules{recordedSeq: true, merged: true}); !errors.Is(err, errRefused) {
		t.Fatalf("merged matching should refuse, got %v", err)
	}
}

// §2.3. The destination reproduces the whole past and then overwrites the
// variable that names the open intent. The derivation succeeds and the record
// is untouched, but no variable of the derived state names the intent, so the
// data half of carriage (C) fails. The peer-visible residuals are equal.
func TestDerivationDoesNotCarryHandles(t *testing.T) {
	src := compile(t, author.Request("h", "e", nil, nil), author.Receive("q", nil), author.Await("e", "h", nil), author.Success())
	dst := compile(t, author.Request("h", "e", nil, nil), author.Set("h", author.String("")), author.Receive("q", nil), author.Success())
	_, h := record(t, src, 1)
	s := mustState(t, dst, h, rules{recordedSeq: true, merged: true})
	for name, v := range s.Data {
		if v.Text == h[0].intent.ID {
			t.Fatalf("%s still names the intent", name)
		}
	}
}

// §3.2. The design lists no `end` among the peer-visible instructions, but a
// terminal notice carries the outcome.
func TestOutcomeIsNotInTheDesignSlice(t *testing.T) {
	src := compile(t, author.Receive("q", nil), author.Success())
	dst := compile(t, author.Receive("q", nil), author.Failure())
	for _, c := range []struct {
		p    executor.Program
		want string
	}{{src, "succeeded"}, {dst, "failed"}} {
		s, _ := record(t, c.p, 2, message("go"))
		if s.Status != c.want {
			t.Fatalf("outcome %q, want %q", s.Status, c.want)
		}
	}
}

// §3.2. A result is one observation and is consumed once. The destination
// awaits it twice. The first await binds nothing, so nothing flows from it to
// the send and the design's slice leaves it out, but it takes the result the
// second one needs. The compiler accepts the program.
func TestSecondAwaitIsStarved(t *testing.T) {
	bind := map[string]string{"v": "r"}
	src := compile(t, author.Request("h", "e", nil, nil), author.Await("e", "h", bind), send(author.Var("r")), author.Success())
	dst := compile(t, author.Request("h", "e", nil, nil), author.Await("e", "h", nil), author.Await("e", "h", bind), send(author.Var("r")), author.Success())
	if s, h := record(t, src, 3, result); len(h) != 3 || s.Status != "open" {
		t.Fatalf("source did not send: %+v", h)
	}
	s, h := record(t, dst, 2, result)
	in := dst.Code[s.PC]
	if in.Op != "receive" || in.Match.Kind != "adapter" || len(h) != 2 {
		t.Fatalf("destination should wait for a consumed result, at %+v", in)
	}
}

// §3.2. Admission reads every declared port of the program, including one
// whose receives are all in the past. Both residuals after the first input
// are the same, and the host's next input is accepted by one version and
// refused by the other.
func TestAdmissionDependsOnPastPorts(t *testing.T) {
	steps := []author.Step{author.Receive("host", nil), author.Receive("later", nil), author.Success()}
	want := map[int]string{40: "accepted", 4: "schema_invalid"}
	for max, reason := range want {
		d := definition(max, steps...)
		d.Ports["later"] = author.Port{Peer: "local", Local: true, Obligation: "later", Receive: str(40)}
		delete(d.Ports, "q") // the store requires a peer run for a message port
		a, err := author.Compile(d)
		if err != nil {
			t.Fatal(err)
		}
		pv, err := author.Application{"a": {Artifact: a}}.Provision()
		if err != nil {
			t.Fatal(err)
		}
		st, err := runtime.Create(t.Context(), filepath.Join(t.TempDir(), "s.db"), pv, runtime.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		admit := func(id, v string) runtime.AdmissionResult {
			r, err := st.AdmitInput(t.Context(), runtime.Input{TransportID: id, LogicalID: id, Target: "a", Obligation: "work", Payload: map[string]schema.Value{"v": schema.Text(v)}})
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		first := admit("1", "ok")
		if !first.Accepted {
			t.Fatalf("first input: %+v", first)
		}
		r, err := st.Snapshot(t.Context(), self)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = st.Commit(t.Context(), r.Authority(), first.ObservationID); err != nil {
			t.Fatal(err)
		}
		if got := admit("2", "longer"); got.Reason != reason {
			t.Errorf("max %d: second input %q, want %q", max, got.Reason, reason)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
