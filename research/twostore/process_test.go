//go:build integration

package twostore

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/internal/boundary"
	"github.com/JakeFAU/alan-research/runtime"
)

// The process matrix puts A and B in separate processes and SIGKILLs one of
// them at the first occurrence of a boundary. After the cut both are
// restarted, A is run twice more, and the checks below must hold.

var texts = []string{"hello", "world"}

type scenario struct {
	name       string
	kill       string // "A" or "B" or ""
	boundary   string
	phase      string
	firstState string // A's first send after recovery: "validated" or "unknown"
	atPeer     string // reconciler reading for an unknown first send
}

var matrix = []scenario{
	{name: "no-fault", firstState: "validated"},
	{name: "A-before-transport", kill: "A", boundary: "adapter.authorized", phase: "pre-transport", firstState: "unknown", atPeer: "absent"},
	{name: "A-after-reply", kill: "A", boundary: "adapter.response", phase: "pre-record", firstState: "unknown", atPeer: "admitted"},
	{name: "A-after-record", kill: "A", boundary: "adapter.result-recorded", phase: "pre-settlement", firstState: "validated"},
	{name: "A-after-settle", kill: "A", boundary: "adapter.settled", phase: "pre-consumption", firstState: "validated"},
	{name: "B-before-admit", kill: "B", boundary: AdmitBoundary, phase: "pre-commit", firstState: "unknown", atPeer: "absent"},
	{name: "B-after-admit", kill: "B", boundary: AdmitBoundary, phase: "post-commit", firstState: "unknown", atPeer: "admitted"},
}

func TestProcessCrashMatrix(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range matrix {
		t.Run(sc.name, func(t *testing.T) { runScenario(t, exe, sc) })
	}
}

type env struct {
	t                   *testing.T
	exe, dir, socket    string
	senderPath, recPath string
}

func (e env) cmd(role, kill string) *exec.Cmd {
	c := exec.Command(e.exe, "-test.run=^TestHelperProcess$", "-test.count=1")
	c.Env = append(os.Environ(), "TWOSTORE_ROLE="+role, "TWOSTORE_DIR="+e.dir, "TWOSTORE_SOCKET="+e.socket, "TWOSTORE_KILL="+kill)
	c.Stderr = os.Stderr
	return c
}

type receiverProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan error
}

func (e env) startReceiver(kill string) *receiverProc {
	e.t.Helper()
	c := e.cmd("receiver", kill)
	in, err := c.StdinPipe()
	if err != nil {
		e.t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		e.t.Fatal(err)
	}
	if err = c.Start(); err != nil {
		e.t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "ready") {
		e.t.Fatalf("receiver start: %q %v", line, err)
	}
	p := &receiverProc{cmd: c, stdin: in, done: make(chan error, 1)}
	go func() { _, _ = io.Copy(io.Discard, out); p.done <- c.Wait() }()
	return p
}

func killedBySignal(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	ws, ok := exit.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}

func (e env) runSender(kill string) bool {
	e.t.Helper()
	err := e.cmd("sender", kill).Run()
	if killedBySignal(err) {
		return true
	}
	if err != nil {
		e.t.Fatalf("sender: %v", err)
	}
	return false
}

func runScenario(t *testing.T, exe string, sc scenario) {
	ctx := context.Background()
	sock, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	e := env{t: t, exe: exe, dir: t.TempDir(), socket: filepath.Join(sock, "b")}
	e.senderPath, e.recPath = filepath.Join(e.dir, "a.db"), filepath.Join(e.dir, "b.db")
	for path, mk := range map[string]func() (runtime.Provision, error){
		e.senderPath: func() (runtime.Provision, error) { return SenderProvision(texts) },
		e.recPath:    func() (runtime.Provision, error) { return ReceiverProvision(len(texts)) },
	} {
		p, err := mk()
		if err != nil {
			t.Fatal(err)
		}
		s, err := runtime.Create(ctx, path, p, runtime.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	filter := sc.boundary + "/" + sc.phase
	bKill, aKill := "", ""
	if sc.kill == "B" {
		bKill = filter
	}
	if sc.kill == "A" {
		aKill = filter
	}
	rec := e.startReceiver(bKill)
	killedA := e.runSender(aKill)
	if killedA != (sc.kill == "A") {
		t.Fatalf("sender killed=%v", killedA)
	}
	if sc.kill == "B" {
		select {
		case err := <-rec.done:
			if !killedBySignal(err) {
				t.Fatalf("receiver was not killed: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("receiver was not killed")
		}
		rec = e.startReceiver("")
	}
	// Recovery: A is run twice more with B up. Neither run may resend.
	for i := 0; i < 2; i++ {
		if e.runSender("") {
			t.Fatal("unexpected kill")
		}
	}
	got, err := Reconcile(ctx, e.senderPath, runtime.DefaultLimits(), func(ctx context.Context, key string) (bool, error) { return Lookup(ctx, e.socket, key) })
	if err != nil {
		t.Fatal(err)
	}
	_ = rec.stdin.Close()
	if err := <-rec.done; err != nil {
		t.Fatalf("receiver exit: %v", err)
	}
	check(t, e, sc, got)
}

func check(t *testing.T, e env, sc scenario, got []Classification) {
	ctx := context.Background()
	sends, err := Sends(ctx, e.senderPath, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	keys, err := AdmittedKeys(ctx, e.recPath, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	received := receivedCounts(t, e.dir)
	mine := map[string]bool{}
	for _, s := range sends {
		mine[s.Key] = true
		// C1: A transmitted each send at most once, across every restart.
		if received[s.Key] > 1 {
			t.Errorf("C1: %s transmitted %d times", s.Key, received[s.Key])
		}
		// C3: a recorded admission is backed by B (no invented receipt).
		if s.Recorded && s.Disposition == "validated" && keys[s.Key] != 1 {
			t.Errorf("C3: %s recorded admitted, B holds %d", s.Key, keys[s.Key])
		}
	}
	// C2: B admitted each key at most once, and only keys A sent.
	for k, n := range keys {
		if n != 1 || !mine[k] {
			t.Errorf("C2: key %s admitted %d times, sent by A %v", k, n, mine[k])
		}
	}
	if len(sends) == 0 {
		t.Fatal("no sends")
	}
	first := sends[0]
	state := "unknown"
	if first.Recorded {
		state = first.Disposition
	}
	if state != sc.firstState {
		t.Errorf("first send %s, want %s", state, sc.firstState)
	}
	// C4: the reconciler's reading of an unknown send matches B.
	if sc.firstState == "unknown" {
		if len(got) != 1 || got[0].Key != first.Key || got[0].AtPeer != sc.atPeer {
			t.Errorf("C4: reconcile %+v, want %s", got, sc.atPeer)
		}
		if len(sends) != 1 {
			t.Errorf("A advanced past an unknown send: %+v", sends)
		}
	} else if len(got) != 0 {
		t.Errorf("reconcile %+v, want none", got)
	}
	// C5: both stores replay, and the statuses follow the first send's state.
	a, b := replayStatus(t, e.senderPath), replayStatus(t, e.recPath)
	wantA, wantB := "succeeded", "succeeded"
	if sc.firstState == "unknown" {
		wantA, wantB = "open", "open"
	}
	if a != wantA || b != wantB {
		t.Errorf("C5: sender %s receiver %s, want %s %s", a, b, wantA, wantB)
	}
	t.Logf("sends=%d admitted=%d received=%v first=%s reconcile=%+v sender=%s receiver=%s", len(sends), len(keys), received, state, got, a, b)
}

func replayStatus(t *testing.T, path string) string {
	t.Helper()
	rr, err := runtime.Replay(context.Background(), path, runtime.DefaultLimits())
	if err != nil {
		t.Fatalf("replay %s: %v", filepath.Base(path), err)
	}
	return rr.Runs[0].Projection.Status
}

func receivedCounts(t *testing.T, dir string) map[string]int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "received.log"))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]int{}
	}
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line != "" {
			out[line]++
		}
	}
	return out
}

// TestHelperProcess is the child: it runs one role and is not a test.
func TestHelperProcess(t *testing.T) {
	role := os.Getenv("TWOSTORE_ROLE")
	if role == "" {
		t.Skip("child process only")
	}
	ctx := killAt(context.Background(), os.Getenv("TWOSTORE_KILL"))
	dir, socket := os.Getenv("TWOSTORE_DIR"), os.Getenv("TWOSTORE_SOCKET")
	var err error
	switch role {
	case "sender":
		err = sender(ctx, filepath.Join(dir, "a.db"), socket)
	case "receiver":
		err = receiver(ctx, dir, socket)
	default:
		err = fmt.Errorf("role %q", role)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, role+":", err)
		os.Exit(2)
	}
	os.Exit(0)
}

// killAt SIGKILLs this process at the first event matching "boundary/phase".
func killAt(ctx context.Context, filter string) context.Context {
	if filter == "" {
		return ctx
	}
	return boundary.WithObserver(ctx, func(_ context.Context, ev boundary.Event) error {
		if ev.Boundary+"/"+ev.Phase == filter {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
		return nil
	})
}

func sender(ctx context.Context, path, socket string) error {
	s, err := runtime.Open(ctx, path, runtime.DefaultLimits())
	if err != nil {
		return err
	}
	defer s.Close()
	_, err = s.Run(ctx, runtime.RunOptions{MaxSteps: 64, MaxDispatch: 64, ExternalTimeout: 2 * time.Second, Adapters: map[string]effects.Adapter{Capability: Peer{Socket: socket}}})
	return err
}

func receiver(ctx context.Context, dir, socket string) error {
	path := filepath.Join(dir, "b.db")
	s, err := runtime.Open(ctx, path, runtime.DefaultLimits())
	if err != nil {
		return err
	}
	defer s.Close()
	log, err := os.OpenFile(filepath.Join(dir, "received.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	_ = os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	srv := &Server{Store: s, Path: path, Limits: runtime.DefaultLimits(), Received: func(id string) {
		// Synced before admission, so a later kill cannot lose the count.
		_, _ = log.WriteString(id + "\n")
		_ = log.Sync()
	}}
	serveCtx, cancel := context.WithCancel(ctx)
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
	fmt.Println("ready")
	return srv.Serve(serveCtx, ln)
}
