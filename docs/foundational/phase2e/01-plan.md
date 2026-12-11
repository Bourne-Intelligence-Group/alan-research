# Phase 2E plan: an admission log for replay integrity

The contract is [00-contract.md](00-contract.md). Status: Task 1 merged (PR #70). Task 2 merged (PR #71), recorded in [task2-red.md](task2-red.md). Task 3 merged (PR #72, `b91d02dd`, 2026-12-09), recorded in [task3-implementation.md](task3-implementation.md). PR #72 has no recorded review: it was merged by the maintainer without a GitHub review, so the review gate below was not met for Task 3. Its `Create` default (formats 100–104) is live on `main` and was qualified at Task 5. Task 4 merged (PR #87), recorded in [task4-implementation.md](task4-implementation.md). Task 5a, the E6 independent checker, is recorded in [task5a-e6.md](task5a-e6.md): no disagreement with Replay on the E1–E5 corpus. Task 5b is recorded in [03-qualification.md](03-qualification.md): the Phase 2E suites, full CI suites, E4 frozen stores, E7 and the legacy-option CI guard. Task 6 added the Phase 2E revision note to Thm 6.6 Part I in the `.md` and `.tex` (anchor `thm66-part1-2e`) and rebuilt the PDF. Task 7, the comment on alan#36, has not started.

## Global constraints
- **Branches and review.** Work on one branch per task, with a review gate between tasks. Nothing is merged without review.
- **Frozen evidence.** No edits to frozen evidence, old model or historical test files under `docs/foundational/`.
- **Tests first.** Each behaviour task starts with a failing test (AGENTS.md §6). Each test that turns from red to green is committed with its red state recorded.
- **Old formats.** Existing format semantics are preserved byte for byte (contract C3).
- **Commit discipline.** Every claimed run records the exact command, the commit and the result. Nothing is reported as run unless it ran (AGENTS.md §6).

## Task 1: Format and threat-model freeze (review gate)
Deliverable: `02-format.md`, reviewed before any code is written. Its contents:
- the exact table and column definitions for the log records, the head and the anchor slot (F2, F3);
- every mutable column of a logged table, with the justification for excluding it from the digests (F2);
- the digest encoding and version tag (F1);
- the format-number mapping for every existing format line and every promotion rule (F4);
- the migration algorithm and boundary record (F5);
- the list of every write path to `observations`, `runs`, `run_origins` and `history` at the base commit. There are three `INSERT INTO runs` paths: `store.go:449`, `invocation.go:431` and `lifecycle.go:313`;
- confirmation that `insertObservation` is the only observation insert path and `consumed_sequence` the only observation update;
- confirmation that the executor's only log writes are a record append and a head advance, with no path that modifies or deletes a record, moves the head backwards, or replaces the store. This is the premise of (W) ⇒ (W_d) in the contract's "Hypotheses and tiers".

The deliverable also covers how (b) would extend the design without a format bump: what (b) adds, which fields it reads, and the reader behaviour for anchor rows.

**Review question:** does any choice force a format bump for (b), leave a write path to a logged table unlogged, or exclude a column that Part I's recomputation reads?

## Task 2: Red tests
Add new-format fixtures and the tests below. Record which fail, and why, before any implementation exists:
- the E1 inverted witness for new-format stores;
- the E2 coverage negatives;
- the E3a–E3f boundary witnesses. E3f (old-format rollback) needs no new format and can go green at the base commit;
- the E5 migration tests;
- an E4 regression run over the old-format suites at the base commit.

## Task 3: New format and admission digest
Implement:
- the new format's schema creation;
- the log record and head write inside each covered transaction: observation insert, run creation and commit (F6);
- the per-format replay check (C3).

E1–E3 and the E4 regression suites must pass. Add the F6 crash tests: for each record kind, no cut separates the covered insert from its log record and head advance.

## Task 4: Migration
Implement the explicit migration operation (F5) and the migrated-prefix reporting in `Replay` (C1). E5 must pass, including crash-before-commit and repeated migration.

## Task 5: Independent check and qualification
Build the E6 independent checker. It must share no `internal/executor` code and use only the standard library. Then run all of the following, recording commands, the commit and the results in `03-qualification.md`:
- full ordinary, integration and race suites per README.md;
- the CI scopes in `scripts/ci/check.py`;
- the E4 replay of frozen evidence stores;
- the E7 cost observations.

## Task 6: Manuscript reconciliation
Append the post-qualification revision note to Thm 6.6 Part I, as described in the contract's reconciliation section, and update the `.tex`. The note uses the hypothesis names and tier table from "Hypotheses and tiers" unchanged. Check the abstract and conclusion. Rebuild the PDF. Update the claim ledger (C48) in the review records.

## Task 7: Runtime handoff
Comment on JakeFAU/alan#36 with:
- the originating research commit;
- the format mapping;
- the regression cases.

The alan port itself is a separate pull request under that repository's process. It is not part of this plan's delivery.

## Open decisions for Task 1
1. **Format numbers.** New numbers, taken from the reserved band 100–109 in the [storage-format registry](../../format-registry.md). Settled: the 21–30 proposal is withdrawn because alan uses 17–30.
2. **Migration interface.** A CLI subcommand, a library call, or both. Migration must never happen on Open.
3. **Chain seed.** What the chain seed is for a fresh store, and for a migrated store, where the migrated prefix forms the start of the chain.
4. **Unconsumed observations of closed runs.** Whether these are reported separately by Replay. They are covered by the digest either way.
