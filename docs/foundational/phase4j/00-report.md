# Phase 4J: conditions for durable cross-store settlement, and its retention

Status: research report, bounded models and one store measurement (ALN-85, base `alan-research` at `fc0243d1`; merged as `74718aad`). The review decisions D1–D3 are in the [decision record](01-decisions.md); where they qualify a result below, the result says so. The tagged runtime is frozen for this cycle. Nothing here changes the executor, a store format, a public API or runtime semantics, and nothing here proposes such a change: the brief asks to stop for review first. The code is `research/settlement` (models, replay checker) and `research/crosshost/cost_test.go` (measurement). Failed predictions, model-construction errors and defective variants are part of the result and are kept below.

## Question

[Phase 4I](../phase4i/00-contract.md) selected fence-if-absent in the admission's key slot plus adoption in the sender, model-checked it (F8, F9) and tested its receiver half over TCP. It left two things open: the receiver must keep every fence and admission forever, and a receiver restored from backup breaks the fence (witness X7). The brief for this phase:

> **What are the necessary and sufficient conditions for durable cross-store settlement, and can its retention obligations be bounded without weakening the existing safety guarantees?**

The properties are the Phase 4I ones, over one logical message M that A sends to B, possibly under several keys, plus one new one:

| | Property |
|---|---|
| S1 no duplicate | B accepts M at most once, over all keys and all of B's history. |
| S2 no contradicted claim | If A holds not-applied for a key, B never accepted that key. |
| S3 no invented receipt | If A holds applied for a key, B accepted it. |
| S5 no amplification | A never discards an applied result it holds, and never retries M while holding one. |
| L1 settlement | From every reachable state, a fault-free path reaches a terminal state of A's run. |

L1 is checked as a backward fixpoint (every reachable state can still reach a terminal state over fault-free steps). Under strong fairness of fault-free steps this gives eventual settlement. It is not a proof of termination under arbitrary schedulers. "Settlement radius" below is the largest number of fault-free steps any reachable state needs to reach a terminal state.

## How the evidence is labelled

- **Model**: a bounded exhaustive check by `research/settlement`, a breadth-first explorer written for this phase. It shares no code with `internal/executor`, `runtime`, `research/peerfence` or `research/crosshost`. It is the same author's code as those packages, so it is independent of the executor's code but not an independent review.
- **Argument**: a written argument, labelled as such. None is machine-checked.
- **Measured**: an observation on a real research store, with the machine and Go version stated.
- **Literature**: a mechanism this phase rediscovered. Citations are from memory and were not re-checked against the sources in this task.

Bounds of the protocol model: K = 3 keys (attempts of M), 2 A epochs, at most 2 copies of a message in flight, 2 drops, 1 duplicate, 1 A crash, 1 spurious timeout, plus 1 B crash in the reply-before-commit row and 1 backup and restore in the rollback rows. The reclamation model uses 2 pipelined messages, one key each, with the same fault budget. Time is abstract. A bounded lifetime is the oracle "no copy of the key's send is still in flight".

## Q3: minimal assumptions (the assumption ledger)

Each row drops one assumption of the selected design or adds one fault, and records the expected outcome. All rows are in `TestAssumptionLedger` (`research/settlement/protocol_test.go`), which fails if any outcome changes.

| Row | Change | States | Outcome | Class |
|---|---|---:|---|---|
| P0 | selected design: atomic fence-if-absent, dedup, durable gate, adoption | 25,064 | safe, live, radius 7 | baseline |
| P1 | P0 under F9: eager query, transport outliving its owner, stale replies | 599,256 | safe, live, radius 7 | baseline |
| W1 | fence check and write in two commits | 544 | **S2** | safety-necessary |
| W2 | no key deduplication at B | 74 | **S1** | safety-necessary |
| W3 | read-only lookup instead of fence-if-absent | 271 | **S2** | safety-necessary |
| W4 | B replies before its write is durable | 45 | **S3** | safety-necessary |
| W5 | B may answer untruthfully once | 288 | **S2** | safety-necessary (trust) |
| W6 | B restored from backup, undetected | 747 | **S1** (and S2, see Q2) | safety-necessary |
| W7 | A transmits before its gate is durable; a lost gate's key is not reused | 252 | **S1** | safety-necessary, see W8 |
| W8 | as W7, but the key is re-derived from the program position | 44,919 | safe, live, radius 8 | not needed |
| W9 | A commits adoption and the retry it authorizes after the evidence arrives (volatile window) | 31,229 | safe, live, radius 8 | not needed |
| W10 | a retry reuses the fenced key | 8,165 | safe, live; never delivers on a retry | delivery-only |
| W11 | A cannot adopt applied | 24,321 | safe; stuck in 7,326 states | settlement-only |
| W12 | the network may partition permanently | 50,128 | safe; stuck in 20,863 states | settlement-only (Q5) |
| W13 | B restored; external anchor written before every reply | 411,458 | safe; stuck in 129,200 states | settlement cost of Q2 |
| W14 | B restored; anchor written after the reply | 894 | **S1** | safety-necessary ordering |
| W15 | A restored from backup, same namespace (keys re-derived) | 209,937 | safe, live, radius 10 | not needed |
| W16 | A restored from backup with a fresh namespace | 1,144 | **S1** | safety-necessary |

All 18 rows match their recorded expectations. Counterexamples (shortest, from the test log):

- W1: `gate k0, A transmits k0, A times out k0, A queries k0, deliver query k0 (B reads absent), deliver send k0 (B admits), B writes fence k0, deliver query-fenced k0 (not applied)`.
- W4: `gate k0, A transmits k0, deliver send k0 (B replies before commit), deliver reply-applied k0`, then B's uncommitted write is lost.
- W7: `gate k0, A transmits k0, A crashes, A transmits k1, deliver send k0 (B admits), deliver send k1 (B admits)`.
- W16: `A backed up, gate k0, A transmits k0, deliver send k0 (B admits), A restored from backup (fresh namespace), A transmits k1, deliver send k1 (B admits)`.

**Result (model, within the bounds): the safety-necessary conditions are**

1. *Stable answers.* Every answer A settles on is one B can never contradict. A lookup (W3) or a non-atomic fence (W1) is not enough.
2. *Per-key exclusion at B.* B accepts a key at most once (W2).
3. *Durability before visibility at B.* No reply before its write is durable (W4).
4. *A truthful receiver.* Nothing A does detects a lie (W5, and the replay result in Q4).
5. *No undetected receiver rollback* (W6, W14), or, if B can be restored, an external monotonic anchor written before every reply (W13).
6. *Key identity survives the sender's crash and restore.* Either the gate is durable before the first transmission, or the key is re-derived from durable program position (W7 vs W8, W16 vs W15).

**Settlement-only conditions** (safety holds without them, settlement does not): adoption of applied (W11), eventual communication (W12), and, under rollback, the ability to answer for keys of the erased history (W13).

**Not needed**: F9 (P1, as in Phase 4I), an atomic commit of adoption with its retry (W9, AD4), a durable gate if keys are re-derived (W8), fresh keys for safety (W10; they are needed for delivery).

**Argument (sufficiency, single message).** Assume 1 to 6, adoption of both answers, and eventual communication. S1: every key is accepted at most once (2), every retry is authorized only by a not-applied adoption of every earlier key (Q4), a not-applied adoption is a stable fence or refusal (1, 3, 5), so no earlier key can ever be accepted later, and the key space of M never collides with an earlier attempt (6). S2 and S3: A adopts only what B durably holds (3), B's answer never changes (1, 5) and is true (4). L1: each unsettled key has a durable gate or a re-derivable one, so A can query it; B's answer is always one of admitted, refused or fenced; eventual communication delivers one. The model confirms this argument for K = 3 under the stated bounds. It is not a proof for unbounded K or for several concurrent messages.

## Q2: receiver rollback

`TestRollbackViolationClasses` (`research/settlement/epistemic_test.go`) filters W6 by violation class:

| Class | Reachable after an undetected restore | States |
|---|---|---:|
| S1 duplicate | yes: the restore erases k's admission, a duplicate copy of k is admitted again | 747 |
| S2 contradicted | yes: `B backed up, B admits k0, B restored, B fences k0, A adopts not applied` | 2,467 |
| S3 invented | no | 487,415 |
| S5 amplified | no | 487,415 |
| L1 | intact: the restored receiver answers every key | — |

**Argument (why S3 cannot fail).** A restore only removes acceptances. S3 needs A to hold applied for a key B never accepted, and B's history of acceptances (counted outside its store in the model, as in witness X7) only grows. So a rollback falsifies "not applied" claims and enables re-acceptance; it can never manufacture a receipt.

**Argument (an incarnation number inside B's store detects nothing).** A backup contains the incarnation it was taken at. Restoring it restores that number. To detect a rollback, B needs a value the restore did not roll back. That is the external anchor: a monotonic counter outside B's rollback domain, compared with B's write version on open.

**Model result (the anchor's write order matters).** With the anchor advanced on every durable write before B replies (W13), every restore is detected and B starts a new incarnation. Safety holds. Settlement is lost exactly for keys that A gated against the older incarnation and that B no longer holds (`TestAnchorStuckOnlyOnSuspectKeys`). For those keys B answers "indeterminate", because the erased history may have admitted them, and the honest outcome is to leave them unknown. With the anchor advanced after the reply (W14), S1 returns: the window between reply and anchor write is a window of undetectable rollback.

**Where the trust obligation moves.** It does not disappear. It moves from "B's store never rolls back" to three narrower obligations: the anchor never rolls back; the anchor is bound to this store and not some other copy; B consults the anchor before it answers. Each restore costs settlement of the keys in flight at the restore. This matches the rollback-protection literature for trusted hardware (Memoir; ROTE; TPM monotonic counters), which reaches the same conclusion from the other side: state continuity needs a counter outside the rollback domain, and its write sits on the critical path or is amortized at the price of a window.

**Argument (batched anchors, not modeled).** An anchor written once per batch either holds replies until the batch's anchor write (group commit: safety as W13, latency cost per batch), or lets replies out before it (the W14 window, S1 reachable). A third design writes the anchor ahead of B's version (a reservation). That is safe, and a crash inside the reservation then looks like a rollback, a false positive that costs settlement of that window's keys. Which of these is cheapest is a measurement question that this phase did not answer.

**Sender rollback is asymmetric.** W15 (A restored, same namespace) is safe and live; W16 (fresh namespace) is S1. When A is restored, it re-derives the same keys from its program position, and B's durable record deduplicates them. B's records are the evidence itself, so when B is restored, nothing outside B can rebuild them. Restoring the sender is safe if key derivation is deterministic. Restoring the receiver is not, unless the restore is detected.

## Q4: adoption semantics

Expected outcomes were written into the ledger before the rows were run. Two predictions failed. They are reported below the table.

| Row | Change | States | Outcome |
|---|---|---:|---|
| AD0 | selected + an operator release that does not authorize a retry | 63,412 | safe, live, radius 7 |
| AD1 | first-wins adoption under one lie, stale replies and a release (S5 only) | 266,137 | no amplification |
| AD2 | last-wins adoption under one lie and stale replies (S5 only) | 3,395 | **S5** |
| AD3 | evidence not bound to its key | 1,280 | **S2** |
| AD4 | retry committed before the adoption that authorized it | 234,665 | safe, live, radius 11 |
| AD4m | AD4 with a program that re-decides only on the latest attempt (mutation) | 232,885 | safe; stuck in 38,775 states |
| AD5 | a release authorizes a retry (Phase 4E today) | 443 | **S1** |

Counterexamples:

- AD2: `gate k0, A transmits k0, A queries k0, deliver send k0 (B admits), deliver query k0 (B lies: fenced), duplicate reply-applied k0, deliver reply-applied k0, deliver query-fenced k0 (not applied); gate k1, …`. The later, false evidence overwrote an applied result and authorized a retry.
- AD3: `… deliver query-fenced k0 (not applied); gate k1, A transmits k1, deliver send k1 (B admits), deliver query-fenced k0 (bound to k1 without a key check)`. A duplicate of k0's evidence settled k1.
- AD5: `gate k0, A transmits k0, A times out k0, operator releases k0; gate k1, A transmits k1, deliver send k0 (B admits), deliver send k1 (B admits)`.

**Results.**

1. *Duplicated and stale evidence.* With an honest, durable receiver, duplicated and stale evidence never contradicts an adoption: no reachable state of P1 records a conflict (`TestSelectedIsNotVacuous`). The reason is stability (condition 1), not the adoption rule.
2. *Contradictory evidence.* It arises only from a dishonest or rolled-back receiver. First-wins does not make A correct, because the first answer may be the lie (W5 is still S2). It does keep a false late answer from destroying an applied result and authorizing a retry (AD1 vs AD2). The adoption rule should be first-wins, and a contradiction should be recorded as evidence of a receiver fault, never resolved.
3. *Binding.* Evidence must be bound to the exact key it answers (AD3).
4. *Scope of retry authorization.* A retry of M is authorized exactly when every earlier attempt of M has a durable not-applied adoption (fenced or refused). None of a timeout, a release, an absent lookup, evidence for a different key, or an applied result authorizes it (AD5, AD3, W3, S5). A release of an unknown attempt is safe only if it does not authorize a retry (AD0). Today's Phase 4E release fences only byte-identical repeats (Phase 4I X8). A semantically equal retry under a new key would be AD5.
5. *Crashes during adoption.* The order of committing the adoption and the retry it authorizes does not matter for safety, because the evidence can be fetched again and does not change (W9, AD4). Liveness needs the program to re-decide after every adoption and after recovery, not only when the latest attempt settles (AD4m).
6. *Replay.* `CheckLog` (`research/settlement/replay.go`) replays A's adoption log and rejects all seven tampered logs in `TestReplayCatchesTamper`: a retry before adoption, an adoption without evidence, a flipped adoption, contradictory evidence, a second adoption, a release that authorizes a retry, and evidence for a key never gated. It accepts a log whose evidence record is false (`TestReplayCannotCheckTruth`). Replaying A checks A's decisions against A's records. Whether a record is true is a fact about B's store, and replay of A never reads it.

**Failed predictions.** AD2 was first written without a stale-reply or eager-query path. With no way for a second, different answer to arrive, the row was vacuous: it was predicted S5 and was safe. Adding `Eager` and `Stale` made the S5 reachable. AD4 was predicted safe and live. Under the model's first program rule it was stuck (now kept as AD4m). After that rule was corrected, a second construction error showed up, described below.

**Model-construction corrections** (each changed the model, not the claim under test, and each was found by running a row):

- After a crash, A did not gate again when the latest attempt was settled not applied (found by W8). A program re-execution rule after a crash was added.
- The initial gate step returned early and hid in-flight messages from the successor function.
- The program re-decided only when the latest attempt settled (found by AD4). It now re-decides on every adoption. The old rule is kept as mutation AD4m.
- Committing a result committed only that result's record. A's log is sequential, so it now commits every earlier volatile record. A crash also restored a delivered run to running even when an applied result was durable, which produced a false S5 in AD4. The run state is now derived from durable results.
- The reclamation model replied "refused" to a send below the watermark, which hid the loss of the admitted/fenced distinction on the send path. That reply is now `reply-closed`.

## Q1: retention and reclamation

`TestReclamation` (`research/settlement/reclaim_test.go`). "Rows" are B's per-key records. "At rest" counts the rows in terminal states with an empty network, as a range from the fewest to the most that a run can be left with.

| Policy | States | Rows at peak | Rows at rest | Outcome |
|---|---:|---:|---|---|
| keep every record | 182,968 | 2 | 2..2 | safe, live |
| delete on per-key acknowledgement | 8,228 | 2 | — | **S1**: a late duplicate is admitted after the delete |
| delete at any time | 584 | 2 | — | **S1** |
| delete after the message lifetime | 3,580 | 2 | — | **S2**: A queries after the delete, B fences |
| delete after lifetime and acknowledgement | 732,953 | 2 | 0..2 | safe, live |
| acknowledged watermark (keys below an acknowledged prefix are closed) | 468,174 | 2 | 0..2 | safe, live |
| watermark at highest admitted, closed read as not applied | 12,112 | 2 | — | **S2** |
| watermark at highest admitted, closed read as unknown | 355,847 | 2 | 1..2 | safe; stuck |
| watermark acknowledged before adoption is durable | 1,904,229 | 2 | 0..2 | safe; stuck |
| epoch fence (a new A epoch closes older unheld keys) | 259,430 | 2 | 0..2 | safe, live |
| epoch fence enforced on queries only (mutation) | 1,416 | 2 | — | **S2** |

**Argument (retention lower bound).** Take a key k and a time when (i) a copy of a send under k may still arrive at B, or (ii) A has not durably settled k. If B keeps no state that separates "k was accepted" from "k is excluded", then:

- under (i), the late copy is either accepted (S1 if k was accepted) or refused (S2 if A is told or concludes not-applied for an accepted k);
- under (ii), B's answer to A's query is either a guess (S2 or S3) or "unknown" (L1 fails for k).

So B may forget k only when both (i) and (ii) have ended. The model confirms each half: acknowledgement alone violates (i) (S1), lifetime alone violates (ii) (S2), and an acknowledgement sent before the adoption is durable re-opens (ii) after a crash (stuck). Reclamation therefore turns two things into safety preconditions of the receiver: a bound on message lifetime, or an exclusion that replaces it, and the sender's durable settlement. In the selected design the second was only a liveness property of the sender.

**The bound.** Per-key rows can be bounded by the number of keys that are unacknowledged or whose sends are still possibly in flight. The rows for closed keys can be replaced by one compact exclusion: an acknowledged watermark per sender namespace, or a sender epoch registered at B. Retention becomes O(window) rows plus O(1) per namespace or epoch, and the compact exclusion must itself never be forgotten. **Qualification (D3):** this bound holds only when the window of outstanding obligations is itself bounded, including under communication failure. Keys that may have reached the receiver cannot be settled during a permanent partition (Q5), so their records cannot be reclaimed, and a sender that keeps opening obligations during a partition grows the window without bound. Unrestricted admission during a permanent partition is therefore not compatible with both bounded retention and eventual settlement. The models had at most three keys and did not exercise this; it is an argument. Fence reclamation is also independent of history compaction: compaction neither suffices for nor authorizes it (D3). Retiring a namespace leaves one row, "every key under this namespace is closed", and needs the sender's acknowledgement that it has settled every key in the namespace. That acknowledgement is reachable only under eventual communication (Q5).

**The compact exclusion inherits Q2.** A watermark or epoch at B is B's state. A restore that rolls it back re-opens every key above the restored value. Bounded retention does not remove the anchor obligation. It concentrates it onto fewer values.

**Measured cost** (`TestRetentionCost`, `research/crosshost/cost_test.go`; Linux x86_64, Go 1.27.3, 200 keys of 36 bytes, file plus WAL size after close; data in [`retention-cost.json`](retention-cost.json)):

| Record | Bytes per key |
|---|---:|
| fence (a refused admission to `fence.tombstone`) | 737 |
| admitted send, including the receiving run's history | 17,203 |
| fencing again a key that already holds a row | 0 |

The fence costs about 4% of the store growth of one delivered message. Reclaiming fences while admitted messages keep their run history saves little. The real retention cost is history, and history compaction is a separate question (already listed as unsupported in the README).

**Coordination cost** (argument, from the models): fence-if-absent costs one query round trip per unknown key and nothing per key that settles normally. The acknowledged watermark adds one acknowledgement per window. The epoch fence adds one durable write at B per sender epoch. The synchronous anchor adds one external monotonic write per durable write of B.

## Q5: liveness boundaries

**Under eventual communication.** In every safe-and-live row, every reachable state can reach a terminal state over fault-free steps. The radius is 7 for P0 and P1, 8 for W8 and W9, 10 for W10 and W15, and 11 for AD4. These are model steps: sends, deliveries, queries and commits. They are not time. Settlement after recovery is therefore bounded in the number of protocol steps once the network delivers, and the bound does not depend on how long the outage lasted.

**Under a permanent partition.** `TestPartitionIndistinguishable` finds 18 sender views, each reached both by a history where B accepted a gated key and by one where it did not. The shortest pair:

- accepted: `gate k0, A transmits k0, deliver send k0 (B admits), permanent partition`
- absent: `gate k0, A transmits k0, permanent partition`

**Argument.** A's local state is identical in the two histories, and no message crosses the partition. Any rule by which A settles k0 from its local state gives the same answer in both. "Applied" is S3 in the second history; "not applied" is S2 in the first. So no protocol can settle a key that may have reached B, once communication with B ends for good. This is the knowledge form of the coordinated-attack argument (Akkoyunlu, Ekanadham and Huber; Gray; Halpern and Moses), applied to one fact rather than to common knowledge. It needs no fairness or timing assumption. A key that A durably knows it never transmitted could be settled locally. In the model, though, a transport that outlives its owner (F9) can transmit after A's crash, so "never transmitted" is itself unknowable unless A fences its own transport, which is the Phase 4E R1 assumption. Every stuck state of W12 is a partitioned state (checked in the same test).

**What is unknowable, exactly** (argument): the set of keys that may have reached B and have no answer. Under rollback with an anchor, this set also includes the keys of the erased history (W13). No timeout, operator release, lookup or local rule shrinks the set. A release can only declare that the run proceeds without the knowledge (AD0), never that the key was not applied.

## Literature: what was rediscovered and what is particular to ALAN

Rediscovered mechanisms (the outcomes match known results; the citations are from memory and unchecked here):

- Stable answers and per-key exclusion are the idempotence and "remembered message" discipline of Helland (Life beyond Distributed Transactions, 2007; Idempotence Is Not a Medical Condition, 2012).
- Lifetime-plus-acknowledgement reclamation is Watson's delta-t (1981) and TCP's TIME-WAIT (RFC 793, RFC 9293). Liskov, Shrira and Wroclawski (SOSP 1991) bound at-most-once state with synchronized clocks.
- The acknowledged watermark and the epoch fence correspond to sequence-number windows and to the producer epoch of Kafka's idempotent producer (KIP-98).
- The anchor is the state-continuity problem of Memoir (Parno et al., 2011), ROTE (Matetic et al., 2017) and TPM monotonic counters (Sarmenta et al., 2006).
- The partition result is the coordinated-attack impossibility (Akkoyunlu et al., 1975; Gray, 1978; Halpern and Moses, 1990). It is related to, but not, FLP (Fischer, Lynch and Paterson, 1985).

What this phase adds, as bounded model results rather than theorems:

- A single ledger that separates the safety-necessary assumptions from the settlement-only ones for ALAN's evidence contract (S1–S3, S5), with a defective variant behind each one.
- The observation that reclamation turns the sender's settlement, a liveness property in the selected design, into a safety precondition of the receiver ("delete after lifetime" is S2, not merely stuck).
- The asymmetry between sender and receiver rollback when keys are derived deterministically.
- A replay checker that rejects every tampered adoption log it was given, together with an explicit witness that replay cannot establish the truth of evidence.
- The measurement that a fence costs about 4% of a delivered message's growth in the research store.

## Assumptions and limits

- Everything above is for one logical message per run and at most three attempts. Several concurrent messages per namespace are modeled only by the two pipelined keys of the reclamation model.
- Faults are bounded (counts above). A result "safe" means no violation within those bounds, not for all fault counts.
- The receiver is honest except in W5, AD1 and AD2, where it lies once. Byzantine receivers are out of scope.
- Time and message lifetime are an oracle, not clocks. Clock skew is not modeled.
- The anchor is assumed monotonic and bound to the store. Its own failure modes are not modeled.
- The sufficiency argument in Q3 and every argument labelled as such are prose. None is machine-checked.
- The storage measurement is one machine, one key size and one store layout. It is file growth after close, so it includes SQLite page granularity.

## Remaining obligations

- The manuscript paragraph (Section 6.7, "Conditions and retention for cross-store settlement") was added after review under ALN-86 and carries D1–D3. It awaits review.
- The sufficiency argument is for K = 3 in the model and prose in general. An unbounded proof, or a cross-check in an independent tool (for example TLA+ with TLC or Apalache), is open.
- Nothing here is implemented in the runtime, by design. In particular, ALN-83 (adoption) and ALN-84 (first-class fence) remain unauthorized. The findings that bear on them are listed under "Questions for review" below, not proposed as changes.

## Questions for review

Answered on 2026-12-14 as D1–D3 in the [decision record](01-decisions.md). The questions as asked:

1. Should the adoption contract be first-wins with recorded conflicts (Q4.2), and should a Phase 4E release of a cross-store send be barred from authorizing a semantically equal retry (AD5)?
2. Is an external anchor in scope for ALAN at all, or should "no receiver rollback" stay a stated hypothesis, as P3 of Phase 4I does?
3. Is bounded fence retention worth pursuing, given that fences are about 4% of per-message growth, or should retention research move to history compaction?

## Recommended next research questions

1. **Several senders and namespaces.** Does an acknowledged watermark per namespace stay safe when namespaces interleave at one receiver? Is namespace retirement live when a sender never returns?
2. **Anchor designs.** Model group-commit and reservation anchors, measure their false-positive rate and latency, and model what happens when the anchor itself fails.
3. **Independent cross-check.** Re-express P0, W1, W3 and the reclamation rows in an independent model checker, so the explorer is not the only oracle.
4. **History compaction.** The dominant retention is the receiving run's history (about 17 KB per message here). What can be compacted without breaking replay's internal-consistency checks?
5. **Transport fencing under partition.** Can a transport epoch registered at B shrink the unknowable set to the keys actually transmitted before the partition?

## Reproduce

```sh
go test -count=1 -v ./research/settlement/                      # ledger, rollback, partition, replay, reclamation (~35 s)
go test -count=1 -v -run TestRetentionCost ./research/crosshost/ # storage cost (~20 s)
CROSSHOST_COST_OUT=$PWD/docs/foundational/phase4j/retention-cost.json \
  go test -count=1 -run TestRetentionCost ./research/crosshost/  # rewrite the cost record
```
