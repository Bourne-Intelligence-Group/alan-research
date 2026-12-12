package executor

// Phase 2E Task 4: explicit admission-log migration (02-format §5, F5).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/JakeFAU/alan-research/internal/boundary"
)

// ErrAlreadyMigrated reports that a store is already in an admission-log
// format. Migration is never repeated (02-format §5).
var ErrAlreadyMigrated = errors.New("store already has an admission log")

// ErrFrozenEvidence reports a refusal to migrate a store in place under the
// repository's frozen evidence tree.
var ErrFrozenEvidence = errors.New("refusing to migrate a frozen evidence store in place")

// admissionMigrationTarget maps each current-format number to the digest
// number that keeps its protocol line. Numbers are looked up, never computed.
func admissionMigrationTarget(stored int) (int, bool) {
	for digest, line := range admissionLines {
		if line.legacy == stored {
			return digest, true
		}
	}
	return 0, false
}

// frozenEvidencePath reports whether real lies under a docs/foundational
// directory, where AGENTS.md keeps frozen phase evidence. Migration rewrites
// a store, so it refuses those paths; copy the store elsewhere first. This is a
// guard against accidental in-place migration, not a security mechanism.
func frozenEvidencePath(real string) bool {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(real)), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "docs" && parts[i+1] == "foundational" {
			return true
		}
	}
	return false
}

// MigrateAdmissionLog converts a store in a current format (3-8, 17-20) to
// its admission-log counterpart (100-109), in one transaction (F5):
//
//   - it first validates the store exactly as Replay would, so corrupt
//     retained state is never sealed into digests;
//   - it creates the admission tables and the lineage marker;
//   - it appends one "migrated" record per covered row, in the order store,
//     binding by id, run by (subject, generation), observation by id, commit
//     by (subject, generation, sequence);
//   - it sets the head and migration_boundary to the last migrated position,
//     and rewrites schema_version and user_version to the digest number;
//   - it validates the result as Replay would, reports the
//     "admission.migrate"/"pre-commit" boundary, and commits.
//
// The chain seed binds the namespace and the format at migration time, so the
// migrated prefix is the start of the chain (02-format §8 decision 3). A
// receipt-conflict promotion that happened before migration is not
// reconstructed: the store record binds the promoted number.
//
// Migration never happens on Open. It needs exclusive ownership of the store,
// like Open, and it does not advance run epochs. A crash before commit leaves
// the store in its old format. A store already in a digest format is refused
// with ErrAlreadyMigrated and left unchanged.
//
// The migrated prefix keeps hypothesis (W) only (contract C1): the digests
// bind whatever the rows held at migration time. Replay reports the prefix as
// AdmissionReport.MigrationBoundary.
func MigrateAdmissionLog(ctx context.Context, path string, limits Limits) (err error) {
	real, err := canonicalPath(path, false)
	if err != nil {
		return err
	}
	if frozenEvidencePath(real) {
		return fmt.Errorf("%w: %s", ErrFrozenEvidence, real)
	}
	lock, err := acquire(real)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	s, err := connect(ctx, real, false)
	if err != nil {
		return err
	}
	defer func() { err = joinClose(err, s.Close()) }()
	tx, err := beginOwnedTx(ctx, s.conn)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stored, err := storedSchemaNumber(ctx, tx)
	if err != nil {
		return err
	}
	if hasAdmissionLog(stored) {
		return fmt.Errorf("format %d: %w", stored, ErrAlreadyMigrated)
	}
	target, ok := admissionMigrationTarget(stored)
	if !ok {
		return fmt.Errorf("format %d has no admission-log counterpart: %w", stored, ErrVersion)
	}
	var userVersion int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion); err != nil {
		return err
	}
	if userVersion != stored {
		return fmt.Errorf("schema_version %d with user_version %d: %w", stored, userVersion, ErrVersion)
	}
	before, err := validateLedger(ctx, tx, limits)
	if err != nil {
		return fmt.Errorf("store fails replay before migration: %w", err)
	}

	if err = createAdmissionTables(ctx, tx, target); err != nil {
		return err
	}
	seed := admissionSeed(before.Namespace, target)
	if _, err = tx.ExecContext(ctx, "INSERT INTO admission_profile VALUES(1,'sha-256',?,?,?,NULL)", admissionRecordTag, admissionChainTag, seed); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO admission_head VALUES(1,0,?)", seed); err != nil {
		return err
	}
	if err = migrateAdmissionRecords(ctx, tx, target); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE admission_profile SET migration_boundary=(SELECT length FROM admission_head WHERE singleton=1) WHERE singleton=1"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE metadata SET schema_version=? WHERE singleton=1", target); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", target)); err != nil {
		return err
	}

	after, err := validateLedger(ctx, tx, limits)
	if err != nil {
		return fmt.Errorf("migrated store fails replay: %w", err)
	}
	if after.Admission == nil || after.Admission.MigrationBoundary != after.Admission.Length {
		return corrupt("admission migration boundary is not the end of the migrated log")
	}
	if err = boundary.Reached(ctx, boundary.Event{Boundary: "admission.migrate", Phase: "pre-commit", Store: real}); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = ownerLockIntact(lock, real+".lock"); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateAdmissionRecords appends the migrated prefix in the order fixed by
// 02-format §5.
func migrateAdmissionRecords(ctx context.Context, tx *sql.Tx, creation int) error {
	if err := appendAdmissionRecord(ctx, tx, "store", admissionRef(), "migrated", creation); err != nil {
		return err
	}
	bindings, err := tableExists(ctx, tx, "composition_bindings")
	if err != nil {
		return err
	}
	type pass struct {
		kind, query string
		columns     int
	}
	passes := []pass{}
	if bindings {
		passes = append(passes, pass{"binding", "SELECT id,0,0 FROM composition_bindings ORDER BY id", 1})
	}
	passes = append(passes,
		pass{"run", "SELECT subject,generation,0 FROM runs ORDER BY subject,generation", 2},
		pass{"observation", "SELECT id,0,0 FROM observations ORDER BY id", 1},
		pass{"commit", "SELECT subject,generation,sequence FROM history ORDER BY subject,generation,sequence", 3},
	)
	for _, p := range passes {
		refs, err := migrationRefs(ctx, tx, p.query, p.columns)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			if err = appendAdmissionRecord(ctx, tx, p.kind, ref, "migrated", creation); err != nil {
				return fmt.Errorf("admission migration %s %s: %w", p.kind, ref, err)
			}
		}
	}
	return nil
}

// migrationRefs reads every key first, so no query is open while records are
// appended in the same transaction.
func migrationRefs(ctx context.Context, tx *sql.Tx, query string, columns int) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	var refs []string
	for rows.Next() {
		var id string
		var generation, sequence int64
		if err = rows.Scan(&id, &generation, &sequence); err != nil {
			rows.Close()
			return nil, err
		}
		refs = append(refs, []string{admissionRef(id), admissionRef(id, generation), admissionRef(id, generation, sequence)}[columns-1])
	}
	return refs, errors.Join(rows.Err(), rows.Close())
}
