package consumer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/Bourne-Intelligence-Group/alan/runtime"
	"github.com/Bourne-Intelligence-Group/alan/schema"
)

// These tests abuse peer settlement on purpose, to see how much of an external
// settlement it already does. The route names a "store" that does not exist:
// its namespace is a hash of a provider account. Nothing in ALAN notices.
var fakePeer = runtime.PeerRoute{Namespace: digest("seats.example|account 1"), Subject: "seats.example", Obligation: "book"}

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func routed(p *runtime.Provision) {
	p.PeerSettlement = true
	p.PeerRoutes = map[string]runtime.PeerRoute{"booking": fakePeer}
}

// statement turns the provider's word into a peer's statement. Attempt is
// copied from the basis: the provider never said anything about it.
func statement(t testing.TB, b runtime.ReleaseBasis, s *runtime.Store, id, seat string) runtime.PeerStatement {
	t.Helper()
	key, err := originalKey(`[2,"`+s.Namespace()+`","x"]`, b.Operation)
	if err != nil {
		t.Fatal(err)
	}
	return runtime.PeerStatement{Issuer: fakePeer.Namespace, Key: key, Answer: runtime.PeerAdmitted, Subject: fakePeer.Subject, Obligation: fakePeer.Obligation,
		Attempt: b.GateEpoch, Payload: map[string]schema.Value{"booking_id": schema.Text(id), "seat": schema.Text(seat)}}
}

func lost(t testing.TB) (*provider, string) {
	p := newProvider(t)
	p.loseReply = true
	path := create(t, plain(), routed)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	return p, path
}

// A1. The mechanism fits: the unprepared program of C1 gets its real result.
func TestAdoptionSettlesAnUnpreparedProgram(t *testing.T) {
	p, path := lost(t)
	s := open(t, path)
	b := unknown(t, s)
	st := statement(t, b, s, "bk-1", "A1")
	if held, ok := p.find(st.Key); !ok || held.ID != "bk-1" {
		t.Fatalf("the provider does not hold the rebuilt key: %+v", held)
	}
	for range 2 { // a duplicate returns the first adoption
		if _, err := s.AdoptStatement(ctx, b, st); err != nil {
			t.Fatal(err)
		}
	}
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "booked", 1, 1, 1)
	if r := replayInert(t, path, p); r.Contested != 0 {
		t.Fatal("contested")
	}
}

// A2. The mechanism does not fit: what it accepts and what it cannot say.
func TestAdoptionAcceptsAnInventedReceipt(t *testing.T) {
	p := newProvider(t)
	p.loseFirst = true // nothing was ever booked
	path := create(t, plain(), routed)
	s := open(t, path)
	finish(t, s, p)
	s.Close()
	s = open(t, path)
	b := unknown(t, s)
	if _, err := s.AdoptStatement(ctx, b, statement(t, b, s, "typed by hand", "Z9")); err != nil {
		t.Fatal(err)
	}
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "booked", 0, 1, 1) // a confirmation for no booking
	if r := replayInert(t, path, p); r.Contested != 0 {
		t.Fatal("contested")
	}
}

// A3. Contradictory and stale evidence, and evidence about another call.
func TestAdoptionConflictsAndStaleEvidence(t *testing.T) {
	p, path := lost(t)
	s := open(t, path)
	b := unknown(t, s)
	good := statement(t, b, s, "bk-1", "A1")
	other := good
	other.Key = `[2,"` + s.Namespace() + `","another"]`
	if _, err := s.AdoptStatement(ctx, b, other); !errors.Is(err, runtime.ErrAdoptionRefused) {
		t.Fatalf("other key: %v", err)
	}
	old := b
	old.GateEpoch++
	if _, err := s.AdoptStatement(ctx, old, good); err == nil {
		t.Fatal("wrong basis accepted")
	}
	if _, err := s.AdoptStatement(ctx, b, good); err != nil {
		t.Fatal(err)
	}
	void := runtime.PeerStatement{Issuer: good.Issuer, Key: good.Key, Answer: runtime.PeerFenced}
	if _, err := s.AdoptStatement(ctx, b, void); !errors.Is(err, runtime.ErrAdoptionConflict) {
		t.Fatalf("contradiction: %v", err)
	}
	finish(t, s, p)
	s.Close()
	want(t, path, p, "succeeded", "booked", 1, 1, 1)
	if r := replayInert(t, path, p); r.Contested != 1 {
		t.Fatalf("contested=%d", r.Contested)
	}
}

// A4. Many reconcilers at once: one owner, one settlement, the rest contest.
func TestConcurrentAdoption(t *testing.T) {
	p, path := lost(t)
	s := open(t, path)
	if _, err := runtime.Open(ctx, path, runtime.DefaultLimits()); !errors.Is(err, runtime.ErrLocked) {
		t.Fatalf("second process: %v", err)
	}
	b := unknown(t, s)
	var wg sync.WaitGroup
	var mu sync.Mutex
	settled, contested := 0, 0
	seen := map[string]bool{}
	for i := range 16 {
		wg.Go(func() {
			seat := []string{"A1", "B2"}[i%2]
			a, err := s.AdoptStatement(ctx, b, statement(t, b, s, "bk-1", seat))
			mu.Lock()
			defer mu.Unlock()
			seen[a.Statement.Payload["seat"].Text] = true
			switch {
			case err == nil:
				settled++
			case errors.Is(err, runtime.ErrAdoptionConflict):
				contested++
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	s.Close()
	if settled != 8 || contested != 8 || len(seen) != 1 {
		t.Fatalf("settled=%d contested=%d winners=%v", settled, contested, seen)
	}
	replayInert(t, path, p)
}

// TestHelperReconcile is the process that TestKilledReconciler kills.
func TestHelperReconcile(t *testing.T) {
	path := os.Getenv("RECONCILE_STORE")
	if path == "" {
		t.Skip("helper")
	}
	s := open(t, path)
	bases, err := s.UnknownBases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bases {
		if _, err := s.AdoptStatement(ctx, b, statement(t, b, s, "bk-1", "A1")); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
}

// A5. SIGKILL at random moments of a reconciliation. Budget: 60 kills.
func TestKilledReconciler(t *testing.T) {
	helper := func(path string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperReconcile$")
		cmd.Env = append(os.Environ(), "RECONCILE_STORE="+path)
		return cmd
	}
	_, path := lost(t)
	start := time.Now()
	if err := helper(path).Run(); err != nil {
		t.Fatal(err)
	}
	whole := time.Since(start) // how long an undisturbed reconciler takes
	before, after := 0, 0
	for i := range 60 {
		p, path := lost(t)
		cmd := helper(path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(rand.N(whole * 5 / 4))
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		replayInert(t, path, p)
		in, err := runtime.Inspect(ctx, path, runtime.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		switch len(in.PeerAdoptions) {
		case 0:
			before++
		case 1:
			after++
		default:
			t.Fatalf("kill %d: %d adoptions", i, len(in.PeerAdoptions))
		}
		s := open(t, path)
		if bases, err := s.UnknownBases(ctx); err != nil {
			t.Fatal(err)
		} else if len(bases) == 1 {
			if _, err := s.AdoptStatement(ctx, bases[0], statement(t, bases[0], s, "bk-1", "A1")); err != nil {
				t.Fatal(err)
			}
		}
		finish(t, s, p)
		s.Close()
		if st, out := outcome(t, path); st != "succeeded" || out != "booked" {
			t.Fatalf("kill %d: %s %s", i, st, out)
		}
		if b, n, e, _ := p.count(); b != 1 || n != 1 || e != 1 {
			t.Fatalf("kill %d: bookings=%d requests=%d emails=%d", i, b, n, e)
		}
	}
	t.Logf("killed before the settlement was retained: %d, after: %d", before, after)
	if before == 0 || after == 0 {
		t.Fatal("the kills covered only one side of the commit")
	}
}
