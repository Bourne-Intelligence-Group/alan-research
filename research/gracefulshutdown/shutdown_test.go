// Package gracefulshutdown tests what a stopped process leaves behind when an
// external call is in flight. It builds the unmodified seatbooker consumer
// (testdata/seatbooker) with the files in overlay, against the alan version
// named by ALAN: a module version (default v0.4.0) or a checkout directory.
package gracefulshutdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// native selects the candidate runtime change (candidate/drain.diff) instead of
// the gate built from the public API. ALAN must name a checkout that has it.
var native = os.Getenv("ALAN_NATIVE_DRAIN") == "1"

// drainFor is the environment that asks the program for a drain of d.
func drainFor(d string) string {
	if native {
		return "NATIVE_DRAIN=" + d
	}
	return "DRAIN=" + d
}

const alanModule = "github.com/Bourne-Intelligence-Group/alan"

var build = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "seatbooker-")
	if err != nil {
		return "", err
	}
	copyFile := func(from, to string) {
		raw, e := os.ReadFile(from)
		err = errors.Join(err, e, os.WriteFile(filepath.Join(dir, to), raw, 0o600))
	}
	for _, f := range []string{"main.go", "services.go", "go.mod", "go.sum"} {
		copyFile("testdata/seatbooker/"+f+".orig", f)
	}
	overlays := []string{"drain", "sweep"}
	alan := os.Getenv("ALAN")
	if os.Getenv("ALAN_TIMED") == "1" {
		overlays = append(overlays, "timed")
	}
	if native {
		overlays = append(overlays, "native")
	}
	for _, f := range overlays {
		copyFile("overlay/"+f+".go.txt", f+".go")
	}
	if err != nil {
		return "", err
	}
	run := func(args ...string) error {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go %v: %w\n%s", args, err, out)
		}
		return nil
	}
	if strings.HasPrefix(alan, "/") {
		if err := run("mod", "edit", "-replace", alanModule+"="+alan); err != nil {
			return "", err
		}
	} else if alan != "" {
		if err := run("mod", "edit", "-require", alanModule+"@"+alan); err != nil {
			return "", err
		}
	}
	bin := filepath.Join(dir, "seatbooker")
	return bin, run("build", "-o", bin, ".")
})

func TestMain(m *testing.M) {
	code := m.Run()
	if bin, err := build(); err == nil {
		_ = os.RemoveAll(filepath.Dir(bin))
	}
	os.Exit(code)
}

// provider is the remote side, with its own truth.
type provider struct {
	*httptest.Server
	mu       sync.Mutex
	requests int
	bookings int
	emails   int
	works    []time.Duration // per request in order of arrival, over behavior.work
	arrived  chan struct{}   // a booking request was read
	booked   chan struct{}   // a seat was booked
}

type behavior struct {
	work   time.Duration // before the seat is booked
	answer time.Duration // between booking and answering
	// honors makes the provider drop the work when the client disconnects.
	// Otherwise it finishes, as most services do.
	honors bool
}

func newProvider(t *testing.T, b behavior) *provider {
	p := &provider{arrived: make(chan struct{}, 8), booked: make(chan struct{}, 8)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /book", func(w http.ResponseWriter, r *http.Request) {
		_, _ = new(bytes.Buffer).ReadFrom(r.Body)
		p.mu.Lock()
		work := b.work
		if p.requests < len(p.works) {
			work = p.works[p.requests]
		}
		p.requests++
		p.mu.Unlock()
		p.arrived <- struct{}{}
		if b.honors {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(work):
			}
		} else {
			time.Sleep(work)
		}
		p.mu.Lock()
		p.bookings++
		p.mu.Unlock()
		p.booked <- struct{}{}
		time.Sleep(b.answer)
		_ = json.NewEncoder(w).Encode(map[string]string{"booking_id": "b1", "seat": "A1"})
	})
	mux.HandleFunc("POST /send", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.emails++
		p.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"message_id": "m1"})
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

func (p *provider) truth() (requests, bookings, emails int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests, p.bookings, p.emails
}

func cmpName(env string) string {
	if env == "" {
		return "host"
	}
	return env
}

type trial struct {
	t     *testing.T
	p     *provider
	store string
	env   []string
	cmd   *exec.Cmd
	out   *bytes.Buffer
}

func newTrial(t *testing.T, b behavior, env ...string) *trial {
	t.Helper()
	t.Parallel()
	x := &trial{t: t, p: newProvider(t, b), store: filepath.Join(t.TempDir(), "s.sqlite"), env: append([]string{"SHUTDOWN_EXPERIMENT=1"}, env...)}
	x.must(x.env, "init", x.store, "GoConf", "Ada", "ada@example.com")
	return x
}

func (x *trial) command(env []string, args ...string) *exec.Cmd {
	x.t.Helper()
	bin, err := build()
	if err != nil {
		x.t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	return cmd
}

func (x *trial) must(env []string, args ...string) string {
	x.t.Helper()
	out, err := x.command(env, args...).CombinedOutput()
	if err != nil {
		x.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (x *trial) runArgs() []string {
	return []string{"run", x.store, "--booking-url", x.p.URL, "--email-url", x.p.URL}
}

func (x *trial) start() {
	x.t.Helper()
	x.cmd, x.out = x.command(x.env, x.runArgs()...), new(bytes.Buffer)
	x.cmd.Stdout, x.cmd.Stderr = x.out, x.out
	if err := x.cmd.Start(); err != nil {
		x.t.Fatal(err)
	}
}

func (x *trial) wait(c <-chan struct{}) {
	x.t.Helper()
	select {
	case <-c:
	case <-time.After(30 * time.Second):
		_ = x.cmd.Process.Kill()
		x.t.Fatalf("event never happened:\n%s", x.out)
	}
}

func (x *trial) signal(s syscall.Signal) {
	x.t.Helper()
	if err := x.cmd.Process.Signal(s); err != nil {
		x.t.Fatal(err)
	}
}

// exit waits for the process and returns its code (negative: killed by that
// signal) and how long it took.
func (x *trial) exit() (int, time.Duration) {
	start := time.Now()
	err := x.cmd.Wait()
	took := time.Since(start)
	var e *exec.ExitError
	if errors.As(err, &e) {
		if ws := e.Sys().(syscall.WaitStatus); ws.Signaled() {
			return -int(ws.Signal()), took
		}
		return e.ExitCode(), took
	}
	return 0, took
}

type outcome struct {
	status                     string // of the run, after one more undisturbed run
	unresolved                 bool
	requests, bookings, emails int
}

// next runs the original program once more, without instrumentation, waits
// for the provider to finish what it was doing, and checks Replay.
func (x *trial) next() outcome {
	x.t.Helper()
	x.must(nil, x.runArgs()...)
	time.Sleep(700 * time.Millisecond)
	status := x.must(nil, "status", x.store)
	if replay := x.must(nil, "replay", x.store); !strings.Contains(replay, "no calls made") {
		x.t.Errorf("replay: %s", replay)
	}
	o := outcome{status: strings.Fields(strings.TrimPrefix(status, "booker/1 "))[0], unresolved: strings.Contains(status, "sent with no result retained")}
	o.requests, o.bookings, o.emails = x.p.truth()
	return o
}

func (x *trial) expect(got, want outcome, code int, took time.Duration) {
	x.t.Helper()
	x.t.Logf("exit %d after %v; then %+v", code, took.Round(10*time.Millisecond), got)
	if got != want {
		x.t.Errorf("want %+v\n%s", want, x.out)
	}
}

var (
	done       = outcome{status: "succeeded", requests: 1, bookings: 1, emails: 1}
	stuck      = outcome{status: "open", unresolved: true, requests: 1, bookings: 1}
	stuckNever = outcome{status: "open", unresolved: true, requests: 1, bookings: 0}
	during     = behavior{work: 500 * time.Millisecond}
)

func TestFixtureIsUnchanged(t *testing.T) {
	sums, err := os.ReadFile("testdata/seatbooker/SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		want, name, _ := strings.Cut(line, "  ")
		raw, err := os.ReadFile("testdata/seatbooker/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != want {
			t.Errorf("%s changed: %s", name, got)
		}
	}
}

// Each of these runs once with today's host.App.Main and once with a drain.

func TestBeforeDispatch(t *testing.T) {
	for _, drain := range []string{"", drainFor("5s")} {
		t.Run(cmpName(drain), func(t *testing.T) {
			pause := filepath.Join(t.TempDir(), "pause")
			x := newTrial(t, behavior{}, drain, "PAUSE_PREPARE="+pause)
			x.start()
			for {
				if _, err := os.Stat(pause); err == nil {
					break
				}
				time.Sleep(2 * time.Millisecond)
			}
			x.signal(syscall.SIGTERM)
			time.Sleep(100 * time.Millisecond)
			if err := os.WriteFile(pause+".go", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			code, took := x.exit()
			// The candidate checks Stop between turns, so a call already being
			// prepared is still admitted, and drained. The gate refuses it.
			sent := 0
			if native && drain != "" {
				sent = 1
			}
			if n, _, _ := x.p.truth(); n != sent || code != 130 {
				t.Errorf("exit %d, %d requests while stopping", code, n)
			}
			x.expect(x.next(), done, code, took)
		})
	}
}

func TestDuringCall(t *testing.T) {
	for _, c := range []struct {
		name, env string
		b         behavior
		want      outcome
	}{
		{"host, provider ignores the disconnect", "", during, stuck},
		{"host, provider honors the disconnect", "", behavior{work: during.work, honors: true}, stuckNever},
		{"drain, provider ignores the disconnect", drainFor("5s"), during, done},
		{"drain, provider honors the disconnect", drainFor("5s"), behavior{work: during.work, honors: true}, done},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := newTrial(t, c.b, c.env)
			x.start()
			x.wait(x.p.arrived)
			x.signal(syscall.SIGTERM)
			code, took := x.exit()
			if code != 130 {
				t.Errorf("exit %d", code)
			}
			x.expect(x.next(), c.want, code, took)
		})
	}
}

// The provider has booked and has not answered yet.
func TestAfterRemoteCompletion(t *testing.T) {
	for env, want := range map[string]outcome{"": stuck, drainFor("5s"): done} {
		t.Run(cmpName(env), func(t *testing.T) {
			x := newTrial(t, behavior{answer: 500 * time.Millisecond}, env)
			x.start()
			x.wait(x.p.booked)
			x.signal(syscall.SIGTERM)
			code, took := x.exit()
			x.expect(x.next(), want, code, took)
		})
	}
}

// The answer has reached the process and nothing about it is stored.
func TestAfterResponseBeforeRecord(t *testing.T) {
	for _, env := range []string{"", drainFor("5s")} {
		t.Run(cmpName(env), func(t *testing.T) {
			x := newTrial(t, behavior{}, env, "SIGTERM_AFTER_RESPONSE=1")
			x.start()
			code, took := x.exit()
			if code != 130 {
				t.Errorf("exit %d", code)
			}
			x.expect(x.next(), done, code, took)
		})
	}
}

func TestGraceExpires(t *testing.T) {
	x := newTrial(t, behavior{work: 2 * time.Second}, drainFor("300ms"))
	x.start()
	x.wait(x.p.arrived)
	x.signal(syscall.SIGTERM)
	code, took := x.exit()
	if code != 130 || took < 250*time.Millisecond || took > 1500*time.Millisecond {
		t.Errorf("exit %d after %v", code, took)
	}
	time.Sleep(2 * time.Second) // the provider finishes after the client is gone
	x.expect(x.next(), stuck, code, took)
}

// The grace ends, and the adapter ignores that for longer than the runtime's
// own five seconds. The process still ends, and the answer is lost.
func TestGraceExpiresAdapterIgnoresCancel(t *testing.T) {
	x := newTrial(t, behavior{work: 7 * time.Second}, drainFor("300ms"), "DETACH=9s")
	x.start()
	x.wait(x.p.arrived)
	x.signal(syscall.SIGTERM)
	code, took := x.exit()
	if code != 130 || took < 5*time.Second || took > 6500*time.Millisecond {
		t.Errorf("exit %d after %v", code, took)
	}
	time.Sleep(2 * time.Second)
	x.expect(x.next(), stuck, code, took)
}

func TestSecondSignalWhileDraining(t *testing.T) {
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		t.Run(s.String(), func(t *testing.T) {
			x := newTrial(t, during, drainFor("20s"))
			x.start()
			x.wait(x.p.arrived)
			x.signal(syscall.SIGTERM)
			time.Sleep(100 * time.Millisecond)
			x.signal(s)
			code, took := x.exit()
			if code != -int(s) || took > 300*time.Millisecond {
				t.Errorf("exit %d after %v", code, took)
			}
			time.Sleep(during.work)
			x.expect(x.next(), stuck, code, took)
		})
	}
}

// Three runs. The first call is slow and the second fast when the signal
// arrives; the third is being prepared. The process is killed after the fast
// answer arrived and before the slow one. An answer that arrived must be
// stored by then.
func TestKilledWhileDrainingSeveralCalls(t *testing.T) {
	// The public-API gate and an adapter that outlives the cancellation lose
	// the fast answer too: Run joins every call before it stores any once it
	// has left its loop.
	drained := 2
	if native {
		drained = 1 // the slow call only
	}
	for env, want := range map[string]int{drainFor("20s"): drained, "DETACH=9s": 2} {
		t.Run(env, func(t *testing.T) {
			pause := filepath.Join(t.TempDir(), "pause")
			x := newTrial(t, behavior{}, "BOOKERS=3", env, "PAUSE_PREPARE="+pause, "PAUSE_AT=3")
			x.p.works = []time.Duration{3 * time.Second, 500 * time.Millisecond, 500 * time.Millisecond}
			x.start()
			x.wait(x.p.arrived)
			x.wait(x.p.arrived)
			x.signal(syscall.SIGTERM)
			time.Sleep(100 * time.Millisecond)
			if err := os.WriteFile(pause+".go", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(1200 * time.Millisecond)
			x.signal(syscall.SIGKILL)
			x.exit()
			time.Sleep(2 * time.Second)
			x.must([]string{"BOOKERS=3"}, x.runArgs()...)
			status := x.must(nil, "status", x.store)
			unresolved := strings.Count(status, "sent with no result retained")
			t.Logf("unresolved=%d\n%s", unresolved, status)
			if unresolved != want {
				t.Errorf("unresolved=%d, want %d", unresolved, want)
			}
		})
	}
}

// The answer arrives as the grace ends. Either order is fine; a mixture is
// not.
func TestGraceMeetsAnswer(t *testing.T) {
	for i := range 40 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			// The call has been running for a few milliseconds when the
			// signal arrives, so the grace ends near the middle of the range.
			x := newTrial(t, behavior{work: 285*time.Millisecond + time.Duration(i)*time.Millisecond}, drainFor("300ms"))
			x.start()
			x.wait(x.p.arrived)
			x.signal(syscall.SIGTERM)
			code, took := x.exit()
			got := x.next()
			t.Logf("exit %d after %v; then %+v", code, took.Round(time.Millisecond), got)
			if got != done && got != stuck {
				t.Errorf("neither stored nor unresolved: %+v", got)
			}
		})
	}
}

// An adapter that never returns does not keep the process alive.
func TestAdapterNeverReturns(t *testing.T) {
	x := newTrial(t, behavior{}, drainFor("300ms"), "HANG=1")
	x.start()
	x.wait(x.p.booked)
	x.signal(syscall.SIGTERM)
	code, took := x.exit()
	if code != 130 || took < 5*time.Second || took > 6500*time.Millisecond {
		t.Errorf("exit %d after %v", code, took)
	}
	x.expect(x.next(), stuck, code, took)
}

// Without a new main: the adapter itself outlives the cancellation. It works
// within the runtime's five seconds and not beyond.
func TestAdapterOutlivesCancel(t *testing.T) {
	for work, want := range map[time.Duration]outcome{500 * time.Millisecond: done, 7 * time.Second: stuck} {
		t.Run(work.String(), func(t *testing.T) {
			x := newTrial(t, behavior{work: work}, "DETACH=9s")
			x.start()
			x.wait(x.p.arrived)
			x.signal(syscall.SIGTERM)
			code, took := x.exit()
			if want == stuck {
				time.Sleep(2 * time.Second)
			}
			x.expect(x.next(), want, code, took)
		})
	}
}

// format is the store's format number, SQLite's user_version. Formats 170 to 173
// hold call deadlines (docs/format-registry.md).
func (x *trial) format() uint32 {
	x.t.Helper()
	raw, err := os.ReadFile(x.store)
	if err != nil || len(raw) < 64 {
		x.t.Fatalf("read %d bytes of the store: %v", len(raw), err)
	}
	return binary.BigEndian.Uint32(raw[60:64])
}

// A deadline on the wait (alan PR 130, ALAN_TIMED=1).
func TestWithCallDeadline(t *testing.T) {
	if os.Getenv("ALAN_TIMED") != "1" {
		t.Skip("needs ALAN_TIMED=1 and an alan with author.AwaitWithin")
	}
	gaveUp := outcome{status: "failed", requests: 1, bookings: 1}
	for _, c := range []struct {
		name, drain, deadline string
		pause                 time.Duration // before the next run
		want                  outcome
	}{
		{"host, deadline passes while down", "", "1s", 1200 * time.Millisecond, gaveUp},
		{"drain, answer before the deadline", drainFor("5s"), "3s", 0, done},
		// The answer was stored in time; the next run starts after the deadline.
		{"drain, answer in time, down past the deadline", drainFor("5s"), "1s", 1200 * time.Millisecond, done},
		{"drain, answer after the deadline", drainFor("5s"), "200ms", 0, gaveUp},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := newTrial(t, during, c.drain, "BOOKING_DEADLINE="+c.deadline)
			if v := x.format(); v < 170 || v > 173 {
				t.Fatalf("store format %d has no call deadlines, so the program has none", v)
			}
			x.start()
			x.wait(x.p.arrived)
			x.signal(syscall.SIGTERM)
			code, took := x.exit()
			time.Sleep(c.pause)
			x.expect(x.next(), c.want, code, took)
			t.Logf("status: %s", x.must(nil, "status", x.store))
		})
	}
}

// TestAdmissionWindow stops a run at 600 points around the moment its call is
// admitted. No later run may need a person, and no booking may fail, for a
// call that a drain governs.
func TestAdmissionWindow(t *testing.T) {
	bin, err := build()
	if err != nil {
		t.Fatal(err)
	}
	for _, drain := range []string{"0", "1"} {
		t.Run("drain="+drain, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(bin)
			cmd.Env = append(os.Environ(), "SWEEP=600", "SWEEP_STEP=10us", "SWEEP_DRAIN="+drain)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			t.Logf("\n%s", out)
			if drain == "1" {
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					if !strings.HasSuffix(line, "calls in all=1, booking result=validated, final status=succeeded") {
						t.Errorf("drain left: %s", line)
					}
				}
			}
		})
	}
}
