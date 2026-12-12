//go:build integration

package executor

// Phase 4E R1 assumes that an owner epoch ends only after its transports
// return: "a later owner never sends gated work" says nothing about a call that
// outlives its owner. This executor joins every admitted call before Close
// releases the owner lock, so a later owner, and therefore a release, cannot
// exist while a call that ignores cancellation is still running. The runtime
// abandons such calls after a grace and keeps the lock instead (alan
// FR-20261212-1, failure-recovery audit 2026-12-12).

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JakeFAU/alan-research/effects"
)

func TestReleaseWaitsForContextIgnoringCall(t *testing.T) {
	path, id := releaseFixture(t, false)
	s := openRelease(t, path)
	started, unblock := make(chan struct{}), make(chan struct{})
	var sends atomic.Int64
	stuck := callbackAdapter{execute: func(_ context.Context, p effects.Prepared) effects.Candidate {
		close(started)
		<-unblock // ignores ctx
		sends.Add(1)
		return effects.Candidate{ID: p.Request.ID, Key: p.Request.Key, Disposition: "unknown"}
	}}
	ran := make(chan error, 1)
	go func() {
		_, err := s.Run(t.Context(), RunOptions{MaxSteps: 20, MaxDispatch: 20, ExternalTimeout: 20 * time.Millisecond, Adapters: map[string]effects.Adapter{"model": stuck}})
		ran <- err
	}()
	<-started
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	time.Sleep(200 * time.Millisecond) // well past the call's timeout
	select {
	case err := <-closed:
		close(unblock)
		t.Fatalf("Close returned while a gated call was still running: %v", err)
	default:
	}
	if later, err := Open(t.Context(), path, DefaultLimits()); !errors.Is(err, ErrLocked) {
		if err == nil {
			later.Close()
		}
		close(unblock)
		t.Fatalf("a later owner opened while the gating owner's call was running: %v", err)
	}
	close(unblock)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	<-ran
	later := openRelease(t, path)
	defer later.Close()
	basis, err := later.UnknownBasis(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = later.ReleaseUnknown(t.Context(), basis, "operator"); err != nil {
		t.Fatalf("release after the call returned: %v", err)
	}
	if n := sends.Load(); n != 1 {
		t.Fatalf("sends=%d, want the one send that preceded the release", n)
	}
}
