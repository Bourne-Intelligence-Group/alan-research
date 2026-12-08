# Phase 2E Task 2: red tests

Status: **recorded.** No implementation exists. This is the red state that Tasks 3 and 4 must turn green. Plan: [01-plan.md](01-plan.md) Task 2. Contract: [00-contract.md](00-contract.md). Format: [02-format.md](02-format.md).

**Base.** Branch `phase2e-task2-red-tests` from `main` at `d39b746e`. `internal/executor` is unchanged from `9b50c101` apart from the new test files. Toolchain: `go1.27.4 darwin/arm64`, `GOTOOLCHAIN=local`.

## How the red tests are kept

- **Tag.** Tests that cannot pass before Tasks 3–4 carry `//go:build phase2e_red`, so `main` and the full suites stay green. When a task turns a test green, it removes the tag from that test.
- **Seam.** `admission_red_seam_test.go` (tagged) holds stand-ins: `MigrateAdmissionLog`, which returns "not implemented", and `admissionReportOf`, which reports no admission log. They let each red test compile and fail with its own reason. Task 3 deletes `admissionReportOf` and `admissionReport`, and Task 4 deletes `MigrateAdmissionLog`, as each real symbol lands.
- **Shared tamper helpers.** `admission_tamper_test.go` (untagged) holds the out-of-band edits used by both the (W) witnesses and the red tests. A "consistent" helper also rewrites every derived copy.
- **Test-side encoder.** `admission_red_encoding_test.go` (tagged) implements [02-format.md](02-format.md) §3.4 and §3.4.1. The E3 witnesses use it to rewrite the log as a writer outside (W_d) could. It shares no code with the executor, which has no encoder yet.
- **Pinned at this task.** The field order and `ref` format (§3.4.1), the error vocabulary and the migration crash boundary (§3.4.2), and the legacy option `Provision.LegacyFormat` (§8 decision 5).

## Untagged witnesses: green at the base commit, and must stay green

Command:
```
GOTOOLCHAIN=local go test -count=1 -run 'TestWitness|TestCompositionDynamicRow|TestOpenDoesNotMigrate' -v ./internal/executor
```

| Test | Contract item | Result at base |
|---|---|---|
| `TestWitnessReplayAcceptsUndetectableObservationEdit` (2 cases) | E1, old-format half (unchanged from `9b50c101`) | PASS |
| `TestWitnessCurrentFormatAcceptsConsistentEdits` (5 cases) | (W) twins of the E2 edits | PASS |
| `TestWitnessCurrentFormatRollbackUndetected` | E3f | PASS |
| `TestCompositionDynamicRowEditsDetectedWithoutLog` (3 cases) | positive control for the E2 composition case | PASS |
| `TestOpenDoesNotMigrateCurrentFormat` | F5 (never migrate on Open) | PASS |

**What the (W) twins establish.** Five edits leave a format-3 store accepted by Replay: a selected bound field, a run rebound to another stored program, the initial projection, deletion of an unconsumed observation, and truncation of the terminal commit. In each, every derived copy is rewritten consistently. The rebinding case is the first executable witness of the contract's claim that the run → program binding is under (W) in current formats. Before this, that claim was argued from code inspection (00-contract.md, "The program binding has the same gap"). Each twin is also the control for its E2 counterpart: if a current-format check detected the edit, the E2 case would pass for the wrong reason.

**Composition rows (a narrowing).** In format 17, the derivation checks already reject all three probed edits to a composition binding or member row. Rejection messages: `binding identity mismatch`; `corrupt durable state: subject authority lacks lifecycle evidence`; `corrupt durable state: run changed immutable original artifact/initial state`. So E2's composition case cannot show the log as the cause, and `TestAdmissionLogCompositionRowEditFails` requires only that Replay fails. See [02-format.md](02-format.md) §8. This is one fixture with three edits, not an exhaustive result.

## Tagged red tests

Command:
```
GOTOOLCHAIN=local go test -count=1 -tags phase2e_red -run '^TestAdmissionLog' -v ./internal/executor
```

Result at base: **FAIL**. All 19 top-level tests fail (43 FAIL lines counting subtests), and none passes.

| Test | Contract item | Red reason at base |
|---|---|---|
| `TestAdmissionLogCreateDefaultsToDigestFormats` (ordinary; composition drain) | §8 decision 5, §3.7 | `store format 3/3, want digest format 100`; `17/17, want 103` |
| `TestAdmissionLogInvertedWitnessObservationEdit` (2) | E1, new-format half | format 3, want 100 |
| `TestAdmissionLogDetectsEditsWithLogUntouched` (7) | E2 edits, deletion of an unconsumed observation, commit truncation | format 3, want 100 |
| `TestAdmissionLogDetectsLogCorruption` (9) | E2: middle and last deletions with their records, log-suffix truncation, extra record, reordered position, edited digest, chain and head (length; chain) | format 3, want 100 |
| `TestAdmissionLogCompositionRowEditFails` | E2 composition (see the narrowing above) | format 17, want 103 |
| `TestAdmissionLogFormatAndLineageGate` (4) | E2: downgrade with tables in place; `schema_version` with no `format` record; foreign-repo lineage; other-line lineage | format 3, want 100 |
| `TestAdmissionLogAnchorRowsReportedUnverified` | F3 | format 3, want 100 |
| `TestAdmissionLogReportsUnconsumedObservationsOfClosedRuns` | §8 decision 4 | format 3, want 100 |
| `TestAdmissionLogBoundaryConsistentObservationRewrite` | E3a, observation | format 3, want 100 |
| `TestAdmissionLogBoundaryConsistentProgramRebind` | E3a, run binding | format 3, want 100 |
| `TestAdmissionLogBoundaryMiddleDeletionRewritten` | E3b | format 3, want 100 |
| `TestAdmissionLogBoundarySuffixTruncationRewound` | E3c | format 3, want 100 |
| `TestAdmissionLogBoundaryRollbackUndetected` | E3d | format 3, want 100 |
| `TestAdmissionLogBoundaryDowngradeWithLogDropped` | E3e | format 3, want 100 |
| `TestAdmissionLogMigrationMarksPrefixAndDetectsLaterEdits` | E5, C1 | `migration: phase 2E: not implemented` |
| `TestAdmissionLogMigrationDetectsDeletionOfAdmittedRow` | E5 | not implemented |
| `TestAdmissionLogMigrationTwiceRejected` | E5 | not implemented |
| `TestAdmissionLogMigrationCrashBeforeCommitLeavesOldFormat` | E5, F5 | `migration never reached its pre-commit boundary` |
| `TestAdmissionLogMigrationComposition` | E5, 17 → 103 | not implemented |

**Limits of this red state.**
- **The gate masks the bodies.** Every test that needs a digest store fails at the format check, before its edit. So the test-side encoder and the E3 rewrites have not run against any log. Task 3 is the first run that can show whether this encoder and the executor's agree, and E3a fails with an explicit message if they do not. The tamper helpers themselves have run: the green (W) twins exercise them.
- **E3 tests are red only because of the format.** After Task 3, each must pass (non-detection). An E3 failure after Task 3 means the encoder and the format disagree, not that the log detects more than (W_d) allows.
- **Not yet written.** F6 crash tests are Task 3, per the plan. A positive receipt-conflict promotion (100 → 105 with a `format` record) needs a receipt-conflict fixture, and is left to Task 3 alongside the code. The refusal of frozen evidence paths by migration (§5) is left to Task 4, because a test would have to create files under `docs/foundational/`.

## E4: regression at the base commit

These ran on 2026-12-08 against the working tree: `d39b746e` plus this task's untagged test files. No non-test file in the Go module was changed. The `README.md` commands were:

| Command | Result |
|---|---|
| `GOTOOLCHAIN=local go test -count=1 -timeout=60m ./...` | exit 0; 64 packages `ok`, 16 with no test files, none failed |
| `GOTOOLCHAIN=local go test -count=1 -timeout=60m -tags integration ./...` | exit 0; 73 packages `ok`, 12 with no test files, none failed |

- **Coverage.** These include the existing replay, recovery and process-crash suites, and the frozen-evidence replays those suites already perform. So they are the E4 old-format baseline that Tasks 3–4 must reproduce unchanged.
- **Not run.** The race suite (`-race -tags integration`, `README.md:179`, 600-minute timeout) was not run at this task. Task 5 runs it.

## What Task 3 must also change

- **Default flip and existing tests.** `newStore`, `createInvocationStore` and every other fixture that calls `Create` will produce digest formats once the default changes. Two consequences:
  - `TestWitnessReplayAcceptsUndetectableObservationEdit` uses `newStore`. It will then fail with `GAP CLOSED?` unless it sets `LegacyFormat`. It must set the option, not be inverted: E1 keeps it as old-format evidence.
  - E4 requires the old-format suites to pass unchanged. **Ruled 2026-12-08: the existing suites keep running on old formats.** Task 3 sets `LegacyFormat` in every existing fixture that calls `Create` (`newStore`, `createInvocationStore`, `createCompositionStore` and the like), so they remain the E4 old-format regression. Digest-format coverage comes from the Phase 2E tests, not from re-running the old suites on new formats. The setting is a fixture change only: no assertion of an existing test changes.
- **Legacy fixtures.** `newLegacyStore`, `TestCompositionDynamicRowEditsDetectedWithoutLog`, `TestAdmissionLogMigrationComposition` and the E3f fixture each assert their legacy format. They will fail loudly until they set the option.
