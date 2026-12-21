# Phase 5A decision record: program evolution

Date: 2026-12-21. Basis: the [paper](00-paper.md), the [invariant inventory](01-invariants.md) and the model in [`research/programevolution`](../../../research/programevolution). Status: **proposed**, for the maintainer's review. Nothing is authorized by this record.

## Question

Is moving an open run from one retained program version to another:

1. feasible under the existing architecture;
2. feasible with additional constraints;
3. feasible only with architectural changes; or
4. fundamentally incompatible with some existing guarantees?

## Decision

**3, feasible only with architectural changes, and only under additional constraints.** Neither the existing records nor the hypothesis's constraints are enough. No existing guarantee has to be given up.

## Reasons

- **Not 1.** The store records one program per run, and Replay rechecks every step and every admission against it. Any transition is then either rejected by Replay, or accepted with its steps attributed to a program that did not run them (witnesses 5.7 and 5.7b). A retry starts from the root program and would silently undo an upgrade (8.6). The admission-log chain has no record kind for a transition.
- **Not 2 alone.** No program-level constraint fixes the record. The constraints are needed (H0's counterexamples show which), and they are not sufficient without (V), (Δ) and (At), which are about what the store writes.
- **Not 4.** Theorem 5A.1 keeps every existing guarantee under (A), (R), (C), (Δ), (At) and (V): append-only history, Replay determinism (Theorem 6.6 Part I, extended), no dispatch or invented result or changed unknown (Theorem 6.6 Part III's safety), single-writer fencing, and Phase 4I's settlement rule. The bounded model found no violation under these conditions in 24,168 admitted upgrades. Two things cannot be kept, and neither is a current guarantee. One is behavioral equivalence between the old and new continuations, which an upgrade gives up on purpose. The other is atomic protocol changes across stores, which ALAN never offered.

## What the change would consist of

This is direction only, for a later production design. No format number, API or command is proposed here.

1. **A version-indexed run record.** Each run keeps its version sequence. Each history row and each admission is attributable to the version in force at its position (INV-V1, INV-R1, INV-R3).
2. **A transition record.** It holds the run and position, the source and destination program identities, the migration's identity, the host input, and the resulting state. It is written in one commit with the guard's evaluation, and covered by the admission-log chain. Replay re-executes the migration and compares the result with the record (INV-R2).
3. **Retained migrations.** They are content-addressed like programs. A migration written in ALAN's reducer language is covered by the existing determinism argument. A host-language migration must have its inputs retained.
4. **A guard evaluated at commit.** It checks alignment (A), the residual protocol with each peer (R) and carriage (C). For straight-line programs these are a prefix and a suffix comparison. For general programs a sound, incomplete check is needed (Conjecture C2). A guard that cannot decide must refuse.
5. **Retry on the current version** (INV-V2), or on a version the retry decision records.
6. **Destination admission** reuses Phase 4F's content-addressed program admission.

## Constraints on the first production scope

If the maintainer advances this, the defensible first scope is:

- **protocol-preserving upgrades** (R as equality) of runs **within one store**;
- **atomic group upgrades** of several runs of one store, if a protocol changes between them, with (R) checked on the group's composed protocol;
- **no cross-store protocol change.** That waits for Conjecture C1 (refinement) and the expand-and-contract sequence;
- **no guarantee about world-visible behavior** beyond Theorem 5A.1: the run behaves as the new version would, given the same past.

The developer-facing promise this supports is: *"Upgrade a running agent without losing its history or repeating its effects, when the new version is consistent with what the agent has already done and keeps its conversations with other agents."* The stronger promise "upgrade any running agent" is false (paper §5, §6).

## Recommendation

Phase 5A should **advance to production design**, scoped as above. Before that, two bounded research items would reduce risk, and both need the maintainer's authorization:

1. Conjecture C2: a sound alignment and residual check for ALAN programs with branches and loops. Without it, the guard can only accept straight-line regions.
2. Remapping `ForEach` cursors and composition binding across a transition.
