# Phase 2E: observation admission digests for replay integrity

Status: **contract and plan only.** Nothing in this phase has been built, run or qualified.

## Question and boundary

**Question.** Can a new storage format let `Replay` detect any change to a retained observation descriptor after admission? That would replace hypothesis (W) of Thm 6.6 Part I by the strictly weaker hypothesis (W_d) for observations admitted in that format, against threat (a) below. The hypotheses are defined once, in "Hypotheses and tiers".

**Base.** `main` at `6b937802`, together with the witness in JakeFAU/alan-research#66 (`9b50c101`). The finding and the evidence that motivate this phase are:
- the manuscript revision note on Thm 6.6 Part I (`paper/alan-dissertation.md`, anchor `thm66-part1-writer`);
- `internal/executor/observation_immutability_witness_test.go` at `9b50c101`.

**The gap.** History retains only the selected observation's identifier (`history.selected_observation TEXT REFERENCES observations(id)`). Replay checks identity fields and canonical re-encoding of each stored descriptor (`internal/executor/replay.go:300–332` at `9b50c101`), but nothing relates a stored descriptor to the one admitted. The witness shows two edits that pass Replay with an identical report:
- a canonical edit to an unbound payload field of a selected observation;
- an edit to an unconsumed observation.

Programs are out of scope. They are already content-addressed and re-checked on every load (`store.go:502–560`, `program.go:117` at `9b50c101`).

**Scope.** This phase covers the research executor in this repository only.
- The standalone runtime (`JakeFAU/alan`) has the same gap (JakeFAU/alan#36, witness JakeFAU/alan#37). Per `README.md:17` and alan `README.md:134`, any fix is ported there in a separate reviewed pull request that cites the originating commit. That port is not part of this contract.

## Threat model

**(a) Implemented by this phase: non-adversarial modification.**
- **Who can modify the store.** A process other than the owning executor, such as operator tooling, a test, a bug, a partial manual edit or storage-level damage, may change stored observation rows.
- **What the modifier does not do.** It does not deliberately recompute and rewrite the admission digest so that it matches the changed descriptor. This is hypothesis (W_d).
- **Obligation.** Under (a), `Replay` of a store in the new format must fail on any change to any admitted observation descriptor: selected or unconsumed, bound or unbound fields, canonical or not.

**(a) does not cover an adversarial writer.** The digest lives in the same SQLite file as the descriptor. Any writer able to change a descriptor can also recompute and replace its digest, the digest of every later admission, and any value derived from them. Such a rewrite violates (W_d) and is undetectable by `Replay` in this phase. The phase must retain a test that demonstrates exactly this. No result of this phase may be described as tamper-proofing, integrity against a malicious operator, or authentication of observation contents.

**(b) Designed for, not implemented: a hash chain plus an external anchor.**
- **What (b) adds.** Each admission record extends a hash chain. The chain head is periodically published to an append-only location outside the store (the anchor).
- **What (b) detects.** Under (b) and hypothesis (A), `Replay` given an anchor detects any rewrite of admissions at or before the anchored position, including a consistent rewrite of digests.
- **What (b) still does not detect.** Admissions after the last anchor remain under (W_d).
- **Design obligation for this phase.** The format introduced here must let (b) be added **without another storage-format bump** (see "Format design obligations").

## Hypotheses and tiers

Each hypothesis has exactly one definition. (W) is defined in the manuscript; (W_d) and (A) are defined here until the post-qualification note (Task 6) moves their definitions into the manuscript, after which this section points there instead. Everywhere else, in this contract, the plan, the manuscript `.md` and the `.tex`, a hypothesis is referred to by name only. The threats (a) and (b) above are threat-model labels, not hypotheses.

- **(W) trusted single writer.** Defined in the manuscript revision note on Thm 6.6 Part I (`paper/alan-dissertation.md`, anchor `thm66-part1-writer`). It is not restated here.
- **(W_d) no consistent digest rewrite.** No writer consistently rewrites admission digests: no process other than the owning executor's admission path writes an admission digest or chain record so that it matches a changed descriptor. Writers may otherwise modify the store.
- **(A) anchored-head integrity.** Every chain head recorded at the external anchor is the head the store had when it was published, and the anchor has not been rewritten. (A) constrains the anchor location, not the writers of the store.

**(W) ⇒ (W_d).** Under (W), the only writer is the owning executor. In the new format its only write to digest and chain records is the append at admission (F2), and it has no path that rewrites a descriptor, a digest or a chain value (to be confirmed in Task 1). So under (W) no writer rewrites a digest at all, and (W_d) holds. The converse fails: a process that edits a descriptor and leaves the digest records alone violates (W) but satisfies (W_d), and that is exactly the edit `Replay` must detect (E1). So (W_d) is strictly weaker than (W), not merely different.

**(A) and (W_d).** No implication is claimed in either direction. (A) replaces (W_d) only for admissions at or before the last anchored position; later admissions stay under (W_d).

**Tiers for Part I (observations).** Programs need no hypothesis in any tier: they are content-addressed and re-checked on every load.

| Store and observation range | Hypothesis | Status |
|---|---|---|
| Formats 3, 4, 5, 17, 18 and their receipt-conflict promotions 6, 7, 8, 19, 20 | (W) | Stated in the manuscript (`thm66-part1-writer`) |
| Phase 2E format: migrated prefix (C1) | (W) | Planned, this phase |
| Phase 2E format: observations admitted in it | (W_d) | Planned, this phase |
| Phase 2E format with (b): admissions at or before the last anchored position | (A) | Designed for, not implemented |
| Phase 2E format with (b): admissions after the last anchored position | (W_d) | Designed for, not implemented |

A migrated prefix stays under (W) in every tier, because anchoring after migration certifies nothing about edits made before it. Neither (W) nor (W_d) covers an adversarial writer.

## Constraints

### C1. Migrated prefixes keep (W)
A migration can digest an existing observation only as it exists at migration time, so it certifies nothing about edits made before migration.
- **Marking.** Observations admitted before a store's migration must be marked as migrated, not admitted, in the new records.
- **Reporting.** `Replay` must report the migrated prefix separately.
- **Manuscript.** The manuscript must keep (W) for that prefix.
- **No "full strength" claims.** No report, summary or manuscript text may describe a migrated store as fully covered by (W_d).

### C2. Admission-time scope
- **When the digest is taken.** It is computed inside the same transaction that first admits the observation (`insertObservation`). That covers both observations later selected by a commit and observations that are never consumed.
- **Not a history-row digest.** A digest recorded only on history rows does not meet this contract.
- **Consumption.** The consumption update (`consumed_sequence`) is not part of the digested content. Consumption remains established by history (`selected_observation`) and the existing cross-table checks.

### C3. Per-format replay check
- **Old formats.** Every existing format replays exactly as today, under its recorded semantics. That includes the frozen stores under `docs/foundational/` (AGENTS.md §5; README.md:11 source binding). Old-format stores need no digest rows, and Replay must not start requiring them.
- **New formats.** Replay requires a digest record for every observation row and fails on a missing, extra or mismatched record.
- **Unknown future formats.** These are rejected, as today.
- **Frozen evidence.** No frozen evidence store may be migrated, rewritten or reopened for writing by this phase.

## Format design obligations

These are the decisions to be frozen in Task 1 of the plan. They are stated here as requirements, not chosen values.

- **F1. Digest.**
  - **Definition.** SHA-256 over a domain-separated encoding of the exact retained descriptor bytes, with a fixed version tag such as `alan/observation-digest/v1`. The algorithm and tag are recorded per store, so they are not implicit.
  - **What it binds.** The digest binds the descriptor bytes as stored: today's canonical JSON. It covers the observation identifier, run, kind, provenance, source, generation, obligation, operation and payload.
- **F2. Records.** Admission digests live in an append-only table keyed by a per-store admission ordinal, referencing the observation identifier, with exactly one record per observation.
  - **(b)-ready fields.** The record also carries the chain fields that (b) needs, populated from the first admission in the new format:
    - previous-link value;
    - chain value;
    - origin (`admitted` | `migrated`).
- **F3. Anchor slot.** The new format creates an anchor table, which stays empty under (a). (b) adds rows and verification code, not schema.
  - A reader built for (a) must accept a store with anchor rows, report them as unverified, and not fail on them.
- **F4. Format numbering.** The new format must be a distinct format number for each existing format line it extends. The current research lines are 3 (ordinary), 4 (composition), 5 (reconciliation), 17 and 18 (composition drain and reconciliation drain), plus their receipt-conflict promotions 6, 7, 8, 19 and 20. These come from README.md:223 and from the constants in `store.go:72`, `composition_types.go:13–17`, `reconciliation_profile.go:13` and `receipt_conflict.go:26–29`. The existing promotion rules (for example receipt-conflict promotion) must have a defined counterpart for digest-format stores. The exact mapping is a Task 1 deliverable and must be reviewed before any code is written.
- **F5. Migration.** Migration is an explicit operation, never an automatic side effect of Open. It is atomic. It assigns `migrated` origin and chain positions to all existing observations in a deterministic order, and records the migration boundary. A crash before commit leaves the old format intact.
- **F6. Transactions.** Digest and chain records are written in the same transaction as the observation insert. A crash cut between insert and digest must be impossible by construction and must be shown by a crash test.

## Required evidence and adverse controls

- **E1. Inverted witness.** For a new-format store, `TestWitnessReplayAcceptsUndetectableObservationEdit` must be inverted: both edits must make `Replay` fail. The original cases are retained, with their assertion flipped and a note citing `9b50c101`, never deleted. For an old-format store, the original non-detection must remain demonstrated, as evidence that (W) still applies there.
- **E2. Coverage negatives.** Each of the following makes Replay fail, with a reason that names the observation:
  - an edit to a selected bound field;
  - an edit to a selected unbound field;
  - an edit to an unconsumed observation;
  - a deleted digest record;
  - an extra digest record;
  - a reordered ordinal;
  - an edited digest;
  - an edited chain value.
- **E3. Adversarial boundary witness (required).** A consistent rewrite of a descriptor, its digest and every later chain value **passes** Replay. It violates (W_d) and is retained as a passing test that asserts non-detection, labelled as the (a) boundary.
- **E4. Old formats.** All existing replay, recovery and process-crash suites pass unchanged. Replay of every frozen evidence store that the current suites already replay still succeeds with an unchanged report.
- **E5. Migration.** Migration is atomic under a crash. After migration, Replay reports the migrated prefix separately and detects post-migration edits to admitted (not migrated) observations. Migrating a store twice is rejected or is a no-op.
- **E6. Independent check.** An independent checker that shares no `internal/executor` code recomputes digests and chain values from an exported store and agrees with Replay on all E1–E5 fixtures (AGENTS.md §6 step 4).
- **E7. Performance.** Record admission and Replay cost on the existing fixtures as descriptive observations only. Make no speed claim.

## Reconciliation and delivery

**Manuscript.** After qualification, append a further revision note to Thm 6.6 Part I. Do not edit the existing note. The new note:
- defines (W_d) and (A) with the wording in "Hypotheses and tiers", once, and refers to (W), (W_d) and (A) by name everywhere else, in the `.md` and the `.tex`;
- states (W) ⇒ (W_d) and that the converse fails, so the hypothesis is shown to be weaker, not just different;
- gives the tier table, with the (b) rows marked as not implemented until (b) itself is qualified;
- states that neither (W) nor (W_d) covers an adversarial writer.

The abstract and conclusion are edited in place only if they then state a replay-integrity claim. The `.tex` is updated to match and the PDF is rebuilt.

**Delivery.** One research pull request for the implementation and its evidence, on a branch, not merged without review. The runtime port is a later separate pull request against `JakeFAU/alan` (issue #36).

**Not claimed by this phase:**
- integrity against an adversarial writer;
- (b) itself;
- distributed or multi-host integrity;
- power-loss behaviour beyond the existing WAL/FULL contract;
- any change to Parts II–III of Thm 6.6.
