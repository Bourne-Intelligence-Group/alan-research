# Phase 5A synthesis

Question: under what conditions can a running agent move between retained program versions while preserving the complete meaning and verifiability of its execution history? Result category: **bounded and conditional**. The mandate's hypothesis is **falsified**, and a replacement is established under stated conditions. Disposition: see the end.

## 1. Mathematically proved

These are proved by argument in the [paper](00-paper.md) §7.3. The proofs do not rely on the model.

- **Theorem 5A.1 (1)–(3).** Under (At), (Δ) and (V): no retained record is changed by a transition; each step and admission is attributed to one version; Replay reconstructs every row including transitions, which is Theorem 6.6 Part I extended by one case; a transition dispatches nothing, records no result and leaves every unknown outcome unknown.
- **Theorem 5A.1 (4)–(5).** Adding (A), (R) and (C): the run's trace is a trace of the latest version, up to reordering of the prefix that was complete at each transition; open intents are received under their original declarations; obligations are carried; and each peer's protocol projection is unchanged.

The proofs are at the level of the paper's model of the store: append-only tables, a single writer, and δ deterministic per version. They are proof arguments, not machine-checked proofs, and they have not been independently reviewed.

## 2. Verified by bounded exploration

From [`family-5.json`](family-5.json): 754,912 scenarios, 51,925,500 visited states, no truncation. Programs have up to 5 instructions, 2 effects, 2 ports and one peer, with one crash and single-point migrations.

- The hypothesis H0 admitted 333,998 upgrades, and 291,034 of them violated an invariant.
- The minimal guard (A, R, C, interface, determinism) admitted 24,168 upgrades, and none violated an invariant. The sufficient guard admitted 15,384, also with none.
- Removing alignment, the residual protocol or carriage from either guard gives violations. Removing the `Receive` condition, the no-open-effect condition, the no-unconsumed-result condition, inbox compatibility or interface compatibility gave none within these bounds.
- 23 catalogue witnesses, one or more per mandatory case, each with its expected violations per guard ([`catalogue_test.go`](../../../research/programevolution/catalogue_test.go)).

## 3. Established by implementation-independent reasoning

- Which parts of a run's state are version-dependent: the PC, receive schemas keyed by PC, cursors keyed by instruction index, effect-result declarations, and reply addressing held in data. Read from the executor, and listed in the [inventory](01-invariants.md).
- That the commit order of a single-writer store linearizes admission, upgrade, resumption and migration, provided the transition is one commit and the record says where it is (paper §6).
- That replay must both re-execute the migration and compare its output, and that source and destination hashes alone are not enough evidence (paper §8.4).
- That a cross-store protocol change cannot be atomic (Phase 4H), and that a cross-store message admitted before an upgrade stays admitted (Phase 4I's settlement rule is unaffected).

## 4. Conjectural

- **C1.** The residual-protocol condition can be weakened from equality to refinement. That would make expand-and-contract protocol changes across stores sound.
- **C2.** Alignment and the residual protocol are decidable for programs without data-dependent loops, and have a sound, incomplete check in general.
- **Not shown either way:** whether the `Receive` and no-open-effect conditions are unnecessary beyond the bounds. The bounded evidence says they are not needed for these program shapes, and the theorem does not use them.

## 5. Counterexamples discovered

Each is retained as an executable test.

1. A request admitted under v1 is consumed under v2's changed schema, or refused, and the peer waits forever (5.1, 5.2).
2. v2 waits at a new `Receive` that no peer will feed, stranding an already admitted request (family, shortest case: v1 `[recv reply]`, v2 `[recv(note) recv reply]`).
3. A migration to a position before an effect site already passed commits a second logical effect, through an honest new intent that no effect rule refuses (7.4; family `duplicate_logical_effect`).
4. A known, unconsumed result is received under the destination's changed output schema (7.2).
5. A migration that rebuilds state from declared variables drops an owed reply (6.3).
6. Two-phase recording applies a migration validated against an earlier state, which leads to a duplicate effect (5.4).
7. Non-atomic recording lets the run step on the new program with the old state (5.5).
8. With today's record (one program per run), Replay either misattributes steps or rejects a valid admission (5.7, 5.7b).
9. A migration that reads an unretained host value cannot be replayed (6.1).
10. A retry from the root program silently reverts an upgrade (8.6).
11. A protocol change applied to two runs separately is reachable in every mixed state, and in them the runs refuse each other's messages (8.3).
12. A cross-store message admitted under v1 is stranded by an upgrade that never reads it, while the sender's settlement stays "admitted" (8.5).

## 6. Necessary assumptions

- A single trusted writer per store, a fixed semantics binding that supports both versions, and hypothesis (W). These are inherited from Theorem 6.6.
- (A) alignment, (R) residual protocol, (C) carriage, (Δ) deterministic retained migration, (At) atomic transition, and (V) version-indexed record with retry on the current version.
- The guard must refuse when it cannot decide (A) or (R).

## 7. Architectural implications

- The run record has to become version-indexed, and a transition record has to be added. Both are format changes, and they need registry numbers in both repositories when production work starts. None is assigned here.
- Retry semantics for an upgraded subject must change, from the root program to the current version.
- Migrations become retained, content-addressed artifacts, best written in ALAN's own reducer language.
- Destination versions can be admitted with Phase 4F's existing program admission.
- Cross-store protocol changes need a compatible intermediate version. The runtime cannot make them atomic.

## 8. Should Phase 5A advance to production design?

**Yes, with a narrowed scope:** protocol-preserving upgrades within one store, plus atomic group upgrades inside one store. The [decision record](02-decision.md) gives the scope and two research items it recommends first (C2, and cursor and composition remapping). Advancing needs the maintainer's authorization. This synthesis does not authorize it.

## Disposition

**COMPLETE** for the mandate's deliverables A–E:

- A: the paper;
- B: the model, with reproducible exploration and retained counterexamples;
- C: the invariant inventory;
- D: the decision record;
- E: this synthesis.

Not done, and stated as remaining work: a manuscript paragraph and claim-ledger row. They are held for the maintainer's review, following the Phase 4J precedent. Theorem 5A.1 should enter the paper only after that review. The open items in paper §9 are recorded as conjectures and open questions, not pursued.

**Follow-up (I122, 2026-12-21).** The maintainer approved Theorem 5A.1 for the manuscript in principle, with the final text subject to proof and editorial review, and approved a production design for single-store, protocol-preserving upgrades, design only. The manuscript now carries it as Definition 6.9 and Theorem 6.10 (§6.21) and Counterexample 6 (§7.6), with claim-ledger rows, for that review. The design is [04-production-design.md](04-production-design.md). Both are submitted for review. Nothing further proceeds until then.

**Proof checks (I130, 2026-12-21).** After the maintainer's decisions of 13:16 UTC, both bounded checks were run. The results are in [05-proof-checks.md](05-proof-checks.md):

- Neither proof sketch was falsified within its bounds.
- Derivation does not establish (R).
- Phase 5A's straight-line (R) comparison is unsound once programs branch.
- Three gaps in what a derivation checks were found and closed: the recorded start, past refusals and effect inputs.

The design was revised accordingly ([04-production-design.md](04-production-design.md)). The manuscript adds the distinction between the theorem and the stricter production policy. It does not change the theorem.
