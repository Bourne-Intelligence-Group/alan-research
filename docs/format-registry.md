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
| 100–109 | research | Phase 2E admission log | reserved band | none yet | **Reserved.** Exact numbers are assigned below at Task 1 approval. |

## Shared lineage (3–8)

**Common origin.** alan was extracted from research on 2026-11-03 (alan `ed47436`, "Extract the ALAN single-host runtime"). The research state it was extracted from is the split commit `003dc9c4` (2026-11-02, the merge of research #38). That commit already defines 3, 4, 5 and the receipt-conflict promotions 6, 7 and 8 (`receipt_conflict.go` at `003dc9c4`). alan carries the same constants (alan `store.go:74`, `composition_types.go:13`, `reconciliation_profile.go:13`, `receipt_conflict.go:12`).

**Not checked.** I have not compared each repo's semantics under 3–8 since the split. If either repo changed what one of these numbers means after 2026-11-03 without assigning a new number, that would also be a collision. Comparing them is a follow-up.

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

**Nothing at Open tells the two apart.**
- Both repos' Open accepts a store when three things hold:
  - the number is in its own accepted set;
  - `user_version` matches;
  - `metadata.semantics` equals `SemanticVersion`.
- That string is the same in both repos: `"alan/1d/v1"`, at `program.go:16` in each.
- So the version gate does not reject the other repo's store under these four numbers. Whether some later check would reject it, for example the table-presence checks, has not been tested.

**Resolution is not decided here.** Renumbering would rewrite retained and frozen stores, which AGENTS.md §5 and the Phase 2E contract C3 forbid. The collisions are recorded so that no new meaning is added to 17–20 and the other half can record the same rows. The options are for review.

## Phase 2E assignment (proposed, assigned at Task 1 approval)

These are explicit constants. None is derived by offset from 3–20, or from each other.

| Number | Line | Promotes to |
|---|---|---|
| 100 | ordinary + admission log (from 3) | 105 |
| 101 | composition v1 + admission log (from 4) | 106 |
| 102 | reconciliation v1 + admission log (from 5) | 107 |
| 103 | composition drain v2 + admission log (from 17) | 108 |
| 104 | reconciliation drain v2 + admission log (from 18) | 109 |
| 105–109 | receipt-conflict promotions of 100–104 | — |

Under the rule above, the promotion mapping (100→105, and so on) is a lookup table in code, not `+5`.
