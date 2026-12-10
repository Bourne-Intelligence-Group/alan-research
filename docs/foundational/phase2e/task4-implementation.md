# Phase 2E Task 4: explicit migration and the migrated prefix

Status: **implemented, pending review; unqualified until Task 5.**

- Plan: [01-plan.md](01-plan.md) Task 4.
- Contract: [00-contract.md](00-contract.md) (F5, C1, E5).
- Format: [02-format.md](02-format.md) §3.4, §3.4.2, §5 and §8 decisions 2–3.
- Red state: the five E5 tests in `admission_migration_red_test.go` (tag `phase2e_red`), recorded in [task3-implementation.md](task3-implementation.md) and reproduced by the 2026-12-10 research-integrity audit against `373f5cb7`.

**Base.** Branch from `main` at `f371e156`. Toolchain `go1.27.3 linux/amd64` (from `go.mod`), CGO on.

## What was implemented

- **Library call.** `MigrateAdmissionLog(ctx, path, limits) error` in `internal/executor/admission_migration.go` (§8 decision 2).
- **CLI subcommand.** `alan migrate --db path` (`cmd/alan`). It migrates, then prints the replay report, whose `Admission.MigrationBoundary` is the migrated prefix. No other command migrates, and `Open` never does (`TestOpenDoesNotMigrateCurrentFormat`, unchanged).
- **One transaction (F5).** Under the same exclusive lock `Open` takes, migration does the following:
  1. **Gates.** It refuses a store already in 100–109 (`ErrAlreadyMigrated`), a number with no counterpart (`ErrVersion`), and a `user_version` that disagrees with `schema_version`.
  2. **Validates first.** It runs `validateLedger`, the same check as Replay. A store that fails Replay is never sealed into digests.
  3. **Creates the log.** It adds the `metadata.lineage` column and the four admission tables, and writes the profile. Its seed is `SHA-256(enc('alan/admission-seed/v1', namespace, target))`, so the migrated prefix starts the chain (§8 decision 3).
  4. **Appends `migrated` records** in the §5 order: `store`, then `binding` by `id`, `run` by (`subject`, `generation`), `observation` by `id`, and `commit` by (`subject`, `generation`, `sequence`).
  5. **Sets the boundary and number.** `migration_boundary` becomes the head length, and `schema_version`/`user_version` become the target.
  6. **Validates again.** It runs `validateLedger` on the result, including the admission-log check, and requires the boundary to equal the length.
  7. **Commits.** It calls `boundary.Reached("admission.migrate", "pre-commit")` (§3.4.2), then commits.
- **Number mapping.** The mapping is a lookup through `admissionLines[n].legacy`: 3→100, 4→101, 5→102, 17→103, 18→104, 6→105, 7→106, 8→107, 19→108, 20→109. A store promoted before migration is migrated at its promoted number. The store record binds that number, and the earlier promotion is not reconstructed (§5). `validateAdmissionLog` already accepts a promoted number with no `format` record only when `migration_boundary` is set.
- **Run epochs.** Migration does not change them. That is `Open`'s job, and migration is not an ownership renewal.
- **Frozen evidence.** Migration refuses any canonical path under a `docs/foundational` directory, with `ErrFrozenEvidence`. Copy the store elsewhere first. This guards against migrating the repository's frozen stores in place by accident. It is not a security mechanism, because any path outside that tree is accepted.

## Migrated-prefix reporting (C1)

For a migrated store, Replay reports `Admission.MigrationBoundary` equal to the number of migrated records, and `Admission.Length` counts every record after that too. The records at positions 1 to the boundary are `migrated`, and those after are `admitted`. Replay already checked this split (Task 3).

**What C1 means here.**
- The migrated prefix keeps hypothesis (W) only. Its digests bind whatever the rows held at migration time, so an edit made before migration is sealed in, not detected.
- Only rows admitted after the boundary gain (W_d).

The E5 tests show both halves of that split:
- an edit to, or deletion of, a post-migration observation fails Replay and names the row;
- the migrated rows are bound from the boundary onward.

## E5 evidence

`internal/executor/admission_migration_test.go`. The five red tests lost their tag and their stand-in and are unchanged otherwise. Nine tests were added.

| Test | Shows |
|---|---|
| `TestAdmissionLogMigrationMarksPrefixAndDetectsLaterEdits` (red at Task 2) | Report fields other than `Admission` are unchanged; boundary = length; every migrated record is `migrated`; the next record is `admitted` at boundary+1; an edit to it fails Replay naming it |
| `TestAdmissionLogMigrationDetectsDeletionOfAdmittedRow` (red) | Deleting a post-migration observation fails Replay naming it |
| `TestAdmissionLogMigrationTwiceRejected` (red) | A second migration errors and leaves the file byte-identical |
| `TestAdmissionLogMigrationCrashBeforeCommitLeavesOldFormat` (red) | An injected failure at `admission.migrate`/`pre-commit` leaves format 3 and an identical replay report |
| `TestAdmissionLogMigrationComposition` (red) | Format 17 migrates to 103 and replays |
| `TestAdmissionLogMigrationEveryLegacyFormat` (new, 10 subtests) | Each of 3, 4, 5, 17, 18 and the promoted 6, 7, 8, 19, 20 migrates to its target and lineage. The replay fields and receipt evidence are unchanged. The records are all `migrated`, in §5 order. Recovery after migration then appends `admitted` records and replays. |
| `TestAdmissionLogMigrationThenPromotion` (new) | A store migrated to 100 promotes to 105 with a `format` record (100, 105) and replays |
| `TestAdmissionLogMigrationRefusesFrozenEvidencePath` (new) | A copy under `docs/foundational/…` is refused with `ErrFrozenEvidence` and left byte-identical |
| `TestAdmissionLogMigrationRefusesStoreThatFailsReplay` (new) | A store whose `runs.sequence` was edited (Replay rejects it) is refused and left byte-identical |
| `TestAdmissionLogMigrationNeedsExclusiveOwnership` (new) | Migration while another owner holds the store returns `ErrLocked` |
| `cmd/alan` `TestCLIMigrateAdmissionLog` (new) | `alan migrate` reports boundary = length; a second run returns `ErrAlreadyMigrated` |

**Crash coverage is in-process.** The crash test injects an error at the pinned boundary inside the transaction. It is not a `SIGKILL` of a child process. SQLite's rollback of an uncommitted transaction is what it relies on, and the existing process-kill suites cover that for other transactions. A process-kill migration cut is not run here.

## Commands run

| Command | Result |
|---|---|
| `go test -count=1 -run '^TestAdmissionLogMigration' -v ./internal/executor` | 10 top-level tests and 10 subtests pass |
| `go test -count=1 -timeout 30m ./internal/executor ./cmd/alan ./runtime` | ok |
| `go test -count=1 -timeout 30m -tags integration ./internal/executor ./cmd/alan` | ok |
| `python3 scripts/ci/check.py pr` (gofmt, unittest, mod verify, build, vet ×2, staticcheck ×2, smoke tests) | exit 0 |
| `go test -count=1 -timeout=60m ./...` | see the PR |

E1–E4 (the Task 3 suites) are in `./internal/executor` and pass unchanged. No file under `docs/foundational/` other than this record and the plan status line changed; `git status` showed no change to any frozen store after the runs.

## Remaining gaps

- **E6 and qualification are Task 5.** That covers the independent checker, the race suite, the CI scope that enforces `LegacyFormat`, and the E4 replay of frozen stores. Until then, encoder agreement is still same-author evidence: migration and Replay share `admissionDigest`.
- **No process-kill migration cut** (see above).
- **Frozen-path rule is by path name only** (see above).
