package executor

// Phase 2E E5 migration tests (02-format §5). They were red under the
// phase2e_red tag until Task 4 (red state recorded in task3-implementation.md
// and reproduced by the 2026-12-10 research-integrity audit); Task 4 removed
// the MigrateAdmissionLog stand-in and the tag.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JakeFAU/alan-research/internal/boundary"
)

// --- E5: migration (02-format §5) ---

func legacyAdvancedStore(t *testing.T) string {
	t.Helper()
	p, _ := tamperProvision(t)
	s, path := newLegacyStore(t, p)
	closedTamperRun(t, s)
	if err := s.recordObservation(t.Context(), tamperObservation("spare", 5)); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func sameLegacyFields(t *testing.T, a, b ReplayReport) {
	t.Helper()
	if a.Namespace != b.Namespace || a.HistoryCount != b.HistoryCount || a.IntentCount != b.IntentCount ||
		!reflect.DeepEqual(a.Runs, b.Runs) || !reflect.DeepEqual(a.Roots, b.Roots) {
		t.Fatalf("report fields changed:\nbefore %+v\nafter  %+v", a, b)
	}
}

func fileDigest(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestAdmissionLogMigrationMarksPrefixAndDetectsLaterEdits(t *testing.T) {
	path := legacyAdvancedStore(t)
	before := replayOK(t, path)
	if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err != nil {
		t.Fatalf("RED: migration: %v", err)
	}
	after := replayOK(t, path)
	sameLegacyFields(t, before, after)
	a := requireAdmissionReport(t, after)
	if a.MigrationBoundary == 0 || a.MigrationBoundary != a.Length {
		t.Fatalf("migrated prefix not reported separately: %+v", a)
	}
	s, err := Open(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	requireAdmissionFormat(t, s.conn, 100, ordinaryLineage)
	for _, r := range readLog(t, s.conn) {
		if r.Origin != "migrated" {
			t.Fatalf("record %d has origin %s before any admission", r.Position, r.Origin)
		}
	}
	// One observation admitted after migration. Its run is closed, so it stays unconsumed.
	if err = s.recordObservation(t.Context(), tamperObservation("post", 6)); err != nil {
		t.Fatal(err)
	}
	if r := readLog(t, s.conn); r[len(r)-1].Origin != "admitted" || r[len(r)-1].Position != a.MigrationBoundary+1 {
		t.Fatalf("post-migration record %+v", r[len(r)-1])
	}
	replayOK(t, path)
	editUnboundNote(t, s, "post")
	requireAdmissionFailure(t, path, "post")
}

func TestAdmissionLogMigrationDetectsDeletionOfAdmittedRow(t *testing.T) {
	path := legacyAdvancedStore(t)
	if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err != nil {
		t.Fatalf("RED: migration: %v", err)
	}
	s, err := Open(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.recordObservation(t.Context(), tamperObservation("post", 6)); err != nil {
		t.Fatal(err)
	}
	deleteObservation(t, s, "post")
	requireAdmissionFailure(t, path, "post")
}

func TestAdmissionLogMigrationTwiceRejected(t *testing.T) {
	path := legacyAdvancedStore(t)
	if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err != nil {
		t.Fatalf("RED: migration: %v", err)
	}
	digest := fileDigest(t, path)
	if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err == nil {
		t.Fatal("second migration accepted")
	}
	if fileDigest(t, path) != digest {
		t.Fatal("rejected second migration changed the store")
	}
}

// The migration reports boundary "admission.migrate", phase "pre-commit",
// inside its transaction (pinned at Task 2). An observer error there is a
// crash before commit: the store must stay in its old format.
func TestAdmissionLogMigrationCrashBeforeCommitLeavesOldFormat(t *testing.T) {
	path := legacyAdvancedStore(t)
	before := replayOK(t, path)
	crash := errors.New("injected crash before commit")
	reached := false
	ctx := boundary.WithObserver(t.Context(), func(_ context.Context, e boundary.Event) error {
		if e.Boundary == "admission.migrate" && e.Phase == "pre-commit" {
			reached = true
			return crash
		}
		return nil
	})
	err := MigrateAdmissionLog(ctx, path, DefaultLimits())
	if !reached {
		t.Fatalf("RED: migration never reached its pre-commit boundary (err %v)", err)
	}
	if !errors.Is(err, crash) {
		t.Fatalf("migration error %v, want the injected crash", err)
	}
	if schema, user := schemaPairAt(t, path); schema != SchemaVersion || user != SchemaVersion {
		t.Fatalf("crashed migration left format %d/%d", schema, user)
	}
	after := replayOK(t, path)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("crashed migration changed the report:\nbefore %+v\nafter  %+v", before, after)
	}
}

func TestAdmissionLogMigrationComposition(t *testing.T) {
	p, c := invocationFixture(t, "succeeded", 1)
	p.LegacyFormat = true
	path := filepath.Join(t.TempDir(), "inv.sqlite")
	s, err := createInvocationStore(t.Context(), path, p, c, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	invokeOnce(t, s)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if schema, _ := schemaPairAt(t, path); schema != compositionDrainSchemaVersion {
		t.Fatalf("RED: the legacy composition fixture needs the legacy option (format %d)", schema)
	}
	if err = MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err != nil {
		t.Fatalf("RED: migration: %v", err)
	}
	if schema, _ := schemaPairAt(t, path); schema != 103 {
		t.Fatalf("migrated 17 to %d, want 103", schema)
	}
	replayOK(t, path)
}

// --- E5: every legacy format, refusals, post-migration promotion ---

// legacyEffectStore builds a store in base format 3, 4, 5, 17 or 18 with one
// recorded external receipt, and promotes it (6, 7, 8, 19, 20) when promote
// is set, by recording a conflicting receipt.
func legacyEffectStore(t *testing.T, base int, promote bool) (string, int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "effect.sqlite")
	id := identity("client", 1, 1, 0)
	seedLegacyEffect(t, path, base, id)
	want := base
	if promote {
		s, err := Open(t.Context(), path, DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		a, err := loadExternalAttempt(t.Context(), s.conn, id)
		if err != nil {
			t.Fatal(err)
		}
		loser := receiptFor(a.Request)
		loser.Total = 10
		if err = s.recordExternalReceipt(t.Context(), a, loser); !errors.Is(err, ErrConflict) {
			t.Fatalf("conflicting receipt: %v", err)
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		want = map[int]int{3: 6, 4: 7, 5: 8, 17: 19, 18: 20}[base]
	}
	if schema, user := schemaPairAt(t, path); schema != want || user != want {
		t.Fatalf("legacy fixture format %d/%d, want %d", schema, user, want)
	}
	return path, want
}

// seedLegacyEffect mirrors seedReceiptConflictCrash (integration-tagged) for
// the untagged E5 tests: one client run whose external receipt is recorded.
func seedLegacyEffect(t *testing.T, path string, version int, id string) {
	t.Helper()
	ctx := t.Context()
	p := externalProvision(t, "http://127.0.0.1:1", "non-idempotent")
	p.LegacyFormat = true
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
	defer s.Close()
	if _, err = s.Commit(ctx, current(t, s, "client").Authority(), ""); err != nil {
		t.Fatal(err)
	}
	a, _, err := s.prepareExternal(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordExternalReceipt(ctx, a, receiptFor(a.Request)); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionLogMigrationEveryLegacyFormat(t *testing.T) {
	targets := map[int]int{3: 100, 4: 101, 5: 102, 17: 103, 18: 104, 6: 105, 7: 106, 8: 107, 19: 108, 20: 109}
	for _, base := range []int{3, 4, 5, 17, 18} {
		for _, promote := range []bool{false, true} {
			path, legacy := legacyEffectStore(t, base, promote)
			t.Run(fmt.Sprintf("%d", legacy), func(t *testing.T) {
				before := replayOK(t, path)
				if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err != nil {
					t.Fatal(err)
				}
				target := targets[legacy]
				if schema, user := schemaPairAt(t, path); schema != target || user != target {
					t.Fatalf("migrated %d to %d/%d, want %d", legacy, schema, user, target)
				}
				after := replayOK(t, path)
				sameLegacyFields(t, before, after)
				if !reflect.DeepEqual(before.ReceiptEvidence, after.ReceiptEvidence) {
					t.Fatalf("receipt evidence changed: %+v -> %+v", before.ReceiptEvidence, after.ReceiptEvidence)
				}
				a := requireAdmissionReport(t, after)
				if a.MigrationBoundary == 0 || a.MigrationBoundary != a.Length {
					t.Fatalf("report %+v", a)
				}
				s, err := Open(t.Context(), path, DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				requireAdmissionFormat(t, s.conn, target, admissionLines[target].lineage)
				log := readLog(t, s.conn)
				kinds := []string{}
				for _, r := range log {
					if r.Origin != "migrated" {
						t.Fatalf("record %d origin %s", r.Position, r.Origin)
					}
					if len(kinds) == 0 || kinds[len(kinds)-1] != r.Kind {
						kinds = append(kinds, r.Kind)
					}
				}
				// 02-format §5 order: store, binding, run, observation, commit.
				order := map[string]int{"store": 0, "binding": 1, "run": 2, "observation": 3, "commit": 4}
				for i := 1; i < len(kinds); i++ {
					if order[kinds[i-1]] >= order[kinds[i]] {
						t.Fatalf("migrated record order %v", kinds)
					}
				}
				// Recovery after migration appends admitted records past the boundary.
				if _, err = s.Run(t.Context(), RunOptions{MaxSteps: 8, MaxDispatch: 8}); err != nil {
					t.Fatal(err)
				}
				if current(t, s, "client").Projection.Status != "succeeded" {
					t.Fatalf("run after migration: %+v", current(t, s, "client").Projection)
				}
				grown := readLog(t, s.conn)
				if len(grown) <= len(log) || grown[len(log)].Origin != "admitted" {
					t.Fatalf("no admitted record after the migrated prefix: %d -> %d", len(log), len(grown))
				}
				again := requireAdmissionReport(t, replayOK(t, path))
				if again.MigrationBoundary != a.MigrationBoundary || again.Length <= a.Length {
					t.Fatalf("report after recovery %+v", again)
				}
			})
		}
	}
}

// A store migrated to 100 can still promote. The format record (100, 105)
// explains the new number, and the seed stays bound to 100.
func TestAdmissionLogMigrationThenPromotion(t *testing.T) {
	path, _ := legacyEffectStore(t, 3, false)
	if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := loadExternalAttempt(t.Context(), s.conn, identity("client", 1, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	loser := receiptFor(a.Request)
	loser.Total = 10
	if err = s.recordExternalReceipt(t.Context(), a, loser); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting receipt: %v", err)
	}
	requireAdmissionFormat(t, s.conn, 105, ordinaryLineage+"+receipt-conflict")
	positionOf(t, s.conn, "format", refJSON(t, 100, 105))
	if r := replayOK(t, path); len(r.ReceiptEvidence) != 1 {
		t.Fatalf("promoted report %+v", r)
	}
}

func TestAdmissionLogMigrationRefusesFrozenEvidencePath(t *testing.T) {
	src := legacyAdvancedStore(t)
	dir := filepath.Join(t.TempDir(), "docs", "foundational", "phase9", "evidence")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "store.sqlite")
	copyStoreFiles(t, src, path)
	digest := fileDigest(t, path)
	if err := MigrateAdmissionLog(t.Context(), path, DefaultLimits()); !errors.Is(err, ErrFrozenEvidence) {
		t.Fatalf("migration under docs/foundational: %v, want ErrFrozenEvidence", err)
	}
	if fileDigest(t, path) != digest {
		t.Fatal("refused migration changed the store")
	}
}

// Migration validates first: it never seals a store Replay rejects.
func TestAdmissionLogMigrationRefusesStoreThatFailsReplay(t *testing.T) {
	path := legacyAdvancedStore(t)
	s, err := Open(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	execOne(t, s, "UPDATE runs SET sequence=sequence+1")
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = Replay(t.Context(), path, DefaultLimits()); err == nil {
		t.Fatal("fixture: the edit must fail Replay")
	}
	digest := fileDigest(t, path)
	if err = MigrateAdmissionLog(t.Context(), path, DefaultLimits()); err == nil {
		t.Fatal("migration sealed a store that fails Replay")
	}
	if schema, _ := schemaPairAt(t, path); schema != SchemaVersion || fileDigest(t, path) != digest {
		t.Fatal("refused migration changed the store")
	}
}

func TestAdmissionLogMigrationNeedsExclusiveOwnership(t *testing.T) {
	path := legacyAdvancedStore(t)
	s, err := Open(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = MigrateAdmissionLog(t.Context(), path, DefaultLimits()); !errors.Is(err, ErrLocked) {
		t.Fatalf("migration while owned: %v, want ErrLocked", err)
	}
	if schema, _ := schemaPairAt(t, path); schema != SchemaVersion {
		t.Fatalf("format %d after refused migration", schema)
	}
}
