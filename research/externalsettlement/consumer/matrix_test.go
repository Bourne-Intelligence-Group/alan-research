package consumer

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bourne-Intelligence-Group/alan/author"
	"github.com/Bourne-Intelligence-Group/alan/effects"
	"github.com/Bourne-Intelligence-Group/alan/runtime"
	"github.com/Bourne-Intelligence-Group/alan/schema"
)

// The booking failure matrix, with the provider's capabilities as a dimension.
// Every cell is one run of a real ALAN store against a simulated provider. The
// provider's own ledger, read after everything has come to rest, is the oracle.

var update = flag.Bool("update-matrix", false, "write testdata/matrix.md")

// What becomes of the first booking request. The answer never arrives. The
// numbers are the cases of the earlier comparison that look like this from the
// provider's side.
var fates = []struct{ name, from string }{
	{"never left the host", "04"},
	{"lost on the way", "-"},
	{"arrives after the program has moved on", "14"},
	{"booked", "05, 06, 08, 09, 10, 13, 19, 20"},
	{"booked, result does not fit", "12"},
	{"declined for good", "11"},
	{"still being worked on, declined later", "-"},
	{"still being worked on, booked later", "-"},
	{"booked, provider cannot be asked", "17"},
	{"booked, asked a day later", "-"},
	{"booked, provider restored from a backup", "-"},
}

const (
	neverLeft = iota
	lostWay
	late
	booked
	bookedBad
	declinedFate
	workedDeclined
	workedBooked
	unreachable
	dayLater
	restored
)

var classes = []string{
	"1 nothing", "2 read, not final", "3 read, may lag", "4 receipts", "5 final no, by itself",
	"6 fence on request", "7 keys kept for ever", "8 keys kept for a time", "9 a person looks",
}

// desk is one provider.
type desk struct {
	mu       sync.Mutex
	class    int
	fate     int
	record   string // under the first request's key: "", applied, unusable, declined, processing, closed
	bookings int
	firstDid bool // the first request was executed
	held     bool // the first request has not arrived
	asked    int
	emails   int
}

func (d *desk) first() {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch d.fate {
	case neverLeft, lostWay:
	case late:
		d.held = true
	case declinedFate:
		d.record = "declined"
	case workedDeclined, workedBooked:
		d.record = "processing"
	case bookedBad:
		d.record, d.firstDid = "unusable", true
		d.bookings++
	default:
		d.record, d.firstDid = "applied", true
		d.bookings++
	}
	if d.fate == restored || d.fate == dayLater && d.class == 8 {
		d.record = "" // the ledger of bookings keeps it: it did happen
	}
}

// settle lets everything that is still in motion come to rest.
func (d *desk) settle() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.held {
		d.held = false
		if d.record == "" || !d.dedupes() && d.record != "closed" {
			d.record, d.firstDid = "applied", true
			d.bookings++
		}
	}
	if d.record == "processing" && d.fate == workedBooked {
		d.record, d.firstDid = "applied", true
		d.bookings++
	} else if d.record == "processing" {
		d.record = "declined"
	}
}

func (d *desk) dedupes() bool { return d.class == 7 || d.class == 8 }

// ask is the one way in which this class gives evidence.
func (d *desk) ask() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.class == 1 {
		return "", effects.Known("cannot_ask")
	}
	d.asked++
	if d.fate == unreachable {
		return "", effects.Known("no_answer")
	}
	status := d.record
	if status == "" {
		status = "nothing"
	}
	switch d.class {
	case 2:
		switch status {
		case "applied", "unusable", "processing":
			status = "seems done"
		case "declined":
			status = "seems declined"
		}
	case 3:
		if d.asked == 1 {
			status = "nothing"
		}
	case 4:
		if status != "applied" && status != "unusable" {
			status = "nothing"
		}
	case 5:
		if d.record == "" && d.asked > 1 { // its closing time has come
			d.record, status = "closed", "closed"
		}
	case 6:
		if d.record == "" {
			d.record, status = "closed", "closed"
		}
	case 7, 8:
		if d.record == "" { // the request itself, under the first one's key
			d.record, status = "applied", "applied"
			d.bookings++
		}
	case 9:
		status = map[bool]string{true: "person: yes", false: "person: no"}[d.record == "applied" || d.record == "unusable"]
	}
	return status, nil
}

func (d *desk) adapters() map[string]effects.Adapter {
	one := func(name string, f effects.ToolFunc) effects.Adapter {
		return effects.Func("test/"+name+"/v1", map[string]effects.ToolFunc{name: f})
	}
	return map[string]effects.Adapter{
		"booking": one("book_seat", func(_ context.Context, r effects.Request) (map[string]schema.Value, error) {
			if r.Payload["try"].Number == 1 {
				d.first()
				return nil, errors.New("connection lost")
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			d.bookings++
			return map[string]schema.Value{"booking_id": schema.Text("second"), "seat": schema.Text("B1")}, nil
		}),
		"query": one("ask", func(context.Context, effects.Request) (map[string]schema.Value, error) {
			s, err := d.ask()
			if err != nil {
				return nil, err
			}
			return map[string]schema.Value{"status": schema.Text(s)}, nil
		}),
		"email": one("send_confirmation", func(context.Context, effects.Request) (map[string]schema.Value, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.emails++
			return map[string]schema.Value{"message_id": schema.Text("m")}, nil
		}),
	}
}

// policy says which answers settle the first call, and how.
type policy struct {
	name      string
	ask       bool
	yes, no   []string
	otherwise string // "unknown", or "again": book again when the questions run out
}

var policies = []policy{
	{"hold", false, nil, nil, "unknown"},
	{"hopeful", true, []string{"applied", "unusable", "seems done", "person: yes"}, []string{"closed", "declined", "seems declined", "nothing", "person: no"}, "again"},
	{"rule", true, []string{"applied", "unusable"}, []string{"closed", "declined"}, "unknown"},
}

func bookingProgram(p policy) author.Definition {
	in := schema.Record{"event": text(64), "person": text(64), "try": {Kind: "int"}}
	args := func(n int64) map[string]author.Expr {
		m := vars("event", "person")
		m["try"] = author.Integer(n)
		return m
	}
	confirm := func(outcome string) []author.Step {
		return []author.Step{
			author.Set("outcome", author.String(outcome)),
			author.Request("mail", "send_confirmation", vars("person"), nil),
			author.Await("send_confirmation", "mail", nil),
			author.Success(),
		}
	}
	again := append([]author.Step{
		author.Request("op2", "book_seat", args(2), nil),
		author.Await("book_seat", "op2", nil),
	}, confirm("booked again")...)
	var after []author.Step
	if p.ask {
		var branches []author.Step
		for _, s := range p.yes {
			branches = append(branches, author.IfEqual(author.Var("status"), author.String(s), []author.Step{author.Goto("done")}, nil))
		}
		for _, s := range p.no {
			branches = append(branches, author.IfEqual(author.Var("status"), author.String(s), []author.Step{author.Goto("again")}, nil))
		}
		after = append(after, author.Repeat(3,
			author.Request("q", "ask", map[string]author.Expr{"operation": author.Var("op")}, nil),
			author.Await("ask", "q", map[string]string{"status": "status", schema.ResultValid: "answered"}),
			author.IfEqual(author.Var("answered"), author.Boolean(true), branches, nil),
		))
	}
	if p.otherwise == "again" {
		after = append(after, author.Goto("again"))
	} else {
		after = append(after, fail("unknown")...)
	}
	if p.ask {
		after = append(append(after, author.Label("done")), confirm("settled as applied")...)
		after = append(append(after, author.Label("again")), again...)
	}
	return author.Definition{
		Name: "matrix", Inputs: bookIn, Outputs: schema.Record{"outcome": text(64)},
		Effects: map[string]author.Effect{
			"book_seat":         {Capability: "booking", Input: in, Output: seatOut},
			"ask":               {Capability: "query", Input: schema.Record{"operation": text(1024)}, Output: schema.Record{"status": text(32)}},
			"send_confirmation": {Capability: "email", Input: schema.Record{"person": text(64)}, Output: schema.Record{"message_id": text(64)}},
		},
		Steps: append([]author.Step{
			author.Request("op", "book_seat", args(1), nil),
			author.AwaitWithin("book_seat", "op", author.For(short), nil, fail("answered"), []author.Step{author.Goto("after")}),
			author.Label("after"),
		}, after...),
	}
}

type cell struct {
	Outcome                 string
	Bookings, Emails, Asked int
	Duplicate, Done, Open   bool
	False, Right            bool // what the program concluded about the first call
}

func (c cell) String() string {
	var s string
	switch {
	case c.Duplicate:
		s = "TWO BOOKINGS"
	case c.False:
		s = "FALSE: " + c.Outcome
	case c.Done:
		s = "done"
	case c.Open:
		s = "unknown"
	default:
		s = c.Outcome
	}
	if c.Asked > 0 {
		s += fmt.Sprintf(" (%d)", c.Asked)
	}
	return s
}

func runCell(t *testing.T, class, fate int, p policy) cell {
	d := &desk{class: class, fate: fate}
	if p.name == "rule" && class == 8 && fate == dayLater {
		p = policies[0] // the window is over: the rule does not send
	}
	path := create(t, bookingProgram(p), nil)
	s := open(t, path)
	for range 60 {
		r, err := s.Run(ctx, runtime.RunOptions{Adapters: d.adapters(), MaxSteps: 200, MaxDispatch: 20, ExternalTimeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		if r.NextDeadline.IsZero() {
			break
		}
		time.Sleep(max(0, time.Until(r.NextDeadline)))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	d.settle()
	asked := d.asked
	if _, err := runtime.Replay(ctx, path, runtime.DefaultLimits()); err != nil || d.asked != asked {
		t.Fatalf("replay: %v, %d questions", err, d.asked-asked)
	}
	status, out := outcome(t, path)
	// "applied" is false if no booking under the first key exists in the end;
	// "not applied" is false if the first request was executed after all.
	applied, not := out == "settled as applied", out == "booked again"
	wrong := applied && d.bookings == 0 || not && d.firstDid
	return cell{Outcome: out, Bookings: d.bookings, Emails: d.emails, Asked: d.asked,
		Duplicate: d.bookings > 1, False: wrong, Right: (applied || not) && !wrong,
		Done: status == "succeeded" && d.bookings == 1 && d.emails == 1, Open: out == "unknown"}
}

func TestMatrix(t *testing.T) {
	type key struct {
		policy, class, fate int
	}
	var mu sync.Mutex
	cells := map[key]cell{}
	t.Run("cells", func(t *testing.T) {
		gate := make(chan struct{}, 24)
		var wg sync.WaitGroup
		for pi, p := range policies {
			for class := 1; class <= 9; class++ {
				if pi == 0 && class > 1 {
					continue // it never asks, so the class makes no difference
				}
				for fate := range fates {
					wg.Go(func() {
						gate <- struct{}{}
						defer func() { <-gate }()
						c := runCell(t, class, fate, p)
						mu.Lock()
						cells[key{pi, class, fate}] = c
						mu.Unlock()
					})
				}
			}
		}
		wg.Wait()
	})
	if t.Failed() {
		return
	}
	var b strings.Builder
	b.WriteString("Each cell is one run on ALAN. The number in brackets is how often the program asked. \"unknown\" needs a person.\n")
	for pi, p := range policies {
		fmt.Fprintf(&b, "\n**%s**\n\n| First request | Earlier cases |", p.name)
		n := len(classes)
		if pi == 0 {
			n = 1
			b.WriteString(" any class |")
		} else {
			for _, c := range classes {
				fmt.Fprintf(&b, " %s |", c)
			}
		}
		b.WriteString("\n|" + strings.Repeat(" --- |", n+2) + "\n")
		for fate, f := range fates {
			fmt.Fprintf(&b, "| %s | %s |", f.name, f.from)
			for class := 1; class <= n; class++ {
				fmt.Fprintf(&b, " %v |", cells[key{pi, class, fate}])
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n**Totals**, over the eleven fates\n\n| Policy | Class | Two bookings | False conclusion | Right conclusion | Workflow done | Left unknown | A person is needed | Questions |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for pi, p := range policies {
		for class := 1; class <= 9; class++ {
			if pi == 0 && class > 1 {
				continue
			}
			var dup, wrong, right, done, unknown, asked int
			for fate := range fates {
				c := cells[key{pi, class, fate}]
				asked += c.Asked
				for n, on := range map[*int]bool{&dup: c.Duplicate, &wrong: c.False, &right: c.Right, &done: c.Done, &unknown: c.Open} {
					if on {
						*n++
					}
				}
				// The rule may fail only where an assumption does: a restored provider.
				if p.name == "rule" && (c.Duplicate || c.False) && fate != restored {
					t.Errorf("rule, %s, %s: %+v", classes[class-1], fates[fate].name, c)
				}
			}
			name := classes[class-1]
			if pi == 0 {
				name = "any"
			}
			person := unknown
			if class == 9 {
				person = len(fates)
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %d | %d | %d | %d |\n", p.name, name, dup, wrong, right, done, unknown, person, asked)
		}
	}
	const file = "testdata/matrix.md"
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil || string(want) != b.String() {
		t.Errorf("the matrix differs from %s (%v):\n%s", file, err, b.String())
	}
}
