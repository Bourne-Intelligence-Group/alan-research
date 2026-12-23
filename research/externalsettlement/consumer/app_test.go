package consumer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/Bourne-Intelligence-Group/alan/author"
	"github.com/Bourne-Intelligence-Group/alan/effects"
	"github.com/Bourne-Intelligence-Group/alan/runtime"
	"github.com/Bourne-Intelligence-Group/alan/schema"
)

var ctx = context.Background()

// short is a deadline that a test waits out. It has to leave time to send the
// call first, also under the race detector.
const short = time.Second

var run1 = runtime.RunID{Subject: "booker", Generation: 1}

func text(n int) schema.Field { return schema.Field{Kind: "string", MaxBytes: n} }

var (
	seatOut   = schema.Record{"booking_id": text(64), "seat": text(16)}
	bookIn    = schema.Record{"event": text(64), "person": text(64)}
	lookupIn  = schema.Record{"operation": text(1024), "event": text(64), "person": text(64)}
	lookupOut = schema.Record{"status": text(32), "booking_id": text(64), "seat": text(16)}
	emailIn   = schema.Record{"person": text(64), "booking_id": text(64), "seat": text(16)}
)

func vars(names ...string) map[string]author.Expr {
	m := map[string]author.Expr{}
	for _, n := range names {
		m[n] = author.Var(n)
	}
	return m
}

func definition(name string, steps []author.Step, more map[string]author.Effect, ports map[string]author.Port) author.Definition {
	e := map[string]author.Effect{
		"book_seat":         {Capability: "booking", Input: bookIn, Output: seatOut},
		"send_confirmation": {Capability: "email", Input: emailIn, Output: schema.Record{"message_id": text(64)}},
	}
	for k, v := range more {
		e[k] = v
	}
	return author.Definition{Name: name, Inputs: bookIn, Outputs: schema.Record{"outcome": text(64)}, Effects: e, Ports: ports, Steps: steps}
}

// confirm sends the confirmation and ends the run. It is reached only with a
// booking ID that came from the provider.
func confirm(outcome string) []author.Step {
	return []author.Step{
		author.Set("outcome", author.String(outcome)),
		author.Request("mail", "send_confirmation", vars("person", "booking_id", "seat"), nil),
		author.Await("send_confirmation", "mail", map[string]string{schema.ResultValid: "mailed"}),
		author.IfEqual(author.Var("mailed"), author.Boolean(true), []author.Step{author.Success()}, []author.Step{author.Failure()}),
	}
}

func fail(outcome string) []author.Step {
	return []author.Step{author.Set("outcome", author.String(outcome)), author.Failure()}
}

var awaitBooking = map[string]string{"booking_id": "booking_id", "seat": "seat", schema.ResultValid: "booked", schema.ResultDisposition: "why"}

// plain is the seatbooker's program shape: it knows nothing of reconciliation.
func plain() author.Definition {
	return definition("plain", []author.Step{
		author.Request("op", "book_seat", vars("event", "person"), nil),
		author.Await("book_seat", "op", awaitBooking),
		author.IfEqual(author.Var("booked"), author.Boolean(true), confirm("booked"), fail("not booked")),
	}, nil, nil)
}

// resolve asks the provider about the call held in op, at most tries times,
// with a pause between them. effect is "lookup" or "void".
func resolve(effect string, tries int, pause []author.Step) []author.Step {
	again := append([]author.Step{}, pause...)
	return []author.Step{
		author.Repeat(tries, append([]author.Step{
			author.Request("q", effect, map[string]author.Expr{"operation": author.Var("op"), "event": author.Var("event"), "person": author.Var("person")}, nil),
			author.Await(effect, "q", map[string]string{"status": "status", "booking_id": "booking_id", "seat": "seat", schema.ResultValid: "answered"}),
			author.IfEqual(author.Var("answered"), author.Boolean(true), []author.Step{
				author.IfEqual(author.Var("status"), author.String("applied"), confirm("reconciled"), nil),
				author.IfEqual(author.Var("status"), author.String("voided"), fail("confirmed not booked"), nil),
				author.IfEqual(author.Var("status"), author.String("other_request"), fail("key holds another request"), nil),
			}, nil),
		}, again...)...),
	}
}

var resolvers = map[string]author.Effect{
	"lookup": {Capability: "query", Input: lookupIn, Output: lookupOut},
	"void":   {Capability: "query", Input: lookupIn, Output: lookupOut},
}

// afterRelease reconciles in the program once an operator released the call.
func afterRelease(effect string, tries int) author.Definition {
	unknown := append(resolve(effect, tries, nil), fail("still unknown")...)
	return definition("after-release", []author.Step{
		author.Request("op", "book_seat", vars("event", "person"), nil),
		author.Await("book_seat", "op", awaitBooking),
		author.IfEqual(author.Var("booked"), author.Boolean(true), confirm("booked"), nil),
		author.IfEqual(author.Var("why"), author.String("released_unknown"), unknown, fail("not booked")),
	}, resolvers, nil)
}

// afterDeadline reconciles in the program with no operator and no reopening.
func afterDeadline(effect string, tries int, wait time.Duration) author.Definition {
	timeout := []author.Step{author.IfEqual(author.Var("sent"), author.Boolean(false), fail("never sent"), nil)}
	timeout = append(timeout, resolve(effect, tries, []author.Step{author.Sleep(author.For(wait))})...)
	timeout = append(timeout, fail("still unknown")...)
	return definition("after-deadline", []author.Step{
		author.Request("op", "book_seat", vars("event", "person"), nil),
		author.AwaitWithin("book_seat", "op", author.For(wait), awaitBooking, []author.Step{
			author.IfEqual(author.Var("booked"), author.Boolean(true), confirm("booked"), fail("not booked")),
		}, timeout).Sent("sent"),
	}, resolvers, nil)
}

// originalKey rebuilds the external key of another operation of the same
// store. The form [2, namespace, operation] is that of ordinary stores. There is
// no public helper for it, and a protocol store uses another form.
func originalKey(mine, operation string) (string, error) {
	var parts []any
	if err := json.Unmarshal([]byte(mine), &parts); err != nil || len(parts) != 3 {
		return "", errors.New("unexpected key form")
	}
	raw, err := json.Marshal([]any{2, parts[1], operation})
	return string(raw), err
}

func adapters(p *provider) map[string]effects.Adapter {
	do := func(c context.Context, method, path, key string, body any) (int, []byte, error) {
		raw, _ := json.Marshal(body)
		q, err := http.NewRequestWithContext(c, method, p.URL+path, bytes.NewReader(raw))
		if err != nil {
			return 0, nil, err
		}
		q.Header.Set("X-Request-Key", key)
		tr := &http.Transport{DisableKeepAlives: true}
		defer tr.CloseIdleConnections()
		resp, err := (&http.Client{Transport: tr}).Do(q)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, err = io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return resp.StatusCode, raw, err
	}
	book := func(c context.Context, r effects.Request) (map[string]schema.Value, error) {
		code, raw, err := do(c, "POST", "/book", r.Key, booking{Event: r.Payload["event"].Text, Person: r.Payload["person"].Text})
		if err != nil {
			return nil, err
		}
		if code == http.StatusGone {
			return nil, effects.Known("voided")
		}
		var b booking
		if code != http.StatusOK || json.Unmarshal(raw, &b) != nil {
			return nil, fmt.Errorf("HTTP %d", code)
		}
		return map[string]schema.Value{"booking_id": schema.Text(b.ID), "seat": schema.Text(b.Seat)}, nil
	}
	ask := func(method, path string) effects.ToolFunc {
		return func(c context.Context, r effects.Request) (map[string]schema.Value, error) {
			key, err := originalKey(r.Key, r.Payload["operation"].Text)
			if err != nil {
				return nil, effects.Known("bad_operation")
			}
			code, raw, err := do(c, method, path+"?key="+url.QueryEscape(key), "", nil)
			out := map[string]schema.Value{"status": schema.Text("absent"), "booking_id": schema.Text(""), "seat": schema.Text("")}
			switch {
			case err != nil || code == http.StatusServiceUnavailable:
				// Known: no answer was obtained. That is not a claim about
				// the booking, and repeating the query is harmless.
				return nil, effects.Known("no_answer")
			case code == http.StatusNotFound:
				return out, nil
			case code == http.StatusGone:
				out["status"] = schema.Text("voided")
				return out, nil
			}
			var b booking
			if json.Unmarshal(raw, &b) != nil || code != http.StatusOK {
				return nil, effects.Known("no_answer")
			}
			if b.Event != r.Payload["event"].Text || b.Person != r.Payload["person"].Text {
				out["status"] = schema.Text("other_request")
				return out, nil
			}
			return map[string]schema.Value{"status": schema.Text("applied"), "booking_id": schema.Text(b.ID), "seat": schema.Text(b.Seat)}, nil
		}
	}
	mail := func(c context.Context, r effects.Request) (map[string]schema.Value, error) {
		_, raw, err := do(c, "POST", "/email", r.Key, r.Payload["person"].Text+" "+r.Payload["booking_id"].Text)
		if err != nil {
			return nil, err
		}
		return map[string]schema.Value{"message_id": schema.Text(string(raw))}, nil
	}
	return map[string]effects.Adapter{
		"booking": effects.Func("test/booking/v1", map[string]effects.ToolFunc{"book_seat": book}),
		"query":   effects.Func("test/query/v1", map[string]effects.ToolFunc{"lookup": ask("GET", "/booking"), "void": ask("POST", "/void")}),
		"email":   effects.Func("test/email/v1", map[string]effects.ToolFunc{"send_confirmation": mail}),
	}
}

func create(t testing.TB, d author.Definition, change func(*runtime.Provision)) string {
	t.Helper()
	a, err := author.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	p, err := author.Application{"booker": {Artifact: a, Inputs: map[string]schema.Value{"event": schema.Text("concert"), "person": schema.Text("Ada")}}}.Provision()
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(&p)
	}
	path := filepath.Join(t.TempDir(), "store.db")
	s, err := runtime.Create(ctx, path, p, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func open(t testing.TB, path string) *runtime.Store {
	t.Helper()
	s, err := runtime.Open(ctx, path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func step(t testing.TB, s *runtime.Store, p *provider) runtime.RunReport {
	t.Helper()
	r, err := s.Run(ctx, runtime.RunOptions{Adapters: adapters(p), MaxSteps: 200, MaxDispatch: 20, ExternalTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// finish runs one owner until nothing is left to wait for.
func finish(t testing.TB, s *runtime.Store, p *provider) {
	t.Helper()
	for range 100 {
		r := step(t, s, p)
		if r.NextDeadline.IsZero() {
			return
		}
		time.Sleep(max(0, time.Until(r.NextDeadline)))
	}
	t.Fatal("did not finish")
}

func outcome(t testing.TB, path string) (status, out string) {
	t.Helper()
	snap, err := runtime.InspectExecution(ctx, path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	r, ok := snap.Run(run1)
	if !ok {
		t.Fatal("no run")
	}
	return r.Projection.Status, r.Projection.Data["outcome"].Text
}

// replayInert replays the store and checks that the provider was not contacted.
func replayInert(t testing.TB, path string, p *provider) runtime.ReplayReport {
	t.Helper()
	_, _, _, before := p.count()
	r, err := runtime.Replay(ctx, path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, after := p.count(); after != before {
		t.Fatalf("Replay contacted the provider %d times", after-before)
	}
	return r
}

func want(t testing.TB, path string, p *provider, status, out string, bookings, posts, emails int) {
	t.Helper()
	s, o := outcome(t, path)
	b, n, e, _ := p.count()
	t.Logf("run=%s outcome=%q; provider: bookings=%d booking requests=%d emails=%d", s, o, b, n, e)
	if s != status || o != out || b != bookings || n != posts || e != emails {
		t.Fatalf("want run=%s outcome=%q bookings=%d requests=%d emails=%d", status, out, bookings, posts, emails)
	}
}

func unknown(t testing.TB, s *runtime.Store) runtime.ReleaseBasis {
	t.Helper()
	b, err := s.UnknownBases(ctx)
	if err != nil || len(b) != 1 {
		t.Fatalf("unknown calls: %v %v", b, err)
	}
	return b[0]
}
