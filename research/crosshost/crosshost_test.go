package crosshost

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/runtime"
)

// rig runs B in-process behind a fault proxy. A is opened for each run and
// closed after it, so every run is a new owner epoch.
type rig struct {
	t                   *testing.T
	dir                 string
	senderPath, recPath string
	limits              runtime.Limits
	b                   *runtime.Store
	srv                 *Server
	bAddr               string
	proxy               *Proxy
	addr                string // the proxy: A and the driver talk to B through it
	cancel              context.CancelFunc
	done                chan error

	mu       sync.Mutex
	accepted []string // texts B's run accepted, logged outside B's store
}

type rigOptions struct {
	texts     []string
	attempts  int
	identical bool
	mode      FenceMode
	backup    bool
	slots     int // B's receive slots; default texts × attempts
}

func newRig(t *testing.T, o rigOptions) *rig {
	t.Helper()
	ctx := context.Background()
	r := &rig{t: t, dir: t.TempDir(), limits: runtime.DefaultLimits()}
	r.senderPath, r.recPath = filepath.Join(r.dir, "a.db"), filepath.Join(r.dir, "b.db")
	pa, err := SenderProvision(o.texts, o.attempts, o.identical)
	if err != nil {
		t.Fatal(err)
	}
	a, err := runtime.Create(ctx, r.senderPath, pa, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	slots := o.slots
	if slots == 0 {
		slots = len(o.texts) * o.attempts
	}
	pb, err := ReceiverProvision(slots)
	if err != nil {
		t.Fatal(err)
	}
	b, err := runtime.Create(ctx, r.recPath, pb, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	if o.backup {
		copyFile(t, r.recPath, r.recPath+".backup")
	}
	r.srv = &Server{Path: r.recPath, Limits: r.limits, Mode: o.mode, Sidecar: filepath.Join(r.dir, "fences.json"), Accepted: func(_, text string) {
		r.mu.Lock()
		r.accepted = append(r.accepted, text)
		r.mu.Unlock()
	}}
	r.startB()
	r.proxy = &Proxy{Target: r.bAddr}
	if r.addr, err = r.proxy.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.proxy.Close(); r.stopB() })
	return r
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) startB() {
	var err error
	if r.b, err = runtime.Open(context.Background(), r.recPath, r.limits); err != nil {
		r.t.Fatal(err)
	}
	r.srv.Store = r.b
	addr := "127.0.0.1:0"
	if r.bAddr != "" {
		addr = r.bAddr // a restarted B keeps its address
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		r.t.Fatal(err)
	}
	r.bAddr = ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan error, 1)
	go func() { r.done <- r.srv.Serve(ctx, ln) }()
}

func (r *rig) stopB() {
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

// restoreB stops B, restores its store from the backup taken at creation, and
// restarts it at the same address.
func (r *rig) restoreB() {
	r.stopB()
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(r.recPath + suffix)
	}
	copyFile(r.t, r.recPath+".backup", r.recPath)
	r.startB()
}

func (r *rig) runA() runtime.RunReport {
	r.t.Helper()
	ctx := context.Background()
	a, err := runtime.Open(ctx, r.senderPath, r.limits)
	if err != nil {
		r.t.Fatal(err)
	}
	defer a.Close()
	rep, err := a.Run(ctx, runtime.RunOptions{MaxSteps: 256, MaxDispatch: 64, ExternalTimeout: 300 * time.Millisecond, Adapters: map[string]effects.Adapter{Capability: Peer{Addr: r.addr}}})
	if err != nil {
		r.t.Fatal(err)
	}
	return rep
}

func (r *rig) settle(p Policy) []Claim {
	r.t.Helper()
	c, err := Settle(context.Background(), r.senderPath, r.limits, p, r.addr)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *rig) acceptedCount(text string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, t := range r.accepted {
		if t == text {
			n++
		}
	}
	return n
}

// keyOf returns the key of A's send with the given attempt number.
func (r *rig) keyOf(attempt int64) string {
	r.t.Helper()
	sends, err := Sends(context.Background(), r.senderPath, r.limits)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range sends {
		if s.Attempt == attempt {
			return s.Key
		}
	}
	r.t.Fatalf("no send with attempt %d in %+v", attempt, sends)
	return ""
}

func (r *rig) status(path string) string {
	r.t.Helper()
	rr, err := runtime.Replay(context.Background(), path, r.limits)
	if err != nil {
		r.t.Fatalf("replay %s: %v", filepath.Base(path), err)
	}
	return rr.Runs[0].Projection.Status
}

// first returns a plan that applies f to the first send it sees and passes
// everything else.
func first(f Fault) func(op, key string) Fault {
	var once sync.Once
	return func(op, key string) Fault {
		out := Pass
		if op == "send" {
			once.Do(func() { out = f })
		}
		return out
	}
}

// X1: with no fault, the message is admitted once and both stores succeed.
func TestBaseline(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3})
	if rep := r.runA(); len(rep.OpenRuns) != 0 {
		t.Fatalf("report %+v", rep)
	}
	if n := r.acceptedCount("hello"); n != 1 {
		t.Fatalf("accepted %d", n)
	}
	if s := r.status(r.senderPath); s != "succeeded" {
		t.Fatalf("sender %s", s)
	}
}

// X2 (selected design, today's code): the first send is held behind a
// partition until after A gave up. The driver fences the key; B answers
// fenced; the driver releases the await and A retries under a fresh key.
// When the partition heals, the original arrives and B refuses it. The
// message is accepted exactly once.
func TestFenceMakesLateArrivalHarmless(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3})
	r.proxy.Plan = first(Hold)
	if rep := r.runA(); len(rep.UnknownAdapters) != 1 {
		t.Fatalf("first run %+v", rep)
	}
	claims := r.settle(PolicyFence)
	if len(claims) != 1 || claims[0].AtPeer != Fenced || !claims[0].Released {
		t.Fatalf("claims %+v", claims)
	}
	if rep := r.runA(); len(rep.OpenRuns) != 0 {
		t.Fatalf("retry run %+v", rep)
	}
	if n := r.proxy.Heal(context.Background()); n != 1 {
		t.Fatalf("healed %d", n)
	}
	rows, err := Admissions(context.Background(), r.recPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[r.keyOf(1)].State(); got != Fenced {
		t.Fatalf("original key at B: %s", got)
	}
	if got := rows[r.keyOf(2)].State(); got != Admitted {
		t.Fatalf("retry key at B: %s", got)
	}
	if n := r.acceptedCount("hello"); n != 1 {
		t.Fatalf("accepted %d times", n)
	}
	r.stopB()
	if a := r.status(r.senderPath); a != "succeeded" {
		t.Fatalf("sender %s", a)
	}
	r.status(r.recPath) // B replays with the fence row
}

// X3 (rejected, model F3): the same schedule with a read-only lookup. B says
// absent, the driver treats that as not applied, and A retries. The original
// then arrives and is admitted: a duplicate, and a contradicted claim. The
// test passes when the counterexample occurs.
func TestLookupAbsenceDuplicates(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3})
	r.proxy.Plan = first(Hold)
	r.runA()
	claims := r.settle(PolicyLookup)
	if len(claims) != 1 || claims[0].AtPeer != Absent || !claims[0].NotApplied {
		t.Fatalf("claims %+v", claims)
	}
	r.runA()
	r.proxy.Heal(context.Background())
	rows, err := Admissions(context.Background(), r.recPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[claims[0].Key].State(); got != Admitted {
		t.Fatalf("counterexample did not occur: claimed key at B is %s", got)
	}
	if n := r.acceptedCount("hello"); n != 2 {
		t.Fatalf("counterexample did not occur: accepted %d times", n)
	}
}

// X4 (rejected, model F2): release every unknown and retry. Same duplicate.
func TestNaiveReleaseDuplicates(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3})
	r.proxy.Plan = first(Hold)
	r.runA()
	r.settle(PolicyRelease)
	r.runA()
	r.proxy.Heal(context.Background())
	if n := r.acceptedCount("hello"); n != 2 {
		t.Fatalf("counterexample did not occur: accepted %d times", n)
	}
}

// X5 (the adoption gap, model F7): B admitted, the reply was lost. The fence
// answers admitted, which is final, but A has no way to record it. A's run
// stays open at the await however often it runs. Nothing is duplicated.
func TestAdmittedCannotBeAdopted(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3})
	r.proxy.Plan = first(DropReply)
	r.runA()
	for i := 0; i < 2; i++ {
		claims := r.settle(PolicyFence)
		if len(claims) != 1 || claims[0].AtPeer != Admitted || claims[0].Released {
			t.Fatalf("claims %+v", claims)
		}
		if rep := r.runA(); len(rep.OpenRuns) != 1 || len(rep.UnknownAdapters) != 1 {
			t.Fatalf("run %d: %+v", i, rep)
		}
	}
	if n := r.acceptedCount("hello"); n != 1 {
		t.Fatalf("accepted %d", n)
	}
	r.stopB()
	if a := r.status(r.senderPath); a != "open" {
		t.Fatalf("sender %s", a)
	}
}

// X6 (rejected, model F4): a fence kept outside the admission table. B reads
// absence, a held send is admitted, then B writes the fence and answers
// fenced. The driver releases; A retries; the message is accepted twice and
// the claim "not applied" is contradicted by B's own admission.
func TestSidecarFenceRace(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3, mode: FenceSidecar})
	r.proxy.Plan = first(Hold)
	r.runA()
	reached, proceed := make(chan struct{}), make(chan struct{})
	r.srv.Hold = func(_ context.Context, op, _ string) {
		if op == "fence" {
			close(reached)
			<-proceed
		}
	}
	type out struct {
		c   []Claim
		err error
	}
	settled := make(chan out, 1)
	go func() {
		c, err := Settle(context.Background(), r.senderPath, r.limits, PolicyFence, r.addr)
		settled <- out{c, err}
	}()
	<-reached
	if n := r.proxy.Heal(context.Background()); n != 1 {
		t.Fatalf("healed %d", n)
	}
	close(proceed)
	res := <-settled
	if res.err != nil {
		t.Fatal(res.err)
	}
	if len(res.c) != 1 || res.c[0].AtPeer != Fenced || !res.c[0].Released {
		t.Fatalf("claims %+v", res.c)
	}
	r.srv.Hold = nil
	r.runA()
	rows, err := Admissions(context.Background(), r.recPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[res.c[0].Key].State(); got != Admitted {
		t.Fatalf("counterexample did not occur: fenced key at B is %s", got)
	}
	if n := r.acceptedCount("hello"); n != 2 {
		t.Fatalf("counterexample did not occur: accepted %d times", n)
	}
}

// X7 (rejected, model F10): B is restored from a backup. The admission of
// the first send is gone, though B's run already received the message. The
// fence now succeeds, the driver releases, A retries, and B's run receives
// the message a second time. The fence is only as durable as B's store.
func TestRestoreFromBackupBreaksFence(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3, backup: true})
	r.proxy.Plan = first(DropReply)
	r.runA()
	r.restoreB()
	claims := r.settle(PolicyFence)
	if len(claims) != 1 || claims[0].AtPeer != Fenced {
		t.Fatalf("claims %+v", claims)
	}
	r.runA()
	if n := r.acceptedCount("hello"); n != 2 {
		t.Fatalf("counterexample did not occur: accepted %d times", n)
	}
}

// X8 (interaction with Phase 4E R4): when the retry is byte-identical to the
// fenced attempt, the run fence R4 refuses it as unresolved_duplicate, though
// B has proved that the fenced attempt never applied. A release cannot carry
// "not applied", so the program cannot tell the two cases apart. The message
// is never delivered and A's run fails.
func TestIdenticalRetryAfterFenceIsRefused(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 2, identical: true})
	r.proxy.Plan = first(Hold)
	r.runA()
	claims := r.settle(PolicyFence)
	if len(claims) != 1 || claims[0].AtPeer != Fenced {
		t.Fatalf("claims %+v", claims)
	}
	r.runA()
	sends, err := Sends(context.Background(), r.senderPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	if len(sends) != 1 {
		t.Fatalf("the identical retry was sent: %+v", sends)
	}
	if n := r.acceptedCount("hello"); n != 0 {
		t.Fatalf("accepted %d", n)
	}
	r.stopB()
	if a := r.status(r.senderPath); a != "failed" {
		t.Fatalf("sender %s", a)
	}
}

// X9 (finding 7): B refuses a send because its run has closed, and the reply
// is lost. The refusal is retained under the key, so the fence query answers
// refused, which is as final as fenced. The driver settles it as not applied.
func TestRefusedIsFinal(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello", "world"}, attempts: 1, slots: 1})
	sends := 0
	var mu sync.Mutex
	r.proxy.Plan = func(op, _ string) Fault {
		mu.Lock()
		defer mu.Unlock()
		if op != "send" {
			return Pass
		}
		sends++
		if sends == 2 {
			return DropReply
		}
		return Pass
	}
	if rep := r.runA(); len(rep.UnknownAdapters) != 1 {
		t.Fatalf("run %+v", rep)
	}
	claims := r.settle(PolicyFence)
	if len(claims) != 1 || claims[0].AtPeer != Refused || !claims[0].NotApplied || !claims[0].Released {
		t.Fatalf("claims %+v", claims)
	}
	r.runA()
	if n := r.acceptedCount("world"); n != 0 {
		t.Fatalf("accepted %d", n)
	}
	r.stopB()
	if a := r.status(r.senderPath); a != "failed" {
		t.Fatalf("sender %s", a)
	}
}

// X10 (ALN-83, model F8, closes X5): B admitted, the reply was lost. The
// fence answers admitted and the driver adopts it, so the original attempt's
// await binds a validated result and A's run succeeds without a retry.
func TestAdmittedIsAdopted(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 3})
	r.proxy.Plan = first(DropReply)
	r.runA()
	claims := r.settle(PolicyAdopt)
	if len(claims) != 1 || claims[0].AtPeer != Admitted || !claims[0].Adopted || claims[0].Released {
		t.Fatalf("claims %+v", claims)
	}
	if again := r.settle(PolicyAdopt); len(again) != 0 {
		t.Fatalf("adopted send settled twice: %+v", again)
	}
	if rep := r.runA(); len(rep.OpenRuns) != 0 {
		t.Fatalf("run %+v", rep)
	}
	sends, err := Sends(context.Background(), r.senderPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	if len(sends) != 1 || sends[0].Adopted != Admitted || !sends[0].Admitted {
		t.Fatalf("sends %+v", sends)
	}
	if n := r.acceptedCount("hello"); n != 1 {
		t.Fatalf("accepted %d", n)
	}
	r.stopB()
	if a := r.status(r.senderPath); a != "succeeded" {
		t.Fatalf("sender %s", a)
	}
	r.status(r.recPath)
}

// X11 (ALN-83, closes X8): after a fenced answer is adopted as known not
// applied, a byte-identical retry is a new send, not a repeat of a released
// one, so R4 lets it through. When the partition heals, B refuses the held
// original. The message is accepted once and A succeeds.
func TestIdenticalRetryAfterAdoptedFence(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello"}, attempts: 2, identical: true})
	r.proxy.Plan = first(Hold)
	r.runA()
	claims := r.settle(PolicyAdopt)
	if len(claims) != 1 || claims[0].AtPeer != Fenced || !claims[0].Adopted || !claims[0].NotApplied {
		t.Fatalf("claims %+v", claims)
	}
	if rep := r.runA(); len(rep.OpenRuns) != 0 {
		t.Fatalf("retry run %+v", rep)
	}
	if n := r.proxy.Heal(context.Background()); n != 1 {
		t.Fatalf("healed %d", n)
	}
	rows, err := Admissions(context.Background(), r.recPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	sends, err := Sends(context.Background(), r.senderPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	if len(sends) != 2 || rows[sends[0].Key].State() == rows[sends[1].Key].State() {
		t.Fatalf("sends %+v rows %+v", sends, rows)
	}
	if n := r.acceptedCount("hello"); n != 1 {
		t.Fatalf("accepted %d", n)
	}
	r.stopB()
	if a := r.status(r.senderPath); a != "succeeded" {
		t.Fatalf("sender %s", a)
	}
}

// X12 (ALN-83 with X9's schedule): a refused answer is adopted as known not
// applied. The program has one attempt, so it fails honestly.
func TestRefusedIsAdoptedAsNotApplied(t *testing.T) {
	r := newRig(t, rigOptions{texts: []string{"hello", "world"}, attempts: 1, slots: 1})
	sends := 0
	var mu sync.Mutex
	r.proxy.Plan = func(op, _ string) Fault {
		mu.Lock()
		defer mu.Unlock()
		if op != "send" {
			return Pass
		}
		sends++
		if sends == 2 {
			return DropReply
		}
		return Pass
	}
	r.runA()
	claims := r.settle(PolicyAdopt)
	if len(claims) != 1 || claims[0].AtPeer != Refused || !claims[0].Adopted {
		t.Fatalf("claims %+v", claims)
	}
	r.runA()
	r.stopB()
	if a := r.status(r.senderPath); a != "failed" {
		t.Fatalf("sender %s", a)
	}
}
