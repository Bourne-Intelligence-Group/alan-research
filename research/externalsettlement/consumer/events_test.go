package consumer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bourne-Intelligence-Group/alan/author"
	"github.com/Bourne-Intelligence-Group/alan/effects"
	"github.com/Bourne-Intelligence-Group/alan/runtime"
	"github.com/Bourne-Intelligence-Group/alan/schema"
)

var receipt = schema.Record{"operation": text(1024), "status": text(32), "booking_id": text(64), "seat": text(16)}

// pushed waits for the provider's own notice about the call.
func pushed() author.Definition {
	return definition("pushed", []author.Step{
		author.Request("op", "book_seat", vars("event", "person"), nil),
		author.AwaitWithin("book_seat", "op", author.For(30*time.Millisecond), awaitBooking, confirm("booked"), []author.Step{
			author.ReceiveWithin("receipts", author.For(10*time.Second), map[string]string{"status": "status", "booking_id": "booking_id", "seat": "seat"}, []author.Step{
				author.IfEqual(author.Var("status"), author.String("applied"), confirm("reconciled"), fail("confirmed not booked")),
			}, fail("still unknown")).Matching(map[string]author.Expr{"operation": author.Var("op")}),
		}),
	}, nil, map[string]author.Port{"receipts": {Peer: "local", Local: true, Obligation: "receipt", Receive: receipt}})
}

func notice(id, operation, status, booking string) runtime.Input {
	return runtime.Input{TransportID: id, LogicalID: id, Target: "booker", Obligation: "receipt", Payload: map[string]schema.Value{
		"operation": schema.Text(operation), "status": schema.Text(status), "booking_id": schema.Text(booking), "seat": schema.Text("A1")}}
}

// W1. A pushed receipt is an input: admitted durably, once per event ID, and
// matched to the call. A contradiction under a new event ID is retained as a
// pending input, and nothing marks the call as contested.
func TestPushedReceipt(t *testing.T) {
	p := newProvider(t)
	p.loseReply = true
	path := create(t, pushed(), nil)
	s := open(t, path)
	step(t, s, p)
	time.Sleep(50 * time.Millisecond)
	step(t, s, p) // the wait for the answer times out
	snap, err := runtime.InspectExecution(ctx, path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	r, _ := snap.Run(run1)
	op := r.Projection.Data["op"].Text
	admit := func(in runtime.Input) error { _, err := s.AdmitInput(ctx, in); return err }
	if err := admit(notice("evt-0", "another operation", "applied", "bk-9")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := admit(notice("evt-1", op, "applied", "bk-1")); err != nil {
			t.Fatal(err)
		}
	}
	if err := admit(notice("evt-1", op, "failed", "")); !errors.Is(err, runtime.ErrConflict) {
		t.Fatalf("same event, other content: %v", err)
	}
	if err := admit(notice("evt-2", op, "failed", "")); err != nil {
		t.Fatalf("contradicting event: %v", err)
	}
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "reconciled", 1, 1, 1)
	if rep := replayInert(t, path, p); rep.Contested != 0 {
		t.Fatal("contested")
	}
}

// W2. The adapter asks before it answers. It settles a cut connection inside
// the one dispatch. It must not turn "absent" into a known failure, and a
// killed process never gets this far.
func TestAdapterAsksBeforeAnswering(t *testing.T) {
	for _, arrived := range []bool{true, false} {
		p := newProvider(t)
		p.loseReply, p.loseFirst = arrived, !arrived
		all := adapters(p)
		all["booking"] = askFirst{all["booking"], all["query"]}
		path := create(t, plain(), released)
		s := open(t, path)
		if _, err := s.Run(ctx, runtime.RunOptions{Adapters: all, MaxSteps: 50, MaxDispatch: 5, ExternalTimeout: time.Second}); err != nil {
			t.Fatal(err)
		}
		if arrived {
			s.Close()
			want(t, path, p, "succeeded", "booked", 1, 1, 1)
		} else {
			unknown(t, s)
			s.Close()
			want(t, path, p, "open", "", 0, 1, 0)
		}
		replayInert(t, path, p)
	}
}

type askFirst struct {
	effects.Adapter
	query effects.Adapter
}

func (a askFirst) Execute(c context.Context, p effects.Prepared) effects.Candidate {
	out := a.Adapter.Execute(c, p)
	if out.Disposition != "unknown" {
		return out
	}
	q := p
	q.Request.Effect = "lookup"
	q.Request.Payload = map[string]schema.Value{"operation": schema.Text(p.Request.ID), "event": p.Request.Payload["event"], "person": p.Request.Payload["person"]}
	r := a.query.Execute(c, q)
	if r.Disposition == "validated" && r.Payload["status"].Text == "applied" {
		out.Disposition = "validated"
		out.Payload = map[string]schema.Value{"booking_id": r.Payload["booking_id"], "seat": r.Payload["seat"]}
	}
	return out
}
