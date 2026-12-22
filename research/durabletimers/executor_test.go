package durabletimers_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/JakeFAU/alan-research/author"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

// These tests are witnesses on the research executor, not part of the model.
// They record what an author can and cannot do about time today.

const sleepStore = "DURTIMER_SLEEP_STORE"

// sleeper is the obvious way to wait today: an adapter that sleeps.
type sleeper struct {
	started chan<- struct{}
	hold    bool
}

func (sleeper) Prepare(r effects.Request) (effects.Prepared, error) {
	return effects.Freeze(effects.Prepared{Request: r, Protocol: "sleep/v1", Wire: "sleep", MaxResponseBytes: 1}), nil
}

func (a sleeper) Execute(context.Context, effects.Prepared) effects.Candidate {
	if a.started != nil {
		a.started <- struct{}{}
	}
	if a.hold {
		select {} // until the process is killed
	}
	return effects.Candidate{Disposition: "validated", Payload: map[string]schema.Value{"done": schema.Bool(true)}}
}

func sleepProvision(t *testing.T) runtime.Provision {
	t.Helper()
	artifact, err := author.Compile(author.Definition{
		Effects: map[string]author.Effect{"sleep": {Capability: "timer", Input: schema.Record{"ticks": {Kind: "int"}}, Output: schema.Record{"done": {Kind: "bool"}}}},
		Steps: []author.Step{
			author.Request("nap", "sleep", map[string]author.Expr{"ticks": author.Integer(2)}, nil),
			author.Await("sleep", "nap", map[string]string{"done": "done"}),
			author.Success(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := (author.Application{"agent": {Artifact: artifact}}).Provision()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestSleepAdapterDoesNotSurviveAKill: the process is killed while the adapter
// sleeps. The call is unknown for ever after, the adapter is never called
// again, and the run stays open. That is H0a on the real executor.
func TestSleepAdapterDoesNotSurviveAKill(t *testing.T) {
	if path := os.Getenv(sleepStore); path != "" {
		s, err := runtime.Create(t.Context(), path, sleepProvision(t), runtime.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		started := make(chan struct{})
		go func() {
			<-started
			_ = os.WriteFile(path+".sleeping", nil, 0o600)
		}()
		_, err = s.Run(t.Context(), runtime.RunOptions{MaxSteps: 20, MaxDispatch: 20, Adapters: map[string]effects.Adapter{"timer": sleeper{started, true}}})
		t.Fatal("the sleeping run returned", err)
	}
	path := filepath.Join(t.TempDir(), "store.db")
	child := exec.Command(os.Args[0], "-test.run=^TestSleepAdapterDoesNotSurviveAKill$")
	child.Env = append(os.Environ(), sleepStore+"="+path)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	for stop := time.After(30 * time.Second); ; {
		if _, err := os.Stat(path + ".sleeping"); err == nil {
			break
		}
		select {
		case err := <-exited:
			t.Fatal("the child ended before it slept: ", err)
		case <-stop:
			_ = child.Process.Kill()
			t.Fatal("the child never slept")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-exited
	for range 2 {
		s, err := runtime.Open(t.Context(), path, runtime.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		called := make(chan struct{}, 1)
		r, err := s.Run(t.Context(), runtime.RunOptions{MaxSteps: 20, MaxDispatch: 20, Adapters: map[string]effects.Adapter{"timer": sleeper{started: called}}})
		if err != nil {
			t.Fatal(err)
		}
		if len(called) != 0 || len(r.UnknownAdapters) != 1 || len(r.OpenRuns) != 1 {
			t.Fatalf("called %d, unknown %v, open %v", len(called), r.UnknownAdapters, r.OpenRuns)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runtime.Replay(t.Context(), path, runtime.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
}

// questions asks n questions on one port. An answer or a timeout ends each
// wait, and both come through the same port because a Receive has only one.
func questions(t *testing.T, n int) (*runtime.Store, string) {
	t.Helper()
	text := schema.Field{Kind: "string", MaxBytes: 20}
	steps := []author.Step{}
	outputs := schema.Record{}
	for i := range n {
		k, a := "kind"+string(rune('1'+i)), "text"+string(rune('1'+i))
		outputs[k], outputs[a] = text, text
		steps = append(steps, author.Receive("answers", map[string]string{"kind": k, "text": a}))
	}
	artifact, err := author.Compile(author.Definition{
		Outputs: outputs,
		Ports:   map[string]author.Port{"answers": {Peer: "local", Local: true, Obligation: "answer", Receive: schema.Record{"kind": text, "text": text}}},
		Steps:   append(steps, author.Success()),
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := (author.Application{"agent": {Artifact: artifact}}).Provision()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "store.db")
	s, err := runtime.Create(t.Context(), path, p, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func admit(t *testing.T, s *runtime.Store, id, kind, text string) runtime.AdmissionResult {
	t.Helper()
	r, err := s.AdmitInput(t.Context(), runtime.Input{TransportID: id, LogicalID: id, Target: "agent", Obligation: "answer",
		Payload: map[string]schema.Value{"kind": schema.Text(kind), "text": schema.Text(text)}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func run(t *testing.T, s *runtime.Store) {
	t.Helper()
	if _, err := s.Run(t.Context(), runtime.RunOptions{MaxSteps: 20, MaxDispatch: 20}); err != nil {
		t.Fatal(err)
	}
}

// TestHostAdmittedTimeout: the pattern that works today. The host keeps the
// deadline itself and admits a timeout as an ordinary input under an identity
// derived from the wait, so admitting it twice is harmless. The timeout
// survives a restart, and Replay needs no clock.
func TestHostAdmittedTimeout(t *testing.T) {
	s, path := questions(t, 1)
	run(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := runtime.Open(t.Context(), path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	first, again := admit(t, s, "timeout/agent/1/1", "timeout", ""), admit(t, s, "timeout/agent/1/1", "timeout", "")
	if !first.Accepted || first.ObservationID != again.ObservationID {
		t.Fatalf("%+v, then %+v", first, again)
	}
	run(t, s)
	if late := admit(t, s, "answer/1", "answer", "yes"); late.Accepted || late.Reason != "target_closed" {
		t.Fatalf("late answer: %+v", late)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	report, err := runtime.Replay(t.Context(), path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if p := report.Runs[0].Projection; p.Status != "succeeded" || p.Data["kind1"].Text != "timeout" {
		t.Fatalf("%+v", p)
	}
}

// TestLateAnswerEndsTheNextQuestion: rule R6 on the real executor. The answer
// to question 1 arrives after its timeout and is taken as the answer to
// question 2, because a Receive matches the port, not the question.
func TestLateAnswerEndsTheNextQuestion(t *testing.T) {
	s, path := questions(t, 2)
	admit(t, s, "timeout/agent/1/1", "timeout", "")
	run(t, s)
	admit(t, s, "answer/1", "answer", "yes to 1")
	run(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	report, err := runtime.Replay(t.Context(), path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if p := report.Runs[0].Projection; p.Status != "succeeded" || p.Data["text2"].Text != "yes to 1" {
		t.Fatalf("%+v", p)
	}
}
