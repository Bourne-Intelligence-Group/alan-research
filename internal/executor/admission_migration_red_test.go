//go:build phase2e_red

package executor

// Phase 2E E5 migration tests, red until Task 4 (02-format §5).
// Run: GOTOOLCHAIN=local go test -tags phase2e_red -run '^TestAdmissionLogMigration' ./internal/executor
// Task 4 deletes the MigrateAdmissionLog stand-in below and removes the tag.

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JakeFAU/alan-research/internal/boundary"
)

var errPhase2ENotImplemented = errors.New("phase 2E: not implemented")

// MigrateAdmissionLog is the explicit migration (02-format §5, F5): a library
// call plus a CLI subcommand (02-format §8 decision 2). Stand-in until Task 4.
func MigrateAdmissionLog(ctx context.Context, path string, limits Limits) error {
	return errPhase2ENotImplemented
}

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
