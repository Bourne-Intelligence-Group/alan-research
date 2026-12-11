# Phase 2E: an admission log for replay integrity

Status: **Tasks 1–3 merged; nothing qualified.** Task 3 (PR #72, merged as `b91d02dd` on 2026-12-09) built admission-log formats 100–109, and `Create` now writes 100–104 for new stores. That default is **unqualified**: migration (Task 4) is merged and the independent checker E6 agrees with Replay on the E1–E5 corpus ([task5a-e6.md](task5a-e6.md)), but CI enforcement of the legacy option, the race suite and the rest of Task 5 have not run. No claim in this contract is established until Task 5 qualifies it. Progress is tracked in [01-plan.md](01-plan.md).

## Question and boundary

**Question.** Can a new storage format let `Replay` detect any change, removal or truncation of the retained state that Thm 6.6 Part I recomputes from? That state is every observation descriptor, every run's program binding and initial projection, and every committed history row. A positive answer would replace hypothesis (W) of Part I by the strictly weaker hypothesis (W_d) for that state in the new format, against threat (a) below. The hypotheses are defined once, in "Hypotheses and tiers".

**Base.** `main` at `6b937802`, together with the witness in JakeFAU/alan-research#66 (`9b50c101`). The finding and the evidence that motivate this phase are:
- the manuscript revision note on Thm 6.6 Part I (`paper/alan-dissertation.md`, anchor `thm66-part1-writer`);
- `internal/executor/observation_immutability_witness_test.go` at `9b50c101`.

**The gap.** History retains only the selected observation's identifier (`history.selected_observation TEXT REFERENCES observations(id)`). Replay checks identity fields and canonical re-encoding of each stored descriptor (`internal/executor/replay.go:300–332` at `9b50c101`), but nothing relates a stored descriptor to the one admitted. The witness shows two edits that pass Replay with an identical report:
- a canonical edit to an unbound payload field of a selected observation;
- an edit to an unconsumed observation.

**The program binding has the same gap.** Program *bytes* are content-addressed and re-checked on every load (`store.go:502–560`, `program.go:117` at `9b50c101`), and need no further protection. The *binding* of a run to its program does:
- `runs.program_id` and `runs.initial` are ordinary columns (`store.go:106`). They are written once at run creation (`store.go:449`, `invocation.go:431`, `lifecycle.go:313`), and no code path updates them.
- Their only other copy is the `run_origins` descriptor in the same file (`store.go:459–463`).
- `Replay` loads the program named by `runs.program_id` (`replay.go:165–172`) and recomputes from `runs.initial` (`replay.go:177–185`).
- So a writer outside (W) can rebind a run to another stored program, or change its initial projection. If it rewrites the dependent history rows and the `run_origins` copy consistently, nothing in the store relates them to what was admitted.
- History rows have the same property. Deleting a run's last commits and resetting `runs.sequence`, the projection and the selected observation's `consumed_sequence` leaves a shorter history that is consistent with itself.

This phase therefore logs run creation and commits in addition to observation admission.

**Scope.** This phase covers the research executor in this repository only.
- The standalone runtime (`JakeFAU/alan`) has the same gap (JakeFAU/alan#36, witness JakeFAU/alan#37). Per `README.md:17` and alan `README.md:134`, any fix is ported there in a separate reviewed pull request that cites the originating commit. That port is not part of this contract.

## Threat model

**(a) Implemented by this phase: non-adversarial modification.**
- **Who can modify the store.** A process other than the owning executor, such as operator tooling, a test, a bug, a partial manual edit or storage-level damage, may change stored observation rows.
- **What the modifier does not do.** It does not change the admission log. In particular, it does not recompute digests, chain values or the head to match a change, and it does not restore an older copy of the store. This is hypothesis (W_d).
- **Obligation.** Under (a), `Replay` of a store in the new format must fail on any change to the logged state that leaves the admission log untouched. The logged state is listed in F2. Changes include an edit, a deletion or an insertion, and the obligation holds for selected and unconsumed observations, bound and unbound fields, canonical edits or not. The cases are listed under "Removal and rollback".

**(a) does not cover an adversarial writer.** The digest lives in the same SQLite file as the descriptor. Any writer able to change a descriptor can also recompute and replace its digest, the digest of every later admission, and any value derived from them. Such a rewrite violates (W_d) and is undetectable by `Replay` in this phase. The phase must retain a test that demonstrates exactly this. No result of this phase may be described as tamper-proofing, integrity against a malicious operator, or authentication of observation contents.

**(b) Designed for, not implemented: a hash chain plus an external anchor.**
- **What (b) adds.** Each admission record extends a hash chain. The chain head is periodically published to an append-only location outside the store (the anchor).
- **What (b) detects.** Under (b) and hypothesis (A), `Replay` given an anchor detects any rewrite of admissions at or before the anchored position, including a consistent rewrite of digests.
- **What (b) still does not detect.** Admissions after the last anchor remain under (W_d).
- **Design obligation for this phase.** The format introduced here must let (b) be added **without another storage-format bump** (see "Format design obligations").

## Hypotheses and tiers

Each hypothesis has exactly one definition. (W) is defined in the manuscript; (W_d) and (A) are defined here until the post-qualification note (Task 6) moves their definitions into the manuscript, after which this section points there instead. Everywhere else, in this contract, the plan, the manuscript `.md` and the `.tex`, a hypothesis is referred to by name only. The threats (a) and (b) above are threat-model labels, not hypotheses.

- **(W) trusted single writer.** Defined in the manuscript revision note on Thm 6.6 Part I (`paper/alan-dissertation.md`, anchor `thm66-part1-writer`). It is not restated here.
- **(W_d) no consistent rewrite of the admission log.** No writer other than the owning executor changes the admission log (F2): its records, chain values and head. "Changes" covers any of the following:
  - modifying, deleting or inserting a log record;
  - moving the head;
  - replacing the store, or the log within it, with an older copy.

  Other writers may modify any other part of the store, including every logged table.
- **(A) anchored-head integrity.** It has three parts:
  - the anchor location is append-only and is never rolled back;
  - each entry in it is a (position, chain value) pair that the store's log actually held when the entry was published;
  - the verifier obtains the latest entry from the anchor location itself at verification time. "Latest" means the entry with the greatest position present at the anchor location when `Replay` runs. Copies of anchor entries held inside the store (F3) are records only and are never trusted for freshness.

  (A) constrains the anchor location and the verifier's access to it, not the writers of the store.

**(W) ⇒ (W_d).** Under (W), the only writer is the owning executor. In the new format its only writes to the log are the append of a record and the matching advance of the head, both in the admitting transaction (F2, F6). It has no path that modifies or deletes a log record, moves the head backwards, or replaces the store; Task 1 must confirm this. So under (W), (W_d) holds. The converse fails. Suppose a process deletes an observation, edits a descriptor or rebinds a run's program, and leaves the log alone. It violates (W) but satisfies (W_d), and these are exactly the changes `Replay` must detect (E1, E2). So (W_d) is strictly weaker than (W), not merely different.

**(A) and (W_d).** No implication is claimed in either direction. (A) replaces (W_d) only for log positions at or before the latest anchored position. Later positions stay under (W_d).

### Removal and rollback

Two mechanisms carry the detection under (W_d):
- **The head.** It is a single row holding the log length and the last chain value, advanced in every admitting transaction.
- **The chain.** Each record's previous-link value must equal the chain value of the record before it.

`Replay` recomputes the log from the logged state, then requires contiguous positions, an unbroken chain, and a head equal to the last record. Coverage of each case:

| Case | Log and head left alone | Log and head rewritten to match |
|---|---|---|
| Edit of a logged row (descriptor, program binding, initial projection, history row) | Detected (E2) | Excluded by (W_d), not detected: witness E3a |
| (i) Deletion of a logged row, with its record | Middle record: chain break. Any record: length below the head. Detected (E2) | Excluded by (W_d), not detected: witness E3b |
| (ii) Suffix truncation of logged rows and their records | Length below the head. Detected (E2) | Excluded by (W_d), not detected: witness E3c |
| (iii) Whole-store rollback to an older valid copy | — (the head moves with the copy) | Excluded by (W_d), not detected: witness E3d |

Rollback (iii) cannot be detected by anything inside the store. Under (W_d) it is excluded by hypothesis, not detected, and this phase must not describe it any other way.

With (b) and (A), `Replay` is given the latest anchor entry (p, c). It fails unless the log has at least p records and the chain value at position p equals c. Within positions up to p, this detects all of the following, whether or not the log was rewritten to match:
- every case in the table;
- rollback to a copy taken before the latest anchor was published.

It does not detect rollback to a copy taken after the latest anchor, or a rewrite confined to positions after p. Those stay under (W_d). The (b) implementation, which is not part of this phase, must retain a witness for each of them.

### Tiers for Part I

Program *bytes* need no hypothesis in any tier: they are content-addressed and re-checked on every load. The *binding* of a run to its program and initial projection is retained state like any other, and it sits in the tier of the run's creation record. It is the run's effective program: `runs.program_id`, `runs.initial`, the `run_origins` row, and in composition formats the `composition_members` and `composition_bindings` rows and the profile-derived templates ([02-format.md](02-format.md) §2).

| Store and log range | Observations | Run → program binding and initial projection | History rows | Status |
|---|---|---|---|---|
| Formats 3, 4, 5, 17, 18 and their receipt-conflict promotions 6, 7, 8, 19, 20 | (W) | (W) | (W) | Stated in the manuscript (`thm66-part1-writer`) |
| Phase 2E format: migrated prefix (C1) | (W) | (W) | (W) | Implemented at Task 4 ([task4-implementation.md](task4-implementation.md)); unqualified until Task 5 |
| Phase 2E format: records admitted in it | (W_d) | (W_d) | (W_d) | Implemented at Task 3; unqualified until Task 5 |
| Phase 2E format with (b): positions at or before the latest anchor | (A) | (A) | (A) | Designed for, not implemented |
| Phase 2E format with (b): positions after the latest anchor | (W_d) | (W_d) | (W_d) | Designed for, not implemented |

A run created before migration keeps (W) for its binding, even when its later commits and observations are logged as admitted. A migrated prefix stays under (W) in every tier, because anchoring after migration certifies nothing about edits made before it. Neither (W) nor (W_d) covers an adversarial writer.

## Constraints

### C1. Migrated prefixes keep (W)
A migration can digest an existing observation only as it exists at migration time, so it certifies nothing about edits made before migration.
- **Marking.** Observations admitted before a store's migration must be marked as migrated, not admitted, in the new records.
- **Reporting.** `Replay` must report the migrated prefix separately.
- **Manuscript.** The manuscript must keep (W) for that prefix.
- **No "full strength" claims.** No report, summary or manuscript text may describe a migrated store as fully covered by (W_d).

### C2. Admission-time scope
- **When the digest is taken.** Each log record is computed inside the transaction that first writes the row it covers:
  - the observation insert (`insertObservation`), which covers both observations later selected by a commit and observations that are never consumed;
  - run creation (every `INSERT INTO runs` path);
  - the history insert of each commit.
- **Not a history-row digest alone.** Digests recorded only on history rows do not meet this contract.
- **Consumption.** The consumption update (`consumed_sequence`) is not part of the digested content. Consumption remains established by history (`selected_observation`) and the existing cross-table checks.

### C3. Per-format replay check
- **Old formats.** Every existing format replays exactly as today, under its recorded semantics. That includes the frozen stores under `docs/foundational/` (AGENTS.md §5; README.md:11 source binding). Old-format stores need no digest rows, and Replay must not start requiring them.
- **New formats.** Replay requires exactly one log record for every observation row, run row and history row. It fails on:
  - a missing, extra or mismatched record;
  - a gap in positions;
  - a broken chain;
  - a head that does not equal the last record.
- **Unknown future formats.** These are rejected, as today.
- **Frozen evidence.** No frozen evidence store may be migrated, rewritten or reopened for writing by this phase.

## Format design obligations

These are the decisions to be frozen in Task 1 of the plan. They are stated here as requirements, not chosen values.

- **F1. Digest.**
  - **Definition.** SHA-256 over a domain-separated encoding of the record kind and the exact retained bytes, with a fixed version tag per kind, such as `alan/observation-digest/v1`. The algorithm and tags are recorded per store, so they are not implicit.
  - **What it binds.**
    - *Observation records:* the descriptor bytes as stored, today's canonical JSON. These cover the observation identifier, run, kind, provenance, source, generation, obligation, operation and payload.
    - *Run records:* subject, generation, `program_id`, the `initial` bytes and the `run_origins` descriptor.
    - *Commit records:* the history row's key, epoch, source revision, selected observation, successor and intents.
- **F2. Admission log.** Log records live in an append-only table keyed by a per-store position (the admission ordinal), with a kind (`observation` | `run` | `commit`), a reference to the row covered, and exactly one record per logged row. The **head** is a single row (length, last chain value), advanced in the same transaction as each append.
  - **Mutable columns.** These are excluded from the digests, and replay still checks them against history as today:
    - `runs.epoch`, `runs.sequence` and `runs.projection`;
    - `observations.consumed_sequence`.
    - Task 1 must list every mutable column and justify its exclusion.
  - **(b)-ready fields.** The record also carries the chain fields that (b) needs, populated from the first admission in the new format:
    - previous-link value;
    - chain value;
    - origin (`admitted` | `migrated`).
  - **Under (a) too.** The chain and the head are checked in this phase. They carry the removal and truncation detection under (W_d) ("Removal and rollback"), so they are not only (b)-ready fields.
- **F3. Anchor slot.** The new format creates an anchor table, which stays empty under (a). It is a record of published (position, chain value) entries. Under (A), freshness comes from the anchor location, never from this table. (b) adds rows, the verifier's anchor input and verification code, but no schema.
  - A reader built for (a) must accept a store with anchor rows, report them as unverified, and not fail on them.
- **F4. Format numbering.** The new format must be a distinct format number for each existing format line it extends. Numbers come from the reserved band 100–109 in the [storage-format registry](../../format-registry.md), as explicit constants with no offset arithmetic. One meaning per number across research and `JakeFAU/alan`. The current research lines are 3 (ordinary), 4 (composition), 5 (reconciliation), 17 and 18 (composition drain and reconciliation drain), plus their receipt-conflict promotions 6, 7, 8, 19 and 20. These come from README.md:223 and from the constants in `store.go:72`, `composition_types.go:13–17`, `reconciliation_profile.go:13` and `receipt_conflict.go:26–29`. The existing promotion rules (for example receipt-conflict promotion) must have a defined counterpart for digest-format stores. The exact mapping is a Task 1 deliverable and must be reviewed before any code is written.
- **F5. Migration.** Migration is an explicit operation, never an automatic side effect of Open. It is atomic. It assigns `migrated` origin and chain positions to every existing observation, run and history row in a deterministic order, sets the head, and records the migration boundary. A crash before commit leaves the old format intact.
- **F6. Transactions.** Each log record and the head advance are written in the same transaction as the row they cover. A crash cut between a covered insert and its record must be impossible by construction, and must be shown by a crash test for each record kind.

## Required evidence and adverse controls

- **E1. Inverted witness.** For a new-format store, `TestWitnessReplayAcceptsUndetectableObservationEdit` must be inverted: both edits must make `Replay` fail. The original cases are retained, with their assertion flipped and a note citing `9b50c101`, never deleted. For an old-format store, the original non-detection must remain demonstrated, as evidence that (W) still applies there.
- **E2. Coverage negatives.** In each of the following the log and head are left alone, and each makes Replay fail with a reason that names the row or position:
  - edits:
    - an edit to a selected bound field;
    - an edit to a selected unbound field;
    - an edit to an unconsumed observation;
    - rebinding a run to another stored program, with its history and `run_origins` copy rewritten consistently;
    - an edit to a run's initial projection, likewise;
  - deletions:
    - deletion of an unconsumed observation;
    - deletion of a middle observation together with its record (chain break);
    - deletion of the last observation together with its record (length below the head);
  - truncation:
    - truncation of a run's last commits, with `runs` and `consumed_sequence` reset consistently;
    - truncation of the log suffix with the head left in place;
  - corrupt records:
    - an extra record;
    - a reordered position;
    - an edited digest;
    - an edited chain value;
    - an edited head;
  - composition and format (added at Task 1, [02-format.md](02-format.md) §3.6, §7):
    - an edit to a composition binding or member row;
    - a downgrade to an old format number that leaves the `admission_*` tables in place;
    - a `schema_version` change not explained by a logged `format` record;
    - a 100–109 store whose `metadata.lineage` names another repo or format line, which must be rejected with `ErrVersion` at the version gate ([02-format.md](02-format.md) §3.7).
- **E3. Boundary witnesses (required).** Each of the following **passes** Replay. Each is retained as a passing test that asserts non-detection, labelled as a (W_d) boundary and citing the row of "Removal and rollback" it witnesses:
  - **E3a.** A consistent rewrite of a logged row, its record, every later chain value and the head. There are two variants: an observation descriptor, and a run's program binding.
  - **E3b.** Deletion of a middle observation and its record, with later positions, chain values and the head rewritten.
  - **E3c.** Suffix truncation of observations, commits and records, with the head rewound.
  - **E3d.** Whole-store rollback: copy the store file, admit and commit more, restore the copy, then run Replay.
  - **E3e.** Downgrade with the log removed: drop the `admission_*` tables and rewrite `schema_version` and `user_version` to the old format number. This changes the log, so it is excluded by (W_d). Added at Task 1 ([02-format.md](02-format.md) §3.6).
  - **E3f.** Whole-store rollback in a current format, tier (W). Copy a format-3 store, commit more, restore the copy, and run Replay. It passes with the older report. This is retained as evidence that nothing in current formats detects a restore, so rollback is excluded only by (W).
    - It can be written now, against the base commit.
    - It stays passing after Phase 2E, because current formats keep (W).
    - The runtime has the same property, with no external anchor (JakeFAU/alan#36). Added at Task 1.
- **E4. Old formats.** All existing replay, recovery and process-crash suites pass unchanged. Replay of every frozen evidence store that the current suites already replay still succeeds with an unchanged report.
- **E5. Migration.** Migration is atomic under a crash. After migration, Replay reports the migrated prefix separately. It detects post-migration edits, deletions and truncations of admitted (not migrated) rows. Migrating a store twice is rejected or is a no-op.
- **E6. Independent check.** An independent checker that shares no `internal/executor` code recomputes digests and chain values from an exported store and agrees with Replay on all E1–E5 fixtures (AGENTS.md §6 step 4).
- **E7. Performance.** Record admission and Replay cost on the existing fixtures as descriptive observations only. Make no speed claim.

## Reconciliation and delivery

**Manuscript.** After qualification, append a further revision note to Thm 6.6 Part I. Do not edit the existing note. The new note:
- corrects the program bullet of the existing note: program bytes need no hypothesis, but the run → program binding is under (W) in current formats;
- defines (W_d) and (A) with the wording in "Hypotheses and tiers", once, and refers to (W), (W_d) and (A) by name everywhere else, in the `.md` and the `.tex`;
- states (W) ⇒ (W_d) and that the converse fails, so the hypothesis is shown to be weaker, not just different;
- gives the tier table, including the binding and history columns, with the (b) rows marked as not implemented until (b) itself is qualified;
- lists removal, truncation and rollback as excluded by (W_d), not detected, citing E3b–E3e, and states that rollback in current formats is excluded by (W), citing E3f;
- states that neither (W) nor (W_d) covers an adversarial writer.

The abstract and conclusion are edited in place only if they then state a replay-integrity claim. The `.tex` is updated to match and the PDF is rebuilt.

**Delivery.** One research pull request for the implementation and its evidence, on a branch, not merged without review. The runtime port is a later separate pull request against `JakeFAU/alan` (issue #36).

**Not claimed by this phase:**
- integrity against an adversarial writer;
- (b) itself;
- distributed or multi-host integrity;
- power-loss behaviour beyond the existing WAL/FULL contract;
- any change to Parts II–III of Thm 6.6.
