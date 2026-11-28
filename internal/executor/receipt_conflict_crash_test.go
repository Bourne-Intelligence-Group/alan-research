//go:build integration

package executor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"syscall"
	"testing"

	"github.com/mattn/go-sqlite3"
)

// The writer creates the store and dies either inside SQLite's commit hook or
// after the recorder acknowledges the conflict. ALAN_CONFLICT_CRASH_WRITER can
// select this test binary built with another SQLite binding.
func TestReceiptConflictCrash(t *testing.T) {
	ctx := t.Context()
	id := identity("client", 1, 1, 0)
	if path := os.Getenv("ALAN_CONFLICT_CRASH_DB"); path != "" {
		version, err := strconv.Atoi(os.Getenv("ALAN_CONFLICT_CRASH_VERSION"))
		if err != nil {
			t.Fatal(err)
		}
		seedReceiptConflictCrash(t, path, version, id)
		s, err := Open(ctx, path, DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		a, err := loadExternalAttempt(ctx, s.conn, id)
		if err != nil {
			t.Fatal(err)
		}
		loser := receiptFor(a.Request)
		loser.Total = 10
		kill := func() {
			if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
				panic(err)
			}
			// Darwin can return from Kill before delivering the signal.
			select {}
		}
		if os.Getenv("ALAN_CONFLICT_CRASH_CUT") == "precommit" {
			if err := s.conn.Raw(func(c any) error {
				c.(*sqlite3.SQLiteConn).RegisterCommitHook(func() int { kill(); return 1 })
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			t.Fatalf("survived the commit hook: %v", s.recordExternalReceipt(ctx, a, loser))
		}
		if err := s.recordExternalReceipt(ctx, a, loser); !errors.Is(err, ErrConflict) {
			t.Fatalf("recorder returned %v before crash", err)
		}
		kill()
		return
	}

	writer := os.Getenv("ALAN_CONFLICT_CRASH_WRITER")
	if writer == "" {
		writer = os.Args[0]
	}
	for _, version := range []int{3, 4, 5, 17, 18} {
		for _, cut := range []string{"precommit", "acknowledged"} {
			t.Run(fmt.Sprintf("v%d/%s", version, cut), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "effect.sqlite")
				cmd := exec.CommandContext(ctx, writer, "-test.run=^TestReceiptConflictCrash$")
				cmd.Env = append(os.Environ(), "ALAN_CONFLICT_CRASH_DB="+path, "ALAN_CONFLICT_CRASH_CUT="+cut,
					"ALAN_CONFLICT_CRASH_VERSION="+strconv.Itoa(version))
				out, err := cmd.CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatalf("child was not killed at %s: %v\n%s", cut, err, out)
				}
				beforeRead := receiptCrashFileDigests(t, path)
				replayed, err := Replay(ctx, path, DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				if receiptCrashFileDigests(t, path) != beforeRead {
					t.Fatal("replay changed the database or its WAL")
				}
				seen, err := Inspect(ctx, path, DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				if receiptCrashFileDigests(t, path) != beforeRead {
					t.Fatal("inspection changed the database or its WAL")
				}
				wantVersion := version
				if cut == "acknowledged" {
					wantVersion = version + 3
					if version == 17 || version == 18 {
						wantVersion = version + 2
					}
					if len(replayed.ReceiptEvidence) != 1 || replayed.ReceiptEvidence[0].IntentID != id ||
						replayed.ReceiptEvidence[0].State != "conflict" || len(seen.Tables["receipt_conflicts"]) != 1 {
						t.Fatalf("lost acknowledged conflict: %+v", replayed.ReceiptEvidence)
					}
				} else if _, exists := seen.Tables["receipt_conflicts"]; exists || len(replayed.ReceiptEvidence) != 0 {
					t.Fatal("uncommitted conflict survived the crash")
				}
				if got := seen.Tables["metadata"][0]["schema_version"]; got != int64(wantVersion) {
					t.Fatalf("physical format %v, want %d", got, wantVersion)
				}
				s, err := Open(ctx, path, DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				// No server is listening. Recovery must settle and select the first receipt.
				if _, err := s.Run(ctx, RunOptions{MaxSteps: 8, MaxDispatch: 8}); err != nil {
					t.Fatal(err)
				}
				run := current(t, s, "client")
				if run.Projection.Status != "succeeded" || run.Projection.Data["total"] != Int(5) ||
					count(t, s, "settlements") != 1 {
					t.Fatalf("recovered continuation: %+v", run.Projection)
				}
				again, err := Replay(ctx, path, DefaultLimits())
				if err != nil || !reflect.DeepEqual(again.ReceiptEvidence, replayed.ReceiptEvidence) {
					t.Fatalf("settlement altered receipt evidence: %+v, %v", again.ReceiptEvidence, err)
				}
			})
		}
	}
}

func seedReceiptConflictCrash(t *testing.T, path string, version int, id string) {
	t.Helper()
	ctx := t.Context()
	p := externalProvision(t, "http://127.0.0.1:1", "non-idempotent")
	if version >= 4 {
		client := RunID{"client", 1}
		protocol := compositionProtocolVersion
		if version >= 17 {
			protocol = compositionDrainProtocolVersion
		}
		p.Composition = &compositionProvision{Version: protocol, Roots: []compositionRoot{{
			Run: client, Members: []RunID{client}, Limits: compositionLimits{MaxEffects: 1, MaxInFlight: 1},
		}}}
	}
	if version == 5 || version == 18 {
		p.Reconciliation = &ReconciliationProfile{}
	}
	s, err := Create(ctx, path, p, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, current(t, s, "client").Authority(), ""); err != nil {
		t.Fatal(err)
	}
	a, _, err := s.prepareExternal(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.recordExternalReceipt(ctx, a, receiptFor(a.Request)); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func receiptCrashFileDigests(t *testing.T, path string) [2][sha256.Size]byte {
	t.Helper()
	var digests [2][sha256.Size]byte
	for i, name := range []string{path, path + "-wal"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) == 0 {
			t.Fatalf("empty crash artifact: %s", name)
		}
		digests[i] = sha256.Sum256(data)
	}
	return digests
}
