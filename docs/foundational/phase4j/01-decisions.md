# Phase 4J: review decisions D1–D3

Status: decision record. Jake Bourne decided these on 2026-12-14 at 10:59 UTC, after reviewing the [Phase 4J report](00-report.md) (ALN-85, merged as `74718aad`). They are semantic commitments for the manuscript. They do not authorize runtime changes, implementation tickets, store-format changes or production proposals. ALN-83 and ALN-84 remain untouched. The manuscript amendment that carries them is ALN-86.

Each decision below gives the commitment and then how it relates to the Phase 4J evidence. Where the decision is stricter than what the bounded models require, this record says so.

## D1. Adoption semantics: accepted

**Commitment.**

- Adoption is first-answer-wins. The winning answer is the first admissible, key-bound answer that is *durably adopted*, not necessarily the first answer received.
- Once an outcome is adopted, subsequent evidence cannot silently replace it. Contradictory evidence is surfaced as a conflict, and the original adoption is not rewritten.
- An operator release is an explicit administrative disposition of an unresolved obligation. A release:
  - does not establish that an attempt was applied or not applied;
  - is not a successful settlement;
  - does not authorize a retry;
  - does not extinguish the underlying uncertainty.
- A retry is authorized only by a durable not-applied adoption of every relevant preceding attempt. Recording a retry intent is distinct from being authorized to execute it.

**Relation to the evidence.**

- Overwriting an adopted applied result reaches amplification (AD2).
- Evidence not bound to its key reaches a contradicted claim (AD3).
- A release that authorizes a retry reaches a duplicate (AD5).
- A release that authorizes no retry stays safe and live (AD0).
- "Durably adopted" matters because an adoption still in volatile state can be lost in a crash, and a later answer is then the first one durably adopted (W9 and AD4 explore that window).
- The retry rule is stricter than the model requires. With stable evidence, a retry committed before its adoption was safe (AD4). The stricter rule is chosen because stability itself fails under receiver rollback (W6), and because retry intent and retry authorization should not be confused.
- First-wins does not protect against a receiver that lies in its first answer (W5 still reaches S2). A truthful receiver stays an assumption.

## D2. External rollback anchor: theoretical scope only

**Commitment.**

- The external anchor belongs in the foundational analysis as a *conditional* mechanism for preserving safety under receiver rollback.
- It is not introduced into ALAN's runtime, public API, store format or deployment requirements. Implementing an anchor is a separate future research or engineering decision, and it needs a demonstrated operational need.
- The paper distinguishes three positions:
  1. assuming no undetected receiver rollback (hypothesis (W) at the receiver, as Phase 4I does);
  2. detecting rollback through an independently durable anchor;
  3. preserving safety by refusing settlement where a rollback makes historical outcomes uncertain.
- The anchor relocates the durability and trust assumptions; it does not eliminate them. Its failure model, its ordering requirements and its consequences for settlement stay explicit.
- Detecting the loss of outcomes does not restore knowledge of them.

**Relation to the evidence.**

- An anchor advanced before every reply preserves safety (W13).
- An anchor advanced after the reply does not (W14, duplicate).
- Under W13, settlement is lost exactly for the keys whose history the restore may have erased (`TestAnchorStuckOnlyOnSuspectKeys`). That is position 3 applied to the keys position 2 detects.
- The anchor's own failure model is not analysed. That gap stays open.

## D3. Fence retention: independent of history compaction

**Commitment.**

- Fence reclamation is not semantically coupled to history compaction. History preserves evidence of execution. Fences preserve restrictions on future admissible execution. History compaction is neither sufficient nor inherently necessary for fence reclamation.
- Fence reclamation requires both:
  1. durable sender settlement;
  2. durable exclusion of future delivery or execution under the reclaimed key.
- A watermark, an epoch or an equivalent compact representation may replace individual exclusion records only when it preserves the required exclusion semantics and inherits the necessary rollback protections.
- History compaction may become a convenient moment to evaluate whether fences are eligible for reclamation. It never authorizes reclamation by itself.
- The bounded-retention result is qualified. O(window) retention requires a bounded window of outstanding obligations, including under communication failure. Continuing unrestricted admission during a permanent partition is not assumed compatible with bounded retention and eventual settlement.

**Relation to the evidence.**

- Deleting on the sender's acknowledgement alone breaks condition 2 and reaches a duplicate.
- Deleting after the message lifetime alone breaks condition 1 and reaches a contradicted claim.
- An acknowledgement sent before the adoption is durable breaks condition 1 after a crash, and settlement is lost.
- The epoch fence enforced only on queries breaks condition 2 and reaches a contradicted claim.
- The qualification of the O(window) bound follows from the partition result. Keys that may have reached the receiver cannot be settled while the partition lasts, so their records cannot be reclaimed. A sender that keeps opening new obligations during a partition grows the window without bound. The bounded models had at most two or three keys, so they did not exercise this; it is an argument, not a model result.
