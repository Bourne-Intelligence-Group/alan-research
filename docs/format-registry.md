# Storage-format registry (research half)

**Rule.** Across `Bourne-Intelligence-Group/alan-research` and `Bourne-Intelligence-Group/alan`, each storage-format number has exactly one meaning. The one exception is 17–20, a recorded collision that is kept on purpose (see "Decision"). No other number may join it.
- **Not cross-recognition.** The rule does not mean either repo must open the other's stores. It means a number never denotes two different formats.
- **Who assigns.** New numbers are assigned here (research) or in the runtime's registry (alan) before any code uses them.
- **The other half.** The runtime's half is `docs/releases/format-registry.md` in `Bourne-Intelligence-Group/alan`, and is maintained there.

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
| 31–38 | alan | — | alan's `alan/composition/v2`: 31/32 composition/reconciliation drain, 33/34 their receipt-conflict promotions, 35–38 asset-scoped 31–34 (assigned 2026-12-10, ALN-11) | alan's registry | Not used by research. Same protocol as research 17–20, different numbers, no shared lineage. |
| 39–46 | alan | — | alan's `alan/composition/v2` on the dispatch-admission and continuation tables: 39/40 dispatch admission and its conflict promotion, 41/42 continuation and its promotion, 43–46 asset-scoped 39–42 (assigned 2026-12-11, ALN-52; contract `docs/foundational/phase4c/00-contract.md`) | alan's registry | Not used by research, which has neither protocol. Request authority has no v2 line. |
| 47–50 | alan | — | alan's port of the Phase 4E release (ALN-56) on its ordinary line: 47 release on the tables of 3, 48 its receipt-conflict promotion, 49/50 asset-scoped 47/48 (assigned 2026-12-11) | alan's registry | Not used by research. Same protocol as research 120/121, on a line without the admission log. |
| 51–54 | alan | — | alan's port of the peer settlement line (ALN-83/84, assigned 2026-12-14): 51 release line 47 plus sender adoption (`peer_adoptions`, `peer_adoption_conflicts`, `peer_late_results`), 52 its receipt-conflict promotion, 53/54 asset-scoped 51/52 | alan's registry | Not used by research. Same protocol as research 124/125, on a line without the admission log. |
| 55–56 | alan | — | **Reserved** in alan's registry for further release lines (Phase 4E), reserved 2026-12-11 (ALN-55) | alan's registry | Not used by research. |
| 57–60 | alan | — | alan's port of Phase 4F template admission (ALN-63) on its composition drain line: 57 admission on the tables of 31, 58 its receipt-conflict promotion, 59/60 asset-scoped 57/58 (assigned 2026-12-12) | alan's registry | Not used by research. Same protocol as research 122/123, on a line without the admission log. |
| 100–109 | research | Phase 2E admission log | see "Phase 2E assignment" | `admissionLines` (`internal/executor/admission.go`) | **Live** from Phase 2E Task 3, qualified at Task 5 ([record](foundational/phase2e/03-qualification.md)). `Create` defaults to 100–104. |
| 110–119 | alan | — | alan's port of the Phase 2E admission log (ALN-81, assigned 2026-12-13): 110/111/112 ordinary 3, composition drain v2 31 and reconciliation drain v2 32 with the log; 113/114/115 their receipt-conflict promotions; 116/117 asset-scoped ordinary 17 with the log and its promotion; 118/119 asset-scoped composition drain v2 35 with the log and its promotion. Markers `alan/<line>/log-v1` | alan's registry | Not used by research. Same protocol as research 100–109, on alan's lines, different numbers and markers. Neither repository reads the other's. |
| 120 | research | ordinary + admission log + release | ordinary protocol with the Phase 2E admission log and the Phase 4E release tables (`dispatch_gates`, `unknown_releases`, `late_results`) | `releaseFormat` (`internal/executor/release.go`); line in `admissionLines` | **Live** from ALN-55 (2026-12-11). Created only by `Provision.UnknownRelease`. See "Phase 4E assignment". |
| 121 | research | 120 + receipt conflict | 120 promoted | `releaseConflictFormat`; `admissionLines[120].promoted` | Live from ALN-55. |
| 122 | research | composition v2 + admission log + template admission | composition drain v2 protocol (17) with the Phase 2E admission log and the Phase 4F tables (`template_admissions`, `admitted_templates`) | `templateAdmissionFormat` (`internal/executor/template_admission.go`); line in `admissionLines` | **Live** from ALN-62 (2026-12-12). Created only by `Provision.TemplateAdmission`. See "Phase 4F assignment". |
| 123 | research | 122 + receipt conflict | 122 promoted | `templateAdmissionConflictFormat`; `admissionLines[122].promoted` | Live from ALN-62. |
| 124 | research | 120 + peer settlement | the release line 120 plus the sender adoption tables (`peer_adoptions`, `peer_adoption_conflicts`, `peer_late_results`) | `peerSettlementFormat` (`internal/executor/peer_settlement.go`); line in `admissionLines` | **Live** from ALN-83 (2026-12-14). Created only by `Provision.PeerSettlement`. See "Phase 4I runtime assignment". |
| 125 | research | 124 + receipt conflict | 124 promoted | `peerSettlementConflictFormat`; `admissionLines[124].promoted` | Live from ALN-83. |
| 126–135 | alan | — | alan's list-segment twins of 110–119 (ALN-104, assigned 2026-12-15): the same lines with every list value in history, intents and attempts stored once in append-only, SHA-256-chained segments. 126/127/128 twin 110/111/112, 129/130/131 twin 113/114/115, 132/133 twin 116/117, 134/135 twin 118/119. Markers `alan/<line>/log-v1/segments-v1` | alan's registry | Not used by research. See "List segments (126–135)". |
| 136–145 | alan | — | alan's admission-order twins of 126–135 (ALN-136, assigned 2026-12-22): the same tables and rows, with receives consuming the eligible pending observation admitted first. 136/137/138 twin 126/127/128, 139/140/141 twin 129/130/131, 142/143 twin 132/133, 144/145 twin 134/135. Markers `alan/<line>/log-v1/segments-v1/admission-order-v1` | alan's registry | Not used by research. See "Admission order (136–145)". |
| 146–157 | alan | — | alan's release and peer settlement lines with the admission log, list segments and admission order (ALN-137, assigned 2026-12-22): 146–149 release (bodies 47–50), 150–153 peer settlement without release and 154–157 with it (bodies 51–54 plus `peer_routes`). In each group: unscoped, its receipt-conflict promotion, asset-scoped, its promotion | alan's registry | Not used by research. |
| 158–161 | alan | — | alan's protocol stores for alan-protocol 0.1 (ALN-139, assigned 2026-12-22): 158 ordinary, 159 with release, 160 with peer settlement, 161 with both, on alan's lines with the admission log, list segments and admission order. No conflict promotions and no asset-scoped forms | alan's registry | Not used by research. See "Protocol stores (158–161)". |
| 162–165 | alan | — | alan's timed waits on its ordinary line (ALN-146, assigned 2026-12-22): 162 is 136 plus retained deadlines, timeouts and clock readings, 163 its receipt-conflict promotion, 164/165 asset-scoped 162/163. Markers `alan/<line>/log-v1/segments-v1/admission-order-v1/timers-v1` | alan's registry | Not used by research. See "Timed waits (162–165)". |
| 166–169 | alan | — | alan's agent upgrades on its ordinary line (ALN-151, assigned 2026-12-23): 166 is 136 plus retained upgrade records, 167 its receipt-conflict promotion, 168/169 asset-scoped 166/167. Markers `alan/<line>/log-v1/segments-v1/admission-order-v1/upgrades-v1` | alan's registry | Not used by research. See "Agent upgrades (166–169)". |
| 170–173 | alan | — | alan's release line with timed waits, also on adapter calls (ALN-154, assigned 2026-12-23): 170 is 146 plus everything 162 adds to 136 and the records of deadlines on calls, 171 its receipt-conflict promotion, 172/173 asset-scoped 170/171. Markers are those of 146–149 plus `/call-timers-v1` | alan's registry | Not used by research. See "Deadlines on calls (170–173)". |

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

**Resolution was left open here on 2026-11-28.** The reason given then, that renumbering would rewrite retained and frozen stores, is narrower than it reads: see the store scan below.

### Decision (2026-12-09, ALN-1)

**Neither repository renumbers.** Research 17–20 keep meaning composition drain v2 and its promotions. alan 17–30 keep meaning its asset-scoped band, and alan v0.1.0 ships with them. Both meanings stay recorded here and in alan's half of the registry. Decided by Claude (Opus 5.5) on Jake's delegation, for Jake's acceptance.

**Store scan behind it.** Every SQLite header in files tracked by either repo, including members of `.tar*`, `.zip` and `.gz` archives, was read for `user_version`. At research `9277c9eb` and alan `82bcb65`:
- research holds 9,859 candidate files; the stores found carry 0–5, 9 and 13–16, and none carries 17–30;
- alan holds no store in 17–30 either (its stores carry 0 and 3–16).

So no retained store in either repository would be rewritten by renumbering. The limits of the scan: it reads only what Git tracks, and alan's v0.1.0 qualification wrote scoped fixtures 17–30 that it kept only as hashes (`docs/qualification/v0.1.0-integrated/storage-results.json`).

**Why not renumber anyway.**
- **Renumbering alan's band (17–30) is not cheap.** The band is computed (`assetScopeFormatOffset = 14`), so moving it changes the decoder, every scoped fixture and the qualification campaigns that write 17–30. The documented quickstart on alan `main` binds an asset scope, so it writes a store in the scoped band (alan `store.go:517–518`). Anyone who ran it holds such a store, which a renumbered release would have to keep reading as scoped. The reader would then still give those numbers alan's meaning, and the collision would remain on the reader side.
- **Renumbering research 17–20 is not cheap either.** The manuscript names 17–20 for `alan/composition/v2` (`paper/alan-dissertation.md`, "Versioned descendant draining"), and the Phase 2E line table maps 17 and 18 into 103 and 104 (`internal/executor/admission.go`).
- **What renumbering would buy is small.** Neither implementation is meant to open the other's stores (alan `docs/releases/compatibility.md`), and the 2026-11-28 witness shows all 24 cross reads rejected. New formats in both repositories are explicit numbers with lineage markers (100–109 here, 110–119 for alan's admission-log port), so the collision cannot grow.

**What stays open.** The cross rejections still rest on incidental differences (see "Reading the result"). The obligation to re-run the witness whenever either repository changes the formats it numbers 17–20 stands.

**Composition v2 in alan.** When alan ports `alan/composition/v2`, it takes numbers from the block 31–40 in alan's registry, not 17–20. Each number there is an explicit constant in a lookup table, not an offset from 3–16 or from 17–20, and each carries a lineage marker of the form `alan/<line>` that its reader checks, as Phase 2E does (§3.7). Expected need is eight: composition and reconciliation v2, each with its receipt-conflict promotion, each unscoped and asset-scoped. alan's port and research's 17–20 do **not** share lineage, unlike 3–8, so the same protocol has different numbers in the two repositories. *Update 2026-12-10 (ALN-11):* the port assigned 31–38 as expected. The lineage marker is the composition profile version `alan/composition/v2`, which alan's readers require exactly on 31–38. alan's dispatch-admission, continuation and request-authority lines (9–16) have no v2 format. The runtime's port note is `docs/research-ports/composition-drain-v2.md` in alan.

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

**Reserved elsewhere.** 110–119 are reserved in alan's half (`docs/releases/format-registry.md`) for the runtime's Phase 2E port, with markers of the form `alan/<line>/log-v1`. *Update 2026-12-13 (ALN-81):* the port assigned all ten, for alan's ordinary line (3, 110), composition drain v2 (31, 111), reconciliation drain v2 (32, 112), their promotions (113–115), and the asset-scoped ordinary (17, 116/117) and composition drain v2 (35, 118/119) lines. alan's composition v1, dispatch, continuation, request-authority, release and template-admission lines have no log form. alan's port note is `docs/research-ports/admission-log.md`.

Under the rule above, the promotion mapping (100→105, and so on) is a lookup table in code, not `+5`.

## Phase 4E assignment (2026-12-11, ALN-55)

Assigned by Claude (Opus 5.5) under Jake's delegation, for the research implementation of the [Phase 4E contract](foundational/phase4e/00-contract.md).

| Number | Line | Lineage marker | Promotes to |
|---|---|---|---|
| 120 | ordinary + admission log + release (protocol 3) | `alan-research/ordinary/log-v1/release-v1` | 121 |
| 121 | 120 with conflicting receipt evidence retained | `alan-research/ordinary/log-v1/release-v1+receipt-conflict` | — |

- **Explicit constants.** Both are rows of `admissionLines`, looked up and never computed. No migration maps into them (`legacy` is -1), so no existing store becomes 120.
- **Only the ordinary line.** Composition and reconciliation stores cannot hold a release: `Create` refuses `UnknownRelease` with either, and with `LegacyFormat`. A release on a closed scope (R6) therefore cannot arise in this repository.
- **Structural check.** `releaseGate` (called from `admissionGate`) requires the three release tables in 120 and 121 and refuses them in every other number.
- **alan.** alan reserved 47–56 for its port. The runtime's half records 120 and 121 as research only. The port (ALN-56) assigned 47–50: the release on alan's ordinary line 3, its asset-scoped form, and the receipt-conflict promotion of each. alan has no admission log, so it cannot use 120. 51–56 stay reserved.

## Phase 4F assignment (2026-12-12, ALN-62)

Assigned by Claude (Opus 5.5) under Jake's delegation, for the research implementation of the [Phase 4F contract](foundational/phase4f/00-contract.md).

| Number | Line | Lineage marker | Promotes to |
|---|---|---|---|
| 122 | composition drain v2 + admission log + template admission (protocol 17) | `alan-research/composition-v2/log-v1/template-admission-v1` | 123 |
| 123 | 122 with conflicting receipt evidence retained | `alan-research/composition-v2/log-v1/template-admission-v1+receipt-conflict` | — |

- **Explicit constants.** Both are rows of `admissionLines`, looked up and never computed. No migration maps into them (`legacy` is -1), so no existing store becomes 122.
- **Only composition v2.** `Create` refuses `TemplateAdmission` without composition v2, and with reconciliation, `UnknownRelease` or `LegacyFormat`. A program that admits templates or names a dynamic invocation is refused (`ErrVersion`) in every other number.
- **Structural check.** `templateAdmissionGate` (called from `admissionGate`) requires the two admission tables in 122 and 123 and refuses them in every other number.
- **alan.** 122 and 123 are research only. alan's port (ALN-63) assigned 57–60: template admission on its composition drain line 31, its asset-scoped form 35, and the receipt-conflict promotion of each. alan has no admission log, so it cannot use 122. alan refuses template admission with its dispatch-admission, continuation, request-authority, reconciliation and release lines.
- **Template validator v2 (ALN-92, 2026-12-14), no new number.** New admissions record `alan-research/template-validator/v2`, which refuses a bundle a literal reader could read differently from what it decodes to (Phase 4K finding K1). Replay checks each admission under the validator it recorded, so 122 and 123 stores with v1 admissions keep their meaning. A reader from before ALN-92 refuses a store holding a v2 admission as corrupt (it accepted only v1), not with `ErrVersion`; research stores are not a compatibility surface, so no number was assigned for that.

## Phase 4I runtime assignment (2026-12-14, ALN-83 and ALN-84)

Assigned by Claude (Opus 5.5) after Jake lifted the runtime freeze for ALN-83 and ALN-84 on 2026-12-14, for the [Phase 4I contract](foundational/phase4i/00-contract.md) and the [D1–D3 decisions](foundational/phase4j/01-decisions.md). The implementation record is [phase4i/01-runtime.md](foundational/phase4i/01-runtime.md).

| Number | Line | Lineage marker | Promotes to |
|---|---|---|---|
| 124 | 120 + sender adoption of a peer's answer (protocol 3) | `alan-research/ordinary/log-v1/release-v1/peer-settlement-v1` | 125 |
| 125 | 124 with conflicting receipt evidence retained | `alan-research/ordinary/log-v1/release-v1/peer-settlement-v1+receipt-conflict` | — |

- **Explicit constants.** Both are rows of `admissionLines`, looked up and never computed. No migration maps into them, so no existing store becomes 124.
- **Only the release line.** `Provision.PeerSettlement` implies `UnknownRelease`, so the same exclusions apply: no composition, reconciliation, template admission or `LegacyFormat`.
- **Structural check.** `peerSettlementGate` (called from `admissionGate`) requires the three adoption tables in 124 and 125 and refuses them in every other number.
- **The receiver's fence needs no number.** `Store.FenceInput` writes a refused admission to the reserved subject `alan/input-fence` in the existing admission tables, so every format with an input admission table can hold a fence (ALN-84).
- **alan.** 124 and 125 are research only. alan's port assigned 51–54 from its reserved block: adoption on its release line 47, its asset-scoped form 49, and the receipt-conflict promotion of each. 55–56 stay reserved.

## List segments (126–135), assigned 2026-12-15 (ALN-104)

Assigned by Claude (Opus 5.5) after Jake approved the C2 design for audit finding CX-20261215-1 on 2026-12-15. alan uses these numbers; research assigns none of them and needs no code change.

- **What differs from 110–119.** Only the physical representation of history rows, intent descriptors and attempt descriptors. Each list value is stored once per run and list name (the last non-numeric element of its path, so a transcript and the model request that carries it share a segment) in an append-only segment with a running SHA-256 chain, and a row keeps a skeleton plus references. Every row reconstructs byte for byte to what the twin format stores.
- **Identity.** The admission log's commit record and the composition history-row digest hash the reconstructed row, so record and fact identities equal those of the twin format for the same computation. The log's `store` record names the format number, so it alone differs from the twin's.
- **No migration into them.** Existing stores keep their number. New alan stores opt in; the default stays 110–119.
- **Lines without twins.** alan's release, peer-settlement and template-admission lines (47–60) and the lines without the admission log get no twin here.

## Admission order (136–145), assigned 2026-12-22 (ALN-136)

Assigned by Claude (Opus 5.6) after Jake authorized fixing [alan #112](https://github.com/Bourne-Intelligence-Group/alan/issues/112) on 2026-12-22. alan uses these numbers; research assigns none of them and needs no code change.

- **What differs from 126–135.** One rule. When several pending observations could satisfy a receive, the one admitted first is consumed, where admission order is the position of the observation's record in the admission log. Every earlier format, research's included, consumes the one whose ID sorts first. alan-protocol 0.1.0 requires admission order (OP-RUN-3, REPLAY-10, INV-14).
- **Checked, not only chosen.** alan's `Commit` refuses a selection that passes over an earlier eligible observation, and its `Replay` checks every retained selection.
- **Refusal reason (alan ALN-140).** An input under an obligation the target's program does not declare is refused as `schema_invalid`, where every earlier format says `route_denied` (alan-protocol OP-ADMIT-1).
- **Admissions and attempts (alan ALN-137, before any release made these numbers; approved by Jake on 2026-12-22).** The log also covers every input admission, refusals and fences included, and an admission may carry the sender's attempt epoch. The record tag is `alan/admission-record/v2`. A store that a development build made earlier keeps the tag `alan/admission-record/v1` and its original coverage, and refuses an attempt.
- **Why new numbers.** The rule decides which history a store computes, so stores that may hold selections in ID order keep their numbers and their rule.
- **No migration into them.** `Create` makes them by default from alan v0.5. alan v0.4 and earlier reject them.
- **Research executor.** It still selects in observation-ID order on all of its lines. No manuscript claim depends on which eligible observation is selected first.

## Settlement (146–157), assigned 2026-12-22 (ALN-137)

Assigned by Claude (Opus 5.6) after Jake approved the design for [alan #113](https://github.com/Bourne-Intelligence-Group/alan/issues/113), found by the alan-protocol 0.1.0 conformance harness. alan's registry records the same block.

- **What differs from 47–54.** These stores have an admission log, list segments and admission order, and the log covers dispatch epochs, releases, adoptions, conflicting statements, late results and peer routes.
- **Two independent options.** 146–149 permit a release only, 150–153 an adoption only, 154–157 both. In 47–54, and in research 124/125, adoption implies release.
- **Adoption checks more.** 150–157 adopt a peer's statement only if its key, issuer, subject, obligation, attempt and payload match the call and a route fixed at creation (alan-protocol EFF-25 and EFF-29). Research 124/125 check the key and the payload.
- **One direction.** A store with a route to a peer refuses to fence that peer's calls. Bidirectional settlement needs a protocol extension.
- **No migration.** 47–54 keep their numbers, tables and rules.
- **Research executor.** Unchanged; it keeps 120/121 and 124/125.

## Protocol stores (158–161), assigned 2026-12-22 (ALN-139)

Assigned by Claude (Opus 5.6) after Jake approved the design for [alan #115](https://github.com/Bourne-Intelligence-Group/alan/issues/115) on 2026-12-22. alan's registry records the same block.

- **What they are.** Stores that conform to alan-protocol 0.1. Programs are canonical protocol documents, identities are the protocol's (alan-protocol chapter 7), and its object limits (ENC-22) replace the caller's. `metadata.semantics` is `alan-protocol/0.1`, `metadata.key_version` is 3 and the lineage marker is `alan/<line>/log-v1/segments-v1/admission-order-v1`.
- **What stays.** The tables, admission log, list segments, admission order, release and peer settlement rules are those of alan's 136–157. The table layout is not part of the protocol.
- **No migration.** Every other number keeps its programs, identities and limits.
- **Research executor.** Unchanged. It has no protocol stores, and no manuscript claim depends on them.

## Timed waits (162–165), assigned 2026-12-22 (ALN-146)

Assigned by Claude (Opus 5.6) after Jake approved the [Phase 5B production design](foundational/phase5b/02-production-design.md) on 2026-12-22. alan's registry records the same block.

- **What they add.** The tables `timed_waits` and `observation_readings`, a `wait` record in the admission log, a clock reading in the observation records, and an observation of kind `timer`. The record tag is `alan/admission-record/v3`. Every other rule is that of 136, 139, 142 and 143.
- **Chosen by the program.** `Create` makes 162 or 164 exactly when a provisioned program has the semantics `alan/1m/v1`.
- **No migration** into or out of them. alan v0.4 and earlier reject them.
- **Research executor.** Unchanged. Only the independent model in `research/durabletimers` covers these rules here.

## Agent upgrades (166–169), assigned 2026-12-23 (ALN-151)

Assigned by Claude (Opus 5.6) after Jake approved building the [Phase 5A production design](foundational/phase5a/04-production-design.md) on 2026-12-23. alan's registry records the same block.

- **What they add.** One table, `run_transitions`, and an `upgrade` record in the admission log. The record tag is `alan/admission-record/v4`. An upgrade moves one open run to another version of its program inside the store, under rules D1 to D3 and R1 to R3 of the design. Every other rule is that of 136, 139, 142 and 143.
- **Chosen by the caller.** `Create` makes 166 or 168 exactly when the provision asks for upgrades. Timed programs, protocol stores, composition, reconciliation, release and peer settlement are not combined with them.
- **No migration** into or out of them. alan v0.4 and earlier reject them.
- **Research executor.** Unchanged. Only the independent model in `research/programevolution` covers these rules here.

## Deadlines on calls (170–173), assigned 2026-12-23 (ALN-154)

Assigned by Claude (Opus 5.6) after Jake approved the [Phase 5B design for calls](foundational/phase5b/03-call-deadlines-design.md) on 2026-12-23. alan's registry records the same block.

- **What they add.** Everything 162–165 add, the tables `call_waits`, `gate_readings` and `withdrawn_calls`, and a `withdraw` record in the admission log. The record tag is `alan/admission-record/v5`. A result is retained in one commit with its observation. Every other rule is that of 146–149.
- **What a timeout says.** Whether the call had been sent. A call that had been sent keeps its unknown outcome and is never sent again, and one that had not is withdrawn.
- **Chosen by the program.** `Create` makes 170 or 172 exactly when a provisioned program has the semantics `alan/1n/v1`, or has `alan/1m/v1` in a store that permits a release.
- **No migration** into or out of them. alan v0.4 and earlier reject them.
- **Research executor.** Unchanged. Only the independent model in `research/durabletimers` covers these rules here.

## Program semantics strings

A retained program names its semantics in `Program.Semantics`. These strings are a registry like the format numbers: never reuse one or change what it accepts.

| String | Meaning | Where |
|---|---|---|
| `alan/1d/v1` | Raw instruction calculus | Both repositories |
| `alan/1e/v1` | `author` programs (`alan/author/v1`) | Both repositories |
| `alan/1g/v1` | `author` programs with collections and invocations, forward-only (`alan/author/v2`) | Both repositories |
| `alan/1h/v1` | `alan/1g/v1` plus declared supervision: terminal waits, lifecycle requests and sends to a later generation of a declared worker (`alan/author/v3`) | Assigned 2026-12-10 for alan (ALN-51). Not implemented in this repository. [Contract](foundational/phase4b/00-contract.md) |
| `alan/1i/v1` | `alan/1g/v1` plus generation-following ports: a peer receive admits and matches any generation of its declared peer and can bind it (`@generation`), and a send can name its target generation, so a reply goes to the request's source generation (`alan/author/v4`) | Assigned 2026-12-11 for this repository (ALN-65). It does not include `alan/1h/v1` supervision; alan's port (ALN-66) needs its own string for supervision plus these rules. [Contract](foundational/phase4g/00-contract.md) |
| `alan/1j/v1` | `alan/1h/v1` plus the `alan/1i/v1` generation-following rules; supervision declarations are optional (`alan/author/v5`) | Assigned 2026-12-11 for alan (ALN-66). Not implemented in this repository. [Contract](foundational/phase4g/00-contract.md) |
| `alan/1k/v1` | `alan/1i/v1` plus template admission: an admission request carrying a template bundle, an admission receive, and dynamic invocations whose target is a runtime value naming an admitted template (`alan/author/v6`). Valid only in format 122/123 | Assigned 2026-12-12 for this repository (ALN-62). alan's port (ALN-63) needs its own string if it adds these rules to `alan/1j/v1`. [Contract](foundational/phase4f/00-contract.md) |
| `alan/1l/v1` | `alan/1j/v1` plus the `alan/1k/v1` template-admission rules; supervision declarations are optional (`alan/author/v7`). Valid only in alan's formats 57–60 | Assigned 2026-12-12 for alan (ALN-63). Not implemented in this repository. [Contract](foundational/phase4f/00-contract.md) |
| `alan-protocol/program/0.1` | A program document of alan-protocol 0.1 in canonical `enc-1` bytes. Its meaning is defined by [alan-protocol](https://github.com/Bourne-Intelligence-Group/alan-protocol), not by either executor. Valid only in alan's formats 158–161 | Assigned 2026-12-22 for alan (ALN-139). Not implemented in this repository |
| `alan/1m/v1` | `alan/1j/v1` plus timed waits: a receive with a duration and a timeout branch, a receive that requires payload field values, and an instruction that stores a token naming its step (`alan/author/v8`). Valid only in alan's formats 162–165 and 170–173 | Assigned 2026-12-22 for alan (ALN-146). Not implemented in this repository. [Design](foundational/phase5b/02-production-design.md) |
| `alan/1n/v1` | `alan/1m/v1` plus a duration and a timeout branch on a receive of an adapter result, which can bind whether the call had been sent (`alan/author/v9`). Valid only in alan's formats 170–173 | Assigned 2026-12-23 for alan (ALN-154). Not implemented in this repository. [Design](foundational/phase5b/03-call-deadlines-design.md) |
