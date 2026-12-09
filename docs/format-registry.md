# Storage-format registry (research half)

**Rule.** Across `JakeFAU/alan-research` and `JakeFAU/alan`, each storage-format number has exactly one meaning.
- **Not cross-recognition.** The rule does not mean either repo must open the other's stores. It means a number never denotes two different formats.
- **Who assigns.** New numbers are assigned here (research) or in the runtime's registry (alan) before any code uses them.
- **The other half.** The runtime's half lives in `JakeFAU/alan` and is maintained there.

**Format numbers are opaque.** A format number is looked up in a table. It is not computed by offset arithmetic, such as `+3` for receipt-conflict promotion or `+14` for alan's asset-scope band. New formats must not extend any offset scheme. Existing offset code stays as it is (frozen semantics) and is listed here for each number it produces.

Line references are to `main` at `5d7bc6b5` (research) and `origin/main` at `b42bd40` (alan).

## Research numbers

| Number | Repo | Line | Meaning | Governing constant | Status |
|---|---|---|---|---|---|
| 1, 2 | research | — | Pre-protocol schemas | none; rejected before activation (README.md:223) | Retired. They are never reassigned. |
| 3 | research | ordinary | ordinary protocol | `SchemaVersion` (`internal/executor/store.go:72`) | Live. Shared lineage with alan 3 (see below). |
| 4 | research | composition v1 | composition profile `alan/composition/v1` | `compositionSchemaVersion` (`composition_types.go:13`) | Live. Shared lineage with alan 4. |
| 5 | research | reconciliation v1 | composition plus reconciliation, v1 | `reconciliationSchemaVersion` (`reconciliation_profile.go:13`) | Live. Shared lineage with alan 5. |
| 6 | research | ordinary + receipt conflict | 3 promoted on the first retained losing receipt | `SchemaVersion + receiptConflictSchemaOffset` (`receipt_conflict.go:12`, `:16`) | Live. Shared lineage with alan 6. |
| 7 | research | composition v1 + receipt conflict | 4 promoted | `compositionSchemaVersion + receiptConflictSchemaOffset` (`receipt_conflict.go:12`, `:17`) | Live. Shared lineage with alan 7. |
| 8 | research | reconciliation v1 + receipt conflict | 5 promoted | `reconciliationSchemaVersion + receiptConflictSchemaOffset` (`receipt_conflict.go:12`, `:18`) | Live. Shared lineage with alan 8. |
| 9–16 | alan | — | runtime-only formats | alan's registry | Not used by research. |
| 17 | research | composition drain v2 | composition profile `alan/composition/v2` | `compositionDrainSchemaVersion` (`composition_types.go:16`) | **Collision** with alan 17 |
| 18 | research | reconciliation drain v2 | composition v2 plus reconciliation | `reconciliationDrainSchemaVersion` (`composition_types.go:17`) | **Collision** with alan 18 |
| 19 | research | composition drain v2 + receipt conflict | 17 promoted | literal `19` (`receipt_conflict.go:18`, `:26–28`) | **Collision** with alan 19 |
| 20 | research | reconciliation drain v2 + receipt conflict | 18 promoted | literal `20` (`receipt_conflict.go:18`, `:29–31`) | **Collision** with alan 20 |
| 21–30 | alan | — | alan asset-scoped band (alan 7–16 + 14) | alan's registry | Not used by research. The proposal to use these for Phase 2E is withdrawn. |
| 100–109 | research | Phase 2E admission log | see "Phase 2E assignment" | `admissionLines` (`internal/executor/admission.go`) | **Live** from Phase 2E Task 3. `Create` defaults to 100–104. |

## Shared lineage (3–8)

**Common origin.** alan was extracted from research on 2026-11-03 (alan `ed47436`, "Extract the ALAN single-host runtime"). The research state it was extracted from is the split commit `003dc9c4` (2026-11-02, the merge of research #38). That commit already defines 3, 4, 5 and the receipt-conflict promotions 6, 7 and 8 (`receipt_conflict.go` at `003dc9c4`). alan carries the same constants (alan `store.go:74`, `composition_types.go:13`, `reconciliation_profile.go:13`, `receipt_conflict.go:12`).

**Compared after the split (2026-11-28).** Neither repo has changed what any of 3–8 means since `003dc9c4`, on the evidence below. The four points compared:
- research `003dc9c4` (the split);
- research `5d7bc6b5`;
- alan `ed47436` (the extraction);
- alan `b42bd40`.

The evidence, constant by constant:
- **Values.** `SchemaVersion = 3`, `compositionSchemaVersion = 4`, `reconciliationSchemaVersion = 5` and `receiptConflictSchemaOffset = 3` are identical at all four points.
- **DDL.**
  - research HEAD and the split have identical DDL statement sets.
  - alan's extraction equals the split. alan HEAD adds four statements, each gated to formats outside 3–8:
    - `admissions_observation_id`, for format 15 (alan `store.go:476`);
    - `adapter_dispatch_admissions`, for format 9 and later (`store.go:504`);
    - `capability_asset_scopes` and `metadata.asset_scope_digest`, for the scoped band (`asset_scopes.go:81`, `:89`).
- **On-disk schema.**
  - **Method.** One fixture per number, made with the split-era seeding of `TestReceiptConflictCrash`. The research HEAD fixtures set the v1 profile explicitly, because HEAD's `Create` now defaults composition to v2 (formats 17 and 18). That is a creation default, not a change of meaning.
  - **Schema and metadata.** Each format's `sqlite_schema` SQL, `user_version` and metadata are byte-identical across all four points.
  - **Profile.** The `composition_profile` descriptors are identical once namespace-derived hashes are masked.
- **Cross-open.** research HEAD and alan HEAD each replay, inspect and open the other's 3–8 stores and the split's 3–8 stores. That is 126 reads, all accepted.
- **Gating code.** Every post-split commit touching the gating predicates keeps their values for 3–8 unchanged:
  - research: `3d1d63fa`;
  - alan: `1a03cd2`, `0b0cf72`, `08e493e`, `2c0ca65`, `88d8f0b`, `7f722f4`, `3fc4c4c`, `1b8719a`.

  Those commits either extend the predicates to new numbers, or add stricter reader checks to 3–8 stores that reject contents a 3–8 writer cannot produce. An example is alan `2c0ca65`, which rejects continuation-tagged admissions in format 3.

The generator is `docs/foundational/phase2e/witness/xopen/formats38_gen_test.go.in`. To produce v1 stores at research HEAD, set `Version: compositionProtocolVersion` in it. The reader is the same `read_test.go.in`.

**Limit.** The fixtures are one store per number. That every store valid at the split also passes alan's later reader checks is argued from the diffs, not exhaustively tested.

## Collisions (17–20)

These are live collisions, not shared lineage.
- **Research.** 17–20 were introduced on 2026-11-16 at `3d1d63fa` ("Align composition closure with descendant settlement"). That commit is not an ancestor of the split commit `003dc9c4`.
- **alan.** alan has never defined the drain formats: neither constant appears anywhere in its history.
- **alan's band.** alan assigned 17–30 on 2026-11-24 at `3fc4c4c` ("Bind retained adapter inputs to authorized capabilities"), as its asset-scoped band: unscoped 3–16 plus `assetScopeFormatOffset = 14` (alan `asset_scopes.go:16`).

| Number | Research meaning | alan meaning |
|---|---|---|
| 17 | composition drain v2 | asset-scoped 3 (ordinary) |
| 18 | reconciliation drain v2 | asset-scoped 4 (composition v1) |
| 19 | composition drain v2 + receipt conflict | asset-scoped 5 (reconciliation v1) |
| 20 | reconciliation drain v2 + receipt conflict | asset-scoped 6 (ordinary + receipt conflict) |

**Nothing in the version gate tells the two apart.**
- Both repos' Open accepts a store when three things hold:
  - the number is in its own accepted set;
  - `user_version` matches;
  - `metadata.semantics` equals `SemanticVersion`.
- That string is the same in both repos: `"alan/1d/v1"`, at `program.go:16` in each.
- So the version gate does not reject the other repo's store under these four numbers.

**Cross-open witness (2026-11-28).** `docs/foundational/phase2e/witness/xopen/run.sh`, with results in `results-5d7bc6b5-b42bd40.txt`, generates 17–20 stores with each repo. It opens each repo's stores with the other through `Replay`, `Inspect` and `Open`, each on a fresh copy, so nothing is rewritten. The controls pass: each repo accepts its own 24 reads. **All 24 cross reads are rejected and none is decoded.** The rejection sites are at the pinned commits:

| Store | Read by | Result | Where |
|---|---|---|---|
| research 17, 18, 19, 20 | alan `b42bd40` | `ErrVersion` | alan `inspection_execution.go:523–524`. A structural check: the metadata asset-scope column must be present exactly when the number is in alan's scoped band. Research stores have no such column. |
| alan 18, 19 | research `5d7bc6b5` | `ErrVersion` | research `composition_store.go:265–266`. The profile is `alan/composition/v1`, but research's 18 and 19 mean drain v2. |
| alan 17, 20 | research `5d7bc6b5` | SQLite error `no such table: composition_profile` (neither `ErrVersion` nor `ErrCorrupt`) | research `composition_reservation.go:25` (`compositionProtocol`). Research treats 17 and 20 as composition formats and queries a table alan's scoped-ordinary stores lack. |

**Reading the result.**
- **No structural check is needed today.** Nothing was accepted, so the reader-side check the review asked for applies only if a cross-open succeeds.
- **Each rejection rests on an incidental difference.** None checks the number's meaning against the store's lineage:
  - alan's rests on a column it added for its own band;
  - research's rest on profile contents and on a missing table.
- **A future change could make one succeed.** If either repo added that column, or a matching composition profile, to a format it numbers 17–20, a cross-open could be accepted. Re-run the witness whenever either repo changes the formats it numbers 17–20.
- **Phase 2E avoids the problem for new numbers.** Its formats carry an explicit lineage marker ([02-format.md](foundational/phase2e/02-format.md) §3.7).

**Resolution is not decided here.** Renumbering would rewrite retained and frozen stores, which AGENTS.md §5 and the Phase 2E contract C3 forbid. The collisions are recorded so that no new meaning is added to 17–20 and the other half can record the same rows. The options are for review.

## Phase 2E assignment (approved 2026-11-28)

These are explicit constants. None is derived by offset from 3–20, or from each other. Each number also requires the lineage marker shown ([02-format.md](foundational/phase2e/02-format.md) §3.7).

| Number | Line | Lineage marker | Promotes to |
|---|---|---|---|
| 100 | ordinary + admission log (from 3) | `alan-research/ordinary/log-v1` | 105 |
| 101 | composition v1 + admission log (from 4) | `alan-research/composition-v1/log-v1` | 106 |
| 102 | reconciliation v1 + admission log (from 5) | `alan-research/reconciliation-v1/log-v1` | 107 |
| 103 | composition drain v2 + admission log (from 17) | `alan-research/composition-v2/log-v1` | 108 |
| 104 | reconciliation drain v2 + admission log (from 18) | `alan-research/reconciliation-v2/log-v1` | 109 |
| 105–109 | receipt-conflict promotions of 100–104 | marker of the line plus `+receipt-conflict` | — |

**Reserved elsewhere.** 110–119 are to be reserved in alan's half for the runtime's Phase 2E port, with markers of the form `alan/<line>/log-v1`.

Under the rule above, the promotion mapping (100→105, and so on) is a lookup table in code, not `+5`.
