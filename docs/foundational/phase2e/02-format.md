# Phase 2E Task 1: format and threat-model freeze

Status: **frozen at the Task 1 review gate (PR #70, merged as `d39b746e`).** §3.4.1, §3.4.2 and the §8 decisions were added at Task 2. Task 3 (PR #72, `b91d02dd`) implemented the formats in §3 and made 100–104 the `Create` default; migration (§5) is Task 4. The implementation is unqualified until Task 5.

- **Purpose.** This document is the deliverable of [01-plan.md](01-plan.md) Task 1.
- **Contract.** [00-contract.md](00-contract.md). The hypotheses (W), (W_d) and (A) are used as defined there, and the tiers are referred to by name.
- **Source.** All line references are to `main` at `5d7bc6b5`. `internal/executor` is unchanged there since `9b50c101`.

## 1. Write paths at the base commit

**How the inventory was made.** I took every non-test `ExecContext` in `internal/executor` that writes a table Part I's recomputation reads (§2). I grepped for `INSERT`, `UPDATE`, `DELETE` and `REPLACE` statements on those tables, and for dynamic SQL. The only dynamic SQL is the schema DDL strings and `PRAGMA user_version`.
- **No deletes.** There is no non-test `DELETE` or `REPLACE` on any of these tables.
- **No other packages.** No package outside `internal/executor` writes them.

| Table | Statement | Location | Function | Kind |
|---|---|---|---|---|
| `metadata` | `INSERT INTO metadata` | `store.go:370` | `createStore` | creation |
| `metadata` | `UPDATE metadata SET schema_version` | `receipt_conflict.go:71` | `ensureReceiptConflictSchema` | promotion (mutable) |
| `PRAGMA user_version` | set | `store.go:373`, `receipt_conflict.go:81` | `createStore`, `ensureReceiptConflictSchema` | creation, promotion |
| `composition_profile` | `INSERT` | `composition_store.go:214` | `provisionComposition` | creation |
| `composition_roots`, `composition_static_members`, `composition_templates` | `INSERT` | `composition_store.go:223`, `:228`, `:235` | `provisionComposition` | creation (derived from the profile) |
| `reconciliation_profile` | `INSERT` | `reconciliation_profile.go:84` | (provision) | creation |
| `runs` | `INSERT INTO runs` | `store.go:449` | `createStore` | static run |
| `runs` | `INSERT INTO runs` | `invocation.go:431` | `AdmitInvocation` | invocation member run |
| `runs` | `INSERT INTO runs` | `lifecycle.go:313` | `DecideLifecycle` | retry run |
| `run_origins` | `INSERT` | `store.go:463`, `lifecycle.go:316` | `createStore`, `DecideLifecycle` | root, retry |
| `composition_bindings` | `INSERT` | `invocation.go:417` | `AdmitInvocation` | invocation |
| `composition_members` | `INSERT` | `invocation.go:445` | `AdmitInvocation` | invocation member run |
| `observations` | `INSERT` | `store.go:745` | `insertObservation` | admission |
| `observations` | `UPDATE … consumed_sequence` | `store.go:835` | `Commit` | consumption (mutable) |
| `history` | `INSERT` | `store.go:839` | `Commit` | commit |
| `runs` | `UPDATE … epoch=epoch+1` | `store.go:631` | `openStore` | activation (mutable) |
| `runs` | `UPDATE … sequence, projection` | `store.go:851` | `Commit` | commit (mutable) |
| `runs` | `UPDATE … projection` | `lifecycle.go:333` | `DecideLifecycle` | lifecycle (mutable) |

**Confirmations the plan requires.**
- `insertObservation` (`store.go:718–749`) is the only observation insert. It has seven callers:
  - `store.go:712`
  - `adapters.go:470`
  - `external.go:463`
  - `invocation.go:508`
  - `invocation_outcome.go:551`
  - `lifecycle.go:429`
  - `messages.go:476`
- `consumed_sequence` (`store.go:835`) is the only observation update.
- `Commit` (`store.go:839`) is the only history insert.
- Runs have exactly three insert paths. `runs.program_id` and `runs.initial` are never updated.
- Composition bindings and members are written only by `AdmitInvocation`. Templates are written only at provisioning, in the creation transaction.

## 2. What Part I recomputes from

`Replay` recomputes each run with `Reduce(p, projection, selected, id, seq, limits)` (`replay.go:213`). It compares the result with the stored history row (`replay.go:217–222`) and the intents table (`replay.go:220–227`). The inputs are:

- **The effective program `p`.**
  - **Bytes.** The program bytes are named by `runs.program_id` (`replay.go:165–172`). They are content-addressed and re-checked on load.
  - **Composition rebinding.** In composition formats, `boundCompositionProgram` (`invocation.go:98–122`) then rebinds the program from these sources:
    - the run's `composition_members` row;
    - the `composition_bindings` row of its invocation;
    - the bound `composition_templates` row (`invocation.go:67–97`);
    - `metadata.namespace`;
    - for a handoff caller, every template whose `Handoff.Caller` names the run (`invocation_handoff.go:154–198`).
- **The initial projection:** `runs.initial` (`replay.go:177–185`).
- **The selected observation:** `history.selected_observation`, joined to `observations.descriptor` (`replay.go:205–211`).
- **The run identity and sequence:** the run key and the history row's position.
- **`limits`:** a parameter of `Replay`, not read from the store. It is out of scope.

Two kinds of state are only checked, not used as inputs:
- **Derived and checked:** `history.successor` and `history.intents`, the `intents` rows, `runs.sequence` (`replay.go:230`), `runs.projection` (`reconcileProjection`, `replay.go:233`) and `observations.consumed_sequence` (`replay.go:207`, `:241–245`).
- **Authority, not recomputation:** `history.epoch` and `history.source_revision`, checked against `runs.epoch` and the subject revision (`replay.go:199`).

## 3. Admission log

### 3.1 Tables (F2, F3)

```sql
CREATE TABLE admission_profile(
  singleton INTEGER PRIMARY KEY CHECK(singleton=1),
  algorithm TEXT NOT NULL CHECK(algorithm='sha-256'),
  record_tag TEXT NOT NULL,          -- 'alan/admission-record/v1'
  chain_tag TEXT NOT NULL,           -- 'alan/admission-chain/v1'
  seed BLOB NOT NULL CHECK(length(seed)=32),
  migration_boundary INTEGER CHECK(migration_boundary IS NULL OR migration_boundary>=0));
CREATE TABLE admission_log(
  position INTEGER PRIMARY KEY CHECK(position>0),
  kind TEXT NOT NULL CHECK(kind IN ('store','binding','run','observation','commit','format')),
  ref TEXT NOT NULL,                 -- key of the covered row(s), canonical JSON
  digest BLOB NOT NULL CHECK(length(digest)=32),
  previous BLOB NOT NULL CHECK(length(previous)=32),
  chain BLOB NOT NULL CHECK(length(chain)=32),
  origin TEXT NOT NULL CHECK(origin IN ('admitted','migrated')),
  UNIQUE(kind, ref));
CREATE TABLE admission_head(
  singleton INTEGER PRIMARY KEY CHECK(singleton=1),
  length INTEGER NOT NULL CHECK(length>=0),
  chain BLOB NOT NULL CHECK(length(chain)=32));
CREATE TABLE admission_anchors(      -- empty under (a); a record only, never trusted for freshness
  position INTEGER PRIMARY KEY REFERENCES admission_log(position),
  chain BLOB NOT NULL CHECK(length(chain)=32),
  location TEXT NOT NULL,
  published TEXT NOT NULL);
```

### 3.2 Record kinds and what each digest binds (F1, C2)

Each record is written in the transaction that writes the rows it covers (F6), at the location shown.

| Kind | Written at | Binds |
|---|---|---|
| `store` (always position 1) | `createStore` | `metadata` creation columns (`schema_version`, `semantics`, `key_version`, `namespace`); the `composition_profile` and `reconciliation_profile` rows if present |
| `binding` | `AdmitInvocation`, after `invocation.go:417` | the `composition_bindings` row |
| `run` | each `INSERT INTO runs` path | `subject`, `generation`, `program_id` and `initial`; the `run_origins` row, or an explicit absence marker; the `composition_members` row, or an absence marker |
| `observation` | `insertObservation` | `id`, `subject`, `generation` and `descriptor` |
| `commit` | `Commit`, after `store.go:839` | every column of the `history` row |
| `format` | `ensureReceiptConflictSchema` | the old and new `schema_version` |

The tables derived from the profile (`composition_roots`, `composition_static_members`, `composition_templates`) are covered through the `store` record. Replay already requires them to equal what the profile derives (`validateCompositionStore`, `composition_store.go:277`, :309–356, reached from `replay.go:96`). So any change to them either breaks that check or needs a change to the logged profile.

Program rows get no record. Their identifier is their hash, and every effective-program input that names a program is logged in a `run` or `binding` record.

### 3.3 Mutable columns, excluded from digests

| Column | Writer | Why it is excluded | What still checks it |
|---|---|---|---|
| `runs.sequence` | `Commit` | derived | must equal the logged commit count (`replay.go:230`) |
| `runs.projection` | `Commit`, `DecideLifecycle` | derived | `reconcileProjection` against the recomputed projection (`replay.go:233`) |
| `observations.consumed_sequence` | `Commit` | derived | must match the logged commit that selects the observation (`replay.go:207`, `:241–245`) |
| `runs.epoch` | `openStore` | an authority counter, not an input to recomputation | history epochs ≤ `runs.epoch`, monotone (`replay.go:199`) |
| `metadata.schema_version`, `user_version` | promotion | changes legitimately once | must equal the `store` record's version transformed by the logged `format` records |

**`runs.epoch` is outside the digest.** A writer outside (W) that only raises `runs.epoch` does not change any recomputed value, so it does not affect Part I. Epoch authority is a Part II concern and is not claimed here.

### 3.4 Encoding (F1)

- **Fields.** Each field is a presence byte (`0` = SQL NULL, `1` = present). A present field follows it as an 8-byte big-endian length, then its bytes. Integers are 8-byte big-endian two's complement.
- **Digest.** `digest = SHA-256(enc(record_tag, kind, ref, fields of the kind in the order of §3.2))`. BLOBs are digested exactly as stored.
- **Chain.** `chain_i = SHA-256(enc(chain_tag, i, chain_{i-1}, digest_i))`, with `chain_0 = seed`. The `previous` column of record `i` holds `chain_{i-1}`.
- **Seed.** `seed = SHA-256(enc('alan/admission-seed/v1', namespace, creation schema_version))`, recorded in `admission_profile`. This is open decision 3.

#### 3.4.1 Field order and `ref` (pinned at Task 2)

The red tests rewrite the log with a test-side encoder (`internal/executor/admission_red_encoding_test.go`), so the field order is fixed here. TEXT is its UTF-8 bytes. INTEGER is 8 bytes. A BLOB is its stored bytes. A **nested row** is one field whose bytes are `enc` of that row's columns in table order, or SQL NULL when the row is absent. Because the first column of each nested row is NOT NULL, absence cannot be confused with a present row.

| Kind | `ref` (canonical JSON array of the key) | Fields after `record_tag`, `kind`, `ref` |
|---|---|---|
| `store` | `[]` | creation `schema_version`, `semantics`, `key_version`, `namespace`, creation `lineage`; nested `composition_profile` row; nested `reconciliation_profile` row |
| `binding` | `["<id>"]` | `id`, `invocation_id`, `descriptor` |
| `run` | `["<subject>",<generation>]` | `subject`, `generation`, `program_id`, `initial`; nested `run_origins` row (`kind`, `operation_id`, `predecessor_generation`, `descriptor`); nested `composition_members` row (`invocation_id`, `root_id`, `member`, `descriptor`) |
| `observation` | `["<id>"]` | `id`, `subject`, `generation`, `descriptor` |
| `commit` | `["<subject>",<generation>,<sequence>]` | `subject`, `generation`, `sequence`, `epoch`, `source_revision`, `selected_observation` (NULL when none), `successor`, `intents` |
| `format` | `[<old>,<new>]` | old and new `schema_version`, old and new `lineage` |

The chain input is `enc(chain_tag, i, chain_{i-1}, digest_i)`, with `i` as an INTEGER and the two hashes as BLOBs. A `run` record is written after the run's `run_origins` or `composition_members` row, in the same transaction.

#### 3.4.2 Error vocabulary and migration boundary (pinned at Task 2)

- **Log failures.** A Replay failure caused by the admission log wraps `ErrCorrupt`. Its message contains `admission` and names the covered row (observation id, run subject, history key), the log position, or `head`. An unexplained version change names `format`.
- **Gate failures.** A lineage or version mismatch at the version gate is `ErrVersion`, from both `Replay` and `Open`.
- **Migration crash point.** Inside its transaction, before commit, the migration calls `boundary.Reached` with `Boundary: "admission.migrate"` and `Phase: "pre-commit"`. E5's crash test injects its failure there.

### 3.5 Replay in digest formats (C3)

`Replay` must fail unless all of the following hold:
- **Profile.** `admission_profile` is present and its tags are recognised.
- **Positions.** They run contiguously from 1 to `admission_head.length`.
- **Records.**
  - Every record's `previous` equals the preceding record's `chain`, or the seed for position 1.
  - Every record's `chain` recomputes.
  - Every record's `digest` recomputes from the rows it covers.
- **Head.** It equals the last record.
- **Bijection.** Every covered row has exactly one record: each `runs`, `observations`, `history` and `composition_bindings` row, plus the `store` record and one `format` record per promotion.
- **Origins.** Every record at or before `migration_boundary` is `migrated`, and every later record is `admitted`.
- **Anchors.** Anchor rows are reported as unverified and do not cause failure (F3).

The report gains the log length, the migration boundary and the anchor count. No existing report field changes for old formats.

### 3.6 Downgrade

An old-format number written over a digest-format store would select the old replay branch, which never reads the log.

**Rule.** An old-format reader must reject a store in which any `admission_*` table exists. This follows the existing precedent: reconciliation tables in a non-reconciliation format are rejected (`receipt_replay.go:168–180`). It changes old-format behaviour only for stores that contain these tables, and no existing or frozen store does, so C3 is kept.

**Coverage.**
- *A downgrade that leaves the tables in place* is detected. This is a new E2 case.
- *A downgrade that drops the tables* changes the log, so it is excluded by (W_d) and not detected. It needs a new witness, E3e.

### 3.7 Lineage marker

**Why it is needed.** Research and alan share `SemanticVersion = "alan/1d/v1"` (`program.go:16` in each). So today's version gate (`readNamespace`, `store.go:923–949`) checks only the number, `user_version` and that string, and it cannot tell which repo, or which format line, a store belongs to. The 17–20 cross-open witness was rejected only for incidental reasons ([format registry](../../format-registry.md), Collisions). Formats 100–109 must not depend on that.

**Rule.** A 100–109 store carries an explicit lineage marker that the version gate reads and checks before any format-specific query.
- **Where it lives.** A new column, `metadata.lineage TEXT NOT NULL`, written once in the creation transaction and never updated. It is a column of `metadata` itself, not of an `admission_*` table, so it is visible to the first query the version gate makes.
- **Value.** `<repo>/<format line>/log-v1`, for example `alan-research/ordinary/log-v1`. A receipt-conflict promotion appends `+receipt-conflict`. The value for each number is fixed in the registry.
- **What the gate checks.** For a number in 100–109, the gate requires `(schema_version, lineage)` to equal a row of the registry's assignment table, which is compiled in as a lookup. Otherwise it returns `ErrVersion`, before `compositionProtocol` or any other format-specific read.
  - A marker beginning `alan/` is rejected by research.
  - alan's port, 110–119, must likewise reject `alan-research/`.
- **Absence.** For numbers outside 100–109, the gate requires the `lineage` column to be absent. This mirrors alan's asset-scope column check (alan `inspection_execution.go:523–524`), but by design rather than by accident. So an old-format number written over a 100–109 store fails at the gate as well as at the §3.6 table-presence check.
- **Promotion.** Receipt-conflict promotion updates `lineage` together with `schema_version`, in the same transaction, to the promoted row of the table. The `format` record (§3.2) binds the old and new pair.
- **Digest coverage.** The `store` record (§3.2) binds `metadata.lineage` with the other creation columns. So under (W_d), changing the marker without the log is detected.
- **Not a security mechanism.** The marker prevents misreading caused by a shared `SemanticVersion`. It is not authentication: any writer can set it, so it adds nothing beyond the gate (W), (W_d) and (A) already describe.

**Evidence (added to E2).**
- A research reader rejects a 100–109 store whose marker names another repo or line, with `ErrVersion` at the gate.
- The 17–20 cross-open witness is extended to 100–109 once alan has 110–119.

## 4. Format numbers (F4)

Numbers are assigned in the [storage-format registry](../../format-registry.md). Its rule is one meaning per number across research and `JakeFAU/alan`, with numbers looked up in a table, never computed by offset.

**Withdrawn.** An earlier draft proposed 21–30. That proposal is withdrawn: alan already uses 17–30 as its asset-scoped band (unscoped 3–16 plus `assetScopeFormatOffset = 14`, alan `asset_scopes.go:16`). The earlier note here said "runtime uses 9–16", which was incomplete.

**Reserved.** Phase 2E has the band 100–109. The registry's assignment was approved on 2026-11-28:
- 100–104 for the admission-log counterparts of 3, 4, 5, 17 and 18;
- 105–109 for their receipt-conflict promotions.

Each number is an explicit constant. The promotion mapping is a lookup table, not `+5`.

**Code changes.**
- `protocolSchemaNumber` (`receipt_conflict.go:25–36`) maps each of 100–109 to its protocol line through the same table.
- A separate predicate, `hasAdmissionLog(n)`, selects the digest branch.
- The existing offset code for 6–8 and 19–20 is unchanged (C3).

**Found while checking (registry, Collisions).** Research 17–20 and alan 17–20 are live collisions with different meanings, not shared lineage. Phase 2E adds nothing to those numbers. It extends them only by mapping research 17 and 18 into 103 and 104.

## 5. Migration (F5)

- **Interface.** An explicit library call and a CLI subcommand (open decision 2). It is never run on `Open`, and it refuses frozen evidence paths.
- **Atomicity.** It runs in one transaction:
  - create the `admission_*` tables;
  - append `migrated` records in a deterministic order:
    1. `store`;
    2. `binding` by `id`;
    3. `run` by (`subject`, `generation`);
    4. `observation` by `id`;
    5. `commit` by (`subject`, `generation`, `sequence`);
  - set the head and `migration_boundary`;
  - rewrite `schema_version` and `user_version` to the digest number.
- **Pre-migration promotions.** These are not reconstructed. The `store` record of a migrated store binds its version at migration time.
- **Crash or repeat.** A crash before commit leaves the old format. Migrating a store that is already in a digest format is rejected.

## 6. How (b) extends this without a format bump

(b) reads only `admission_log.position`, `admission_log.chain` and `admission_head`, all of which exist under (a). It adds three things:
- a verifier input: the latest anchor entry (p, c), read from the anchor location at verification time (A);
- rows in `admission_anchors`;
- publishing code.

Replay with an anchor input fails unless the log has at least `p` records and `chain_p = c`. A reader built for (a) reports anchor rows as unverified (§3.5). **No schema or format-number change is needed.**

## 7. Proposed contract amendments

These are made in the same pull request.
- **Tier table.** The binding column covers the effective program: `runs.program_id`, `runs.initial`, `run_origins`, and the composition binding and member rows.
- **E2.** Add these cases:
  - an edit to a composition binding or member row;
  - a downgrade that leaves the `admission_*` tables in place;
  - an edit to `schema_version` that is not explained by a `format` record.
- **E3f.** Add a witness for whole-store rollback in a current format (tier (W)), alongside E3d for digest formats.
- **E3e.** Add a witness for a downgrade that drops the log tables and rewrites the version.

## 8. Review question and open decisions

**Review question (01-plan Task 1):** does any choice force a format bump for (b), leave a write path to a logged table unlogged, or exclude a column that Part I's recomputation reads?
- **Answer proposed here:** no on all three.
  - §6 needs no new schema.
  - §1 and §3.2 log every write path except the excluded mutable columns of §3.3.
  - None of the columns §3.3 excludes is an input to Part I's recomputation. Each is either derived and checked, or authority state outside Part I.

**Open decisions.** All six were decided by 2026-12-08: 1 and 5 at the Task 1 review, and 2, 3, 4 and 6 (the merged proposals) together with the legacy option's name when Task 2 started.
1. **Format numbers.** **Decided 2026-11-28.**
   - The 100–109 assignment in the registry is approved, together with the lineage markers (§3.7).
   - 17–20 are recorded only, with no renumbering. The cross-open witness is retained.
   - The runtime port takes 110–119 from alan's half of the registry (Task 7).
2. **Migration interface.** **Decided.** Both a library call, `MigrateAdmissionLog(ctx, path, limits) error`, and a CLI subcommand.
3. **Chain seed.** **Decided.** §3.4, the same rule for fresh and migrated stores, with the migrated prefix forming the start of the chain.
4. **Unconsumed observations of closed runs.** **Decided.** Replay reports their count. They are covered by the digest either way.
5. **Default for new stores.** **Decided.** Research's `Create` defaults to the digest formats 100–104.
   - **Old formats** (3–8, 17–20) stay creatable for frozen evidence and for tests only, through an explicit, named legacy option, `Provision.LegacyFormat bool` (named 2026-12-08).
   - **Enforcement.** Purpose cannot be enforced in code, so a CI check (Task 5) fails if any non-test, non-evidence caller sets the legacy option.
   - **Existing stores** keep their format on reopen. Nothing migrates implicitly (F5).
   - **Existing test suites** stay on old formats: Task 3 sets `LegacyFormat` in their fixtures, so they remain the E4 regression (ruled 2026-12-08).
6. **Program rows.** **Decided.** No record (§3.2).

**Found at Task 2: composition binding and member rows.** In format 17, the derivation checks already reject the edits probed: a binding's depth, a member's owner, and a member's initial projection (`TestCompositionDynamicRowEditsDetectedWithoutLog`). These rows are rebuilt from the profile, the namespace and the admitted operation. So under (W) their exposure comes through the profile and templates, which in the new format sit in the `store` record. The `binding` record and the member fields of the `run` record are still required (C3 bijection). This is a bounded observation from one fixture and three edits. It does not change the tier table, which states the hypothesis needed, not the checks that happen to apply.
