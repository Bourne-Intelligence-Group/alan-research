package consumer

import (
	"errors"
	"testing"
	"time"

	"github.com/Bourne-Intelligence-Group/alan/author"
	"github.com/Bourne-Intelligence-Group/alan/runtime"
	"github.com/Bourne-Intelligence-Group/alan/schema"
)

func released(p *runtime.Provision) { p.UnknownRelease = true }

func release(t *testing.T, path string) *runtime.Store {
	t.Helper()
	s := open(t, path)
	if _, err := s.ReleaseUnknown(ctx, unknown(t, s), "let the program find out"); err != nil {
		t.Fatal(err)
	}
	return s
}

// C1. The gap: the provider holds the booking, a person can see it, and the
// only thing they can tell an unprepared program is "unknown".
func TestReleaseCannotSupplyTheBooking(t *testing.T) {
	p := newProvider(t)
	p.loseReply = true
	path := create(t, plain(), released)
	s := open(t, path)
	finish(t, s, p)
	if _, err := s.ReleaseUnknown(ctx, unknown(t, s), "x"); err == nil {
		t.Fatal("the owner that sent the call released it")
	}
	s.Close()
	s = release(t, path)
	finish(t, s, p)
	s.Close()
	want(t, path, p, "failed", "not booked", 1, 1, 0)
	replayInert(t, path, p)
}

// C2. The same call, a prepared program, today's API: the program asks the
// provider under the original call's own key and goes on with the answer.
func TestLookupAfterRelease(t *testing.T) {
	p := newProvider(t)
	p.loseReply = true
	path := create(t, afterRelease("lookup", 3), released)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	s = release(t, path)
	p.readDown, p.blind = 1, 1 // one failed read, one stale read, then the truth
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "reconciled", 1, 1, 1)
	replayInert(t, path, p)
}

// C3. With a deadline (alan PR 130) nobody has to act and nothing reopens.
func TestLookupAfterDeadline(t *testing.T) {
	p := newProvider(t)
	p.loseReply = true
	p.readDown, p.blind = 1, 1
	path := create(t, afterDeadline("lookup", 4, 50*time.Millisecond), nil)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "reconciled", 1, 1, 1)
	replayInert(t, path, p)
}

// C3 across a restart after every Run call.
func TestLookupAfterDeadlineReopened(t *testing.T) {
	p := newProvider(t)
	p.loseReply = true
	p.readDown, p.blind = 1, 1
	path := create(t, afterDeadline("lookup", 4, 50*time.Millisecond), nil)
	for range 40 {
		s := open(t, path)
		r, err := s.Run(ctx, runtime.RunOptions{Adapters: adapters(p), MaxSteps: 1, MaxDispatch: 1, ExternalTimeout: time.Second})
		s.Close()
		if err != nil && !errors.Is(err, runtime.ErrLimit) { // the limit is how one step is taken
			t.Fatal(err)
		}
		time.Sleep(max(0, time.Until(r.NextDeadline)))
	}
	want(t, path, p, "succeeded", "reconciled", 1, 1, 1)
	replayInert(t, path, p)
}

// rebook is the mistake: it takes "absent" as proof and books again. try makes
// the second request differ, because ALAN refuses an identical one.
func rebook(effect string) author.Definition {
	d := afterDeadline(effect, 1, 50*time.Millisecond)
	in := schema.Record{"event": text(64), "person": text(64), "try": {Kind: "int"}}
	d.Effects["book_seat"] = author.Effect{Capability: "booking", Input: in, Output: seatOut}
	args := func(n int64) map[string]author.Expr {
		return map[string]author.Expr{"event": author.Var("event"), "person": author.Var("person"), "try": author.Integer(n)}
	}
	d.Steps = []author.Step{
		author.Request("op", "book_seat", args(1), nil),
		author.AwaitWithin("book_seat", "op", author.For(50*time.Millisecond), awaitBooking, []author.Step{author.Goto("end")}, nil),
		author.Request("q", effect, map[string]author.Expr{"operation": author.Var("op"), "event": author.Var("event"), "person": author.Var("person")}, nil),
		author.Await(effect, "q", map[string]string{"status": "status"}),
		author.IfEqual(author.Var("status"), author.String("applied"), []author.Step{author.Goto("end")}, nil),
		author.Request("op2", "book_seat", args(2), nil),
		author.Await("book_seat", "op2", nil),
		author.Label("end"),
		author.Set("outcome", author.String("done")),
		author.Success(),
	}
	return d
}

// C4. Counterexample: "not found" is not "did not happen".
func TestAbsentIsNotNonexecution(t *testing.T) {
	for _, c := range []struct {
		effect   string
		bookings int
	}{{"lookup", 2}, {"void", 1}} {
		t.Run(c.effect, func(t *testing.T) {
			p := newProvider(t)
			p.loseFirst = true
			path := create(t, rebook(c.effect), nil)
			s := open(t, path)
			finish(t, s, p)
			s.Close()
			p.deliverHeld() // the first request arrives at last
			want(t, path, p, "succeeded", "done", c.bookings, 2, 0)
			replayInert(t, path, p)
		})
	}
}

// C4b. With a provider that can void a key, nonexecution can be confirmed.
func TestVoidConfirmsNonexecution(t *testing.T) {
	p := newProvider(t)
	p.loseFirst = true
	path := create(t, afterDeadline("void", 3, 50*time.Millisecond), nil)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	p.deliverHeld()
	want(t, path, p, "failed", "confirmed not booked", 0, 1, 0)
	replayInert(t, path, p)
}

// C5. Evidence that stays "absent" leaves the call unknown.
func TestUncertaintyIsKept(t *testing.T) {
	p := newProvider(t)
	p.loseFirst = true
	path := create(t, afterDeadline("lookup", 3, 20*time.Millisecond), nil)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	want(t, path, p, "failed", "still unknown", 0, 1, 0)
}

// C6. The key holds a request with other content, for example after the
// provider or the store was restored.
func TestLookupBindsThePayload(t *testing.T) {
	p := newProvider(t)
	p.loseReply = true
	path := create(t, afterDeadline("lookup", 2, 30*time.Millisecond), nil)
	s := open(t, path)
	step(t, s, p)
	p.mu.Lock()
	p.bookings[0].Person = "Eve"
	p.mu.Unlock()
	finish(t, s, p)
	s.Close()
	want(t, path, p, "failed", "key holds another request", 1, 1, 0)
}

// C7. The original answer arrives while its call is still open, after the wait
// timed out. The first call's result is retained and the program can read it.
func TestLateOriginalAnswer(t *testing.T) {
	p := newProvider(t)
	p.replyWait = 300 * time.Millisecond
	d := afterDeadline("lookup", 1, 50*time.Millisecond)
	d.Steps = []author.Step{
		author.Request("op", "book_seat", vars("event", "person"), nil),
		author.AwaitWithin("book_seat", "op", author.For(50*time.Millisecond), awaitBooking, fail("in time"), []author.Step{
			author.AwaitWithin("book_seat", "op", author.For(5*time.Second), awaitBooking, confirm("late answer"), fail("still unknown")),
		}),
	}
	path := create(t, d, nil)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "late answer", 1, 1, 1)
	replayInert(t, path, p)
}
