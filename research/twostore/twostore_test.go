package twostore

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
	"github.com/JakeFAU/alan-research/schema"
)

// rig runs B in-process. The process tests in process_test.go put each store
// in its own process and kill one of them.
type rig struct {
	t            *testing.T
	dir, socket  string
	senderPath   string
	receiverPath string
	b            *runtime.Store
	srv          *Server
	cancel       context.CancelFunc
	done         chan error
	mu           sync.Mutex
	received     map[string]int
}

func newRig(t *testing.T, texts []string) *rig {
	t.Helper()
	ctx := context.Background()
	// A unix socket path must stay short, so it does not live in t.TempDir.
	sock, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	r := &rig{t: t, dir: t.TempDir(), socket: filepath.Join(sock, "b"), received: map[string]int{}}
	r.senderPath = filepath.Join(r.dir, "a.db")
	r.receiverPath = filepath.Join(r.dir, "b.db")
	pa, err := SenderProvision(texts)
	if err != nil {
		t.Fatal(err)
	}
	a, err := runtime.Create(ctx, r.senderPath, pa, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	pb, err := ReceiverProvision(len(texts))
	if err != nil {
		t.Fatal(err)
	}
	if r.b, err = runtime.Create(ctx, r.receiverPath, pb, runtime.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	r.srv = &Server{Store: r.b, Path: r.receiverPath, Limits: runtime.DefaultLimits(), Received: func(id string) {
		r.mu.Lock()
		r.received[id]++
		r.mu.Unlock()
	}}
	return r
}

func (r *rig) start() {
	ln, err := net.Listen("unix", r.socket)
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan error, 1)
	go func() { r.done <- r.srv.Serve(ctx, ln) }()
	r.t.Cleanup(r.stop)
}

func (r *rig) stop() {
	if r.cancel == nil {
		return
	}
	r.cancel()
	if err := <-r.done; err != nil {
		r.t.Error(err)
	}
	r.cancel = nil
	r.b.Close()
}

func (r *rig) runSender(timeout time.Duration) runtime.RunReport {
	r.t.Helper()
	ctx := context.Background()
	a, err := runtime.Open(ctx, r.senderPath, runtime.DefaultLimits())
	if err != nil {
		r.t.Fatal(err)
	}
	defer a.Close()
	rep, err := a.Run(ctx, runtime.RunOptions{MaxSteps: 64, MaxDispatch: 64, ExternalTimeout: timeout, Adapters: map[string]effects.Adapter{Capability: Peer{Socket: r.socket}}})
	if err != nil {
		r.t.Fatal(err)
	}
	return rep
}

func (r *rig) count(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.received[key]
}

func status(t *testing.T, path string) string {
	t.Helper()
	rr, err := runtime.Replay(context.Background(), path, runtime.DefaultLimits())
	if err != nil {
		t.Fatalf("replay %s: %v", filepath.Base(path), err)
	}
	if len(rr.Runs) != 1 {
		t.Fatalf("runs %+v", rr.Runs)
	}
	return rr.Runs[0].Projection.Status
}

func lookupIn(r *rig) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, key string) (bool, error) { return Lookup(ctx, r.socket, key) }
}

// W1: with no fault, each of A's sends is transmitted once and admitted once,
// under A's external key, and both stores replay to success.
func TestBaselineEachSendAdmittedOnce(t *testing.T) {
	r := newRig(t, []string{"hello", "world"})
	r.start()
	rep := r.runSender(2 * time.Second)
	if len(rep.OpenRuns) != 0 || len(rep.UnknownAdapters) != 0 {
		t.Fatalf("sender report %+v", rep)
	}
	sends, err := Sends(context.Background(), r.senderPath, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	r.stop()
	keys, err := AdmittedKeys(context.Background(), r.receiverPath, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(sends) != 2 || len(keys) != 2 {
		t.Fatalf("sends %+v keys %v", sends, keys)
	}
	for _, s := range sends {
		if !s.Recorded || s.Disposition != "validated" || keys[s.Key] != 1 || r.count(s.Key) != 1 {
			t.Fatalf("send %+v admitted %d received %d", s, keys[s.Key], r.count(s.Key))
		}
	}
	if a, b := status(t, r.senderPath), status(t, r.receiverPath); a != "succeeded" || b != "succeeded" {
		t.Fatalf("sender %s receiver %s", a, b)
	}
}

// W2: a refused dial is known not sent. A records connect_failed, B holds
// nothing and nothing was transmitted.
func TestRefusedDialIsKnownNotSent(t *testing.T) {
	r := newRig(t, []string{"hello"})
	rep := r.runSender(2 * time.Second)
	if len(rep.UnknownAdapters) != 0 || len(rep.OpenRuns) != 0 {
		t.Fatalf("report %+v", rep)
	}
	sends, err := Sends(context.Background(), r.senderPath, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(sends) != 1 || sends[0].Disposition != "connect_failed" {
		t.Fatalf("sends %+v", sends)
	}
	r.b.Close()
	if keys, _ := AdmittedKeys(context.Background(), r.receiverPath, runtime.DefaultLimits()); len(keys) != 0 {
		t.Fatalf("keys %v", keys)
	}
	if s := status(t, r.senderPath); s != "failed" {
		t.Fatalf("sender %s", s)
	}
}

// W4: absence at B does not settle a send. B holds A's request past A's
// timeout, so A records nothing and the outcome is unknown. Asked then, B has
// no admission under the key. B then admits the same request. A reconciler
// that settled "not applied" on the first reading would have been wrong, and
// a sender that resent on it would have produced a second admission.
func TestAbsenceIsNotSettlement(t *testing.T) {
	r := newRig(t, []string{"hello"})
	release := make(chan struct{})
	held := make(chan string, 1)
	r.srv.Hold = func(ctx context.Context, id string) {
		held <- id
		<-release
	}
	r.start()
	rep := r.runSender(200 * time.Millisecond)
	if len(rep.UnknownAdapters) != 1 || len(rep.OpenRuns) != 1 {
		t.Fatalf("sender report %+v", rep)
	}
	key := <-held
	ctx := context.Background()
	first, err := Reconcile(ctx, r.senderPath, runtime.DefaultLimits(), lookupIn(r))
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].Key != key || first[0].AtPeer != "absent" {
		t.Fatalf("first reading %+v", first)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	var second []Classification
	for {
		if second, err = Reconcile(ctx, r.senderPath, runtime.DefaultLimits(), lookupIn(r)); err != nil {
			t.Fatal(err)
		}
		if second[0].AtPeer == "admitted" || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if second[0].AtPeer != "admitted" {
		t.Fatalf("second reading %+v", second)
	}
	// A still holds no result: reconciliation wrote nothing, and a rerun of A
	// neither resends nor settles the send.
	again := r.runSender(200 * time.Millisecond)
	if len(again.UnknownAdapters) != 1 || r.count(key) != 1 {
		t.Fatalf("rerun %+v received %d", again, r.count(key))
	}
	r.stop()
	if a, b := status(t, r.senderPath), status(t, r.receiverPath); a == "succeeded" || b != "succeeded" {
		t.Fatalf("sender %s receiver %s", a, b)
	}
}

// W3: B's admission is keyed on A's operation identity. The same request
// delivered twice is admitted once and both replies agree; a different text
// under the same key is refused, so B never takes payload equality as identity.
func TestRedeliveryIsAdmittedOnce(t *testing.T) {
	r := newRig(t, []string{"hello", "world"})
	r.start()
	ctx := context.Background()
	p := Peer{Socket: r.socket}
	req := effects.Request{ID: "op", Key: "k1", Payload: map[string]schema.Value{"text": schema.Text("hello")}}
	prepared, err := p.Prepare(req)
	if err != nil {
		t.Fatal(err)
	}
	first, second := p.Execute(ctx, prepared), p.Execute(ctx, prepared)
	if first.Disposition != "validated" || !first.Payload["admitted"].Flag || second.Disposition != first.Disposition || second.Payload["admitted"] != first.Payload["admitted"] {
		t.Fatalf("first %+v second %+v", first, second)
	}
	req.Payload = map[string]schema.Value{"text": schema.Text("other")}
	if prepared, err = p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	if c := p.Execute(ctx, prepared); c.Disposition != "unknown" || c.Response == "" {
		t.Fatalf("conflicting redelivery %+v", c)
	}
	r.stop()
	keys, err := AdmittedKeys(ctx, r.receiverPath, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys["k1"] != 1 || r.count("k1") != 3 {
		t.Fatalf("keys %v received %d", keys, r.count("k1"))
	}
	if _, err = runtime.Replay(ctx, r.receiverPath, runtime.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
}
