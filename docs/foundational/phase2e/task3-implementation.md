# Phase 2E Task 3: new format and admission digest

Status: **implemented and merged (PR #72, `b91d02dd`, 2026-12-09) without a recorded review; unqualified.** The gaps below still stand.

- Plan: [01-plan.md](01-plan.md) Task 3.
- Contract: [00-contract.md](00-contract.md).
- Format: [02-format.md](02-format.md).
- Red state: [task2-red.md](task2-red.md).

**Base.** Branch `phase2e-task3-admission-log` from `main` at `e181b5ae` (PR #71 merged). Toolchain: `go1.27.4 darwin/arm64`, `GOTOOLCHAIN=local`.

## What was implemented

- **Formats 100–109** (`internal/executor/admission.go`).
  - `Create` maps 3/4/5/17/18 to 100–104 through `admissionCreateFormat`. Receipt-conflict promotion maps 100–104 to 105–109 through `admissionLines[n].promoted`. Every number comes from a lookup; none is an offset.
  - The schema adds `metadata.lineage` and the four admission tables of §3.1.
- **Records.** Each covered row has a record written in the same transaction as its insert (F6):

  | Record | Written at |
  |---|---|
  | store | creation, after every profile row |
  | run | each provisioned run, invocation member and retry run |
  | binding | each composition binding |
  | observation | each observation insert |
  | commit | each history insert |
  | format | receipt-conflict promotion, ref `[from,to]` |

  - Encoding, chain and seed follow §3.4 and §3.4.1. Program rows get no record (§8 decision).
- **Version gate.** `admissionGate` runs first in `readNamespace`, `validateLedger` and `validateCompositionStore`. It rejects the following with `ErrVersion`:
  - a digest number with a missing table, a missing lineage column or a wrong lineage;
  - an old number that carries admission tables or a lineage column.
- **Replay check (C3).** `validateAdmissionLog` checks, in this order:
  1. profile tags;
  2. contiguous positions, previous links, the chain recomputation, and origin against the migration boundary;
  3. the head;
  4. that position 1 is the store record;
  5. the format history; a number no `format` record explains fails, naming "format";
  6. the seed;
  7. per-record digests, with no duplicate refs;
  8. the bijection between records and observation, run, history and binding rows;
  9. the anchor count.

  Failures wrap `ErrCorrupt` and use the §3.4.2 vocabulary. `ReplayReport.Admission` carries `Length`, `MigrationBoundary` (0 until Task 4), the unverified `Anchors`, and `UnconsumedClosed` (§8 decision 4).
- **Legacy option.** `Provision.LegacyFormat` keeps creation on 3/4/5/17/18.

## How the existing suites stay on old formats

**Ruled 2026-12-08: existing suites keep running on old formats ("Option 1").** [task2-red.md](task2-red.md) planned to set `LegacyFormat` in each existing fixture. I realised the ruling differently:

- `internal/executor/legacy_default_test.go` sets a package variable, `testLegacyDefault`, that exists only in the executor test binary.
- With it set, `Create` stays on old formats unless a fixture opts in through the unexported `Provision.admissionFormat`. The Phase 2E digest tests opt in.
- The legacy witnesses set `LegacyFormat` explicitly.
- No Provision literal of an existing executor test changed, and no assertion changed.

**Consequence: the other packages use the digest default.** `runtime`, `author`, `cmd/alan`, `examples` and `internal/durabletest` have no access to the test variable. Their existing suites therefore now create digest stores and replay them through C3. This is broader than "existing suites stay on old formats": the executor's own suites are the old-format E4 regression, and the other packages are now digest-format coverage. If the ruling meant every package, those suites must set `LegacyFormat` instead. That is one field per fixture, and the reviewer should decide.

**This exposed a real bug.** The first full run on this branch (`go test ./...` and `-tags integration`) failed in two places:

- `author`: `TestPhase2DPublicPairedHandoff` and `TestPhase2DHandoffAdmissionGrants`;
- `internal/durabletest`: `TestPhase2DCompetingAccounting`, `TestPhase2DBindingControls`, `TestPhase2DMultiplicity` and `TestPhase2DIncompatiblePositive`.

Each failed with `format 103 without its admission log` or `format 104 without its admission log`.

- **Cause.** Composition provisioning reads through the gate (`validateHandoff` → `readNamespace`) after the metadata row carries the digest number but before the tables existed.
- **Fix.** `createAdmissionTables` runs as soon as the number is written. `createAdmissionLog` still writes the profile, head and store record after every profile row exists.
- **Regression test.** `author/admission_handoff_test.go`, `TestPhase2EPairedHandoffDigestDefault`. It fails with the original message when only the early table creation is removed, and passes with it.
- **Why the executor suites missed it.** They run legacy, and no executor test builds a paired-handoff composition.

## Phase 2E tests

Command:
```
GOTOOLCHAIN=local go test -count=1 -run 'TestAdmissionLog|TestWitness|TestCompositionDynamicRow|TestOpenDoesNotMigrate' -v ./internal/executor
```
Result: PASS.

- **Promoted from tagged to untagged.**
  - `admission_red_test.go` became `admission_log_test.go`, and `admission_red_encoding_test.go` became `admission_log_encoding_test.go`.
  - The seam file `admission_red_seam_test.go` is deleted, since `ReplayReport.Admission` is real.
- **Turned green.** Every Task 2 red test except E5:
  - E1, the new-format half;
  - E2, including a new case: an unlogged observation inserted (its legacy twin passes on format 3);
  - E3a–E3e, which pass as non-detection;
  - F3, the unverified anchors;
  - §8 decision 4, unconsumed observations on closed runs;
  - the default-format test.
- **E3 agreement.** The test-side encoder and the executor agree: every E3 rewrite is accepted. Both were written by the same author from the same spec, so this is agreement, not independent validation. E6 (Task 5) supplies the independent check.
- **New in `admission_log_transaction_test.go`:**
  - F6 cuts for observation, commit, invocation (binding plus members), retry run and promotion. Each runs at two points:
    - "record": the log insert aborts;
    - "head": the head advance aborts.

    Each requires that neither the covered row nor the record survive, and that the store replays.
  - `TestAdmissionLogRetryRunRecorded`.
  - `TestAdmissionLogReceiptConflictPromotion`: 100 → 105 with a `[100,105]` format record. An unlogged reversal to 100 is rejected.
- **What the F6 cuts cover.** They are in-process aborts through TEMP triggers on the pinned connection. Process and power cuts rely on SQLite's atomic commit under the existing WAL/FULL contract, and are not re-tested ([00-contract.md](00-contract.md), "Not claimed").

**Still red (E5, Task 4).** All five fail with their intended reasons. Command:
```
GOTOOLCHAIN=local go test -count=1 -tags phase2e_red -run '^TestAdmissionLogMigration' ./internal/executor
```

| Test | Red reason |
|---|---|
| `TestAdmissionLogMigrationMarksPrefixAndDetectsLaterEdits` | `migration: phase 2E: not implemented` |
| `TestAdmissionLogMigrationDetectsDeletionOfAdmittedRow` | not implemented |
| `TestAdmissionLogMigrationTwiceRejected` | not implemented |
| `TestAdmissionLogMigrationCrashBeforeCommitLeavesOldFormat` | never reached its pre-commit boundary |
| `TestAdmissionLogMigrationComposition` | not implemented |

The `MigrateAdmissionLog` stand-in remains in the tagged `admission_migration_red_test.go` until Task 4.

## E4 and full suites

Run on 2026-12-08 against the working tree: `e181b5ae` plus this task's changes, after the fix above.

| Command | Result |
|---|---|
| `GOTOOLCHAIN=local go vet ./...` | exit 0 |
| `GOTOOLCHAIN=local go test -count=1 -timeout=60m ./...` | exit 0; 64 packages `ok`, 16 with no test files, none failed |
| `GOTOOLCHAIN=local go test -count=1 -timeout=60m -tags integration ./...` | exit 0; 73 packages `ok`, 12 with no test files, none failed |

- **E4.** The package counts match the Task 2 baseline, and the executor's existing suites ran on old formats unchanged.
- **gofmt.** `gofmt -l .` lists only `docs/foundational/phase3b4/evidence/task5/runtime-filter-comparison/phase3b4_independent_filter_test.go`. That is frozen evidence, untouched here and last changed in `901760d4`.
- **Not run.** The race suite. Task 5 runs it.

## Remaining gaps

- **Migration (F5, C1, E5) is Task 4.** That includes the migrated store's store record, a non-zero `MigrationBoundary`, and the refusal of frozen evidence paths.
- **CI does not yet enforce `LegacyFormat` and the test default.** Task 5 covers this with the `scripts/ci/check.py` scopes.
- **The ruling's scope** for packages outside `internal/executor`; see above.
- **E6, the independent checker**, is Task 5. Until then, encoder agreement is same-author evidence.
