# Phase 2E qualification (Task 5)

Status: **Phase 2E qualified for the claims in [00-contract.md](00-contract.md), within the limits below.** The digest formats 100–109 and `Create`'s default of 100–104 now rest on the E1–E7 evidence recorded here and in [task5a-e6.md](task5a-e6.md). Tracked as Sprints ALN-26, with ALN-24 for Task 5a.

- Plan: [01-plan.md](01-plan.md) Task 5.
- Qualified source: `alan-research` `fe78de10` (Task 5a merged in PR #95). Local runs used `go1.27.3 linux/amd64` with CGO.
- Main then moved to `1490f7b9`. Between the two commits only the OpenAI adapter, `adapters/internal/sendproof`, workflows, docs and one paper link changed (`git diff --stat fe78de10 1490f7b9`). No file under `internal/executor`, `author` or `cmd/alan` changed. The CI runs below are on `1490f7b9` with `go1.27.5`.

## E1–E5: the Phase 2E test suites

The packages Phase 2E changed are `internal/executor`, `author` and `cmd/alan` (`git diff --stat c089e3a8..fe78de10 -- '*.go'`, where `c089e3a8` is the base before Task 3). The E1–E5 tests live in `internal/executor`.

Run at `fe78de10` on 2026-12-11:

```sh
go test -count=1 -v -timeout=90m ./author ./cmd/alan ./internal/executor
go test -count=1 -v -timeout=90m -tags integration ./author ./cmd/alan ./internal/executor
go test -count=1 -v -timeout=300m -race -tags integration ./internal/executor
go test -count=1 -race -tags integration -timeout 30m ./author ./cmd/alan
```

| Run | Result |
|---|---|
| Ordinary | All three packages ok. 276 top-level tests passed, none skipped |
| Integration | All three packages ok. 312 top-level tests passed, none skipped |
| Race and integration, `internal/executor` | ok in 88 s. 255 top-level tests passed |
| Race and integration, `author` and `cmd/alan` | ok |

## Full suites and CI scopes

The full suites are dispatched runs of the **Main validation** workflow's "Full qualification" job on `1490f7b9`. That job runs `scripts/ci/check.py full-<suite>`, which is `go test ./...` with a 60-minute timeout.

| Suite | Run | Result |
|---|---|---|
| CI scopes (`pr`, `regression`, `security`, `adaptive`, `worktree`, `lint-report`) | push run 48809172550 | All green |
| `full-ordinary` | [run 48810954925](https://github.com/Bourne-Intelligence-Group/alan-research/actions/runs/48810954925) | **Red, not from Phase 2E.** 66 packages ok, 16 have no tests. `examples/adaptive` hit the 60-minute per-package watchdog inside `TestAdaptiveWorstCaseBytes` (see below) |
| `full-integration` | [run 48823847501](https://github.com/Bourne-Intelligence-Group/alan-research/actions/runs/48823847501) | **Red for the same reason.** 75 packages ok, 12 have no tests. `examples/adaptive` hit the 60-minute watchdog, this time in `TestAdaptiveWorstCaseBytesPreviousDecision` |
| `full-adaptive-race` | [run 48811355984](https://github.com/Bourne-Intelligence-Group/alan-research/actions/runs/48811355984) | Green: the complete adaptive consumer race profile passed in 47 minutes |

**The `examples/adaptive` timeout.** This was the first dispatched `full-ordinary` run, so there is no earlier CI result to compare with. On a GitHub runner the package needs more than 60 minutes, and its slowest tests ran 2–5 minutes each. To check whether Phase 2E slowed it, two of its tests were timed locally at the pre-Task-3 base `c089e3a8` and at `fbfe2191`:

| Test | `c089e3a8` | `fbfe2191` |
|---|---|---|
| `TestAdaptiveWrapperOutcomeMapping` | 20.5 s | 20.1 s |
| `TestAdaptiveFirstFailureAndRootBudget` | 52.0 s | 53.0 s |

The timings are the same, so the timeout is a property of the CI profile on these runners, not a Phase 2E regression. It is recorded as Sprints ALN-59. The 60-minute watchdog was not raised here.

**Secret scan on dispatched runs.** A manually dispatched Main validation run has no base commit, so its secret scan reads all history. Both dispatched runs failed on one `generic-api-key` finding: `research/twoagent/README.md` line 110 at commit `8583527a` (2026-11-04). Checked by hand, the matched text is the prose `receipt/record/consumption`, not a secret. Push runs scan only their range, so they pass. No allowlist was added here. The finding is noted on ALN-59.

**Dispatch concurrency.** Main validation's concurrency group allows one pending run per commit, so a new dispatch cancels a pending one. The first `full-integration` dispatch (run 48810959066) was cancelled that way before it started. It was dispatched again once nothing else was pending.

The README's whole-repository race command (`-race -tags integration ./...`, 600-minute timeout) was **not** run. It does not fit the 120-minute CI job, and a local attempt here was stopped when its container was reclaimed. Race coverage is the three changed packages above plus the adaptive consumer.

## E4: old formats

**Suites.** The existing suites run on old formats through `LegacyFormat` in their fixtures (02-format §8 decision 5). Their passing runs above are the E4 regression.

**Frozen evidence stores.** Every tracked `.sqlite` file was replayed by `alan replay` built from the base before Task 3 (`c089e3a8`) and from `fe78de10`, and the reports were compared:

```sh
git worktree add /tmp/pre2e c089e3a8 && go -C /tmp/pre2e build -o /tmp/alan-pre2e ./cmd/alan
go build -o /tmp/alan-fe78 ./cmd/alan
python3 -I docs/foundational/phase2e/tools/e4_replay_compare.py . /tmp/alan-pre2e /tmp/alan-fe78
```

| Stores | Result |
|---|---|
| Tracked `.sqlite` files | 35 |
| Identical reports | 35 |
| Different | 0 |

- 34 are real stores, and both binaries accept them with the same report.
- The comparison drops one key: the `Admission` field that `fe78de10` adds is `null` for an old-format store, and it is ignored.
- The 35th file, `docs/foundational/phase3b7/evidence/qualification/apparatus-controls/archiver-input/nested/opaque.sqlite`, is a deliberate non-database control. Both binaries refuse it with "file is not a database".

## E6

E6 is recorded in [task5a-e6.md](task5a-e6.md):
- 0 disagreements with Replay on 100 stores;
- 1,818 logged-cell mutations, all rejected by both;
- it runs in every PR's CI.

## E7: cost (descriptive)

[`admission_cost_bench_test.go`](../../../internal/executor/admission_cost_bench_test.go) admits `n` unconsumed observations, one transaction each, into the same fixture. It does this once for format 3 and once for its digest counterpart, format 100. Then it replays the store. Run on an otherwise idle 4-CPU container, three counts of five iterations:

```sh
go test -run '^$' -bench BenchmarkAdmissionCost -benchtime=5x -count=3 ./internal/executor
```

| n | Format | Admit, ms (range of 3) | Replay, ms (range of 3) | Store bytes |
|---|---|---|---|---|
| 100 | 3 | 22–28 | 7.4–8.2 | 229,376 |
| 100 | 100 | 51–58 | 12.5–13.4 | 270,336 |
| 1000 | 3 | 207–249 | 58–69 | 577,536 |
| 1000 | 100 | 312–375 | 71–92 | 778,240 |

These are observations on one machine and one fixture, not claims. Comparing the medians of three counts:
- Admission is 2.3 times slower at n=100 and 1.6 times slower at n=1000.
- Replay is 1.7 times slower at n=100 and 1.3 times slower at n=1000.
- The store is 18% larger at n=100 and 35% larger at n=1000.

An earlier run at n=1000, made while other suites shared the CPU, found admission about 1.8 times slower and replay about equal. Timing on this container varies by that much.

## Legacy-option enforcement

02-format §8 decision 5 requires a CI check that fails if anything other than tests or evidence sets the legacy option.

`scripts/ci/check.py pr` now runs `legacy_format_guard()`:
- It searches `*.go` and `*.json` for `legacyformat`, ignoring case, because `encoding/json` matches field names case-insensitively.
- It allows `docs/`, `_test.go`, `testdata/` and the declaration in `internal/executor/store.go`, and rejects every other occurrence.

`scripts/ci/test_check.py` tests the guard with allowed and rejected examples, and against the repository.

**Limit of the guard.** It is a text search. A caller that set the field by reflection, or decoded JSON assembled at run time, would not be caught. That is the same limit decision 5 already states: purpose cannot be enforced in code.

## What qualification does not cover

- **Hypotheses.** Everything in the contract's hypotheses (W), (W_d) and (A) is assumed, not tested. In particular, the coordinated rewrites of a row together with its log record that (W_d) excludes are undetected by design (E3).
- **Review.** Task 3 (PR #72) was merged without a recorded review, so the plan's review gate was not met for it. This record does not supply that review.
- **One author.** The executor, the E6 checker and this record were all written by Claude. The shared readings are listed in [task5a-e6.md](task5a-e6.md).
- **Race.** The whole-repository race suite did not run (see above).
- **Runtime.** This qualifies the research executor only. The alan runtime port is Task 7's handoff and a separate pull request there.
