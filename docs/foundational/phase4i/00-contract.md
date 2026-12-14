# Phase 4I: settling a cross-store send

Status: contract, bounded model and process experiment (ALN-82, base `alan-research` at `eaa76b66`). No store format, program semantics or executor change. The code is `research/peerfence` (model) and `research/crosshost` (experiment). Failed designs and the counterexamples that rejected them are part of the result and are kept below.

## Question

[Phase 4H](../phase4h/00-contract.md) showed that two ALAN stores keep a cross-store send safe at every tested crash cut, but that an unknown send can never be settled. Absence at the receiver is not a fact, and the sender has no profile that adopts the receiver's answer. The [multi-host position note](../multi-host-position.md) argues that separate hosts add only latency and partitions, and that a partition looks to the sender like an unknown outcome. So the question that decides whether ALAN agents can talk across hosts is:

> **Can a sender settle an unknown cross-store send honestly, under message loss, delay, duplication, partitions and crashes, and what must each side retain to do it?**

"Honestly" means three safety properties and one liveness property, all over one logical message M sent by A to B, possibly under several keys because A may retry:

| | Property |
|---|---|
| S1 no duplicate | B accepts M at most once, over all keys and all of B's history. |
| S2 no contradicted claim | If A records that a key was not applied, B never admits that key. |
| S3 no invented receipt | If A records that a key was applied, B admitted it. |
| L1 settlement | From every reachable state, once faults stop and B is reachable, A's run reaches a terminal state. |

L1 is liveness under eventual connectivity. Under a permanent partition nothing can settle; that is the coordinated-attack impossibility, and no design here claims otherwise.

## Contract

**P1. Settle only on stable answers.** A may record an outcome for an unknown send only from an answer that no later step of B can falsify. "B admitted k" is stable because B never deletes an admission. "B holds nothing under k" is not: a request still in flight, or held behind a partition, can be admitted later (4H witness W4).

**P2. Fence-if-absent.** B answers a settlement query for key k with one of `admitted`, `refused` or `fenced`, never `absent`. If B holds nothing under k, it writes a fence under k and answers `fenced`. From then on, any arriving send under k is refused. The fence check and write, and the admission check and write, are **one atomic commit on the same key slot**, so that exactly one of "admitted" and "fenced" can ever hold for k.

**P3. Durability of the fence.** A fence and an admission are as durable as B's store. B's store must never roll back to a state without them. This is hypothesis (W) applied to the receiver; a restore from backup violates it.

**P4. Fresh key per attempt.** A retry of M after a key was settled not-applied is a new effect with a new namespace-scoped key. Reusing a fenced key would be refused forever.

**P5. Adoption in A.** A records `admitted` as the result of the original attempt (validated, admitted) and `fenced` as a **known not-applied result** of the original attempt. Both are results bound to B's answer as evidence. Neither is a Phase 4E release, which carries no claim either way.

**P6. Key deduplication at B.** B admits each key at most once (`UNIQUE(domain, transport_id)`, already present). Redelivery of the same bytes returns the original answer.

Nothing in the contract depends on A's owner epoch, on when A's transport ends, or on the reply arriving on the connection that sent the query. See finding 4.

## Evidence 1: bounded model (`research/peerfence`)

The model is independent of the executor. It shares no code with `internal/executor`, `author`, `runtime`, `research/twostore` or `research/crosshost`. A and B exchange `send` and `query` messages over a network that may drop, duplicate, reorder and delay any message without bound. A may crash once, which ends its connections. B's processing of one message is one atomic commit, so a B crash between commit and reply is a dropped reply. A gets up to three attempts of M, each under a fresh key. Bounds: 2 drops, 1 duplicate, 1 A crash, 1 spurious timeout, at most 2 copies of one message in flight. A timeout once nothing is in flight for a connection is not a fault; it is how A notices loss. L1 is checked as a backward fixpoint over fault-free transitions.

| # | Design | Result | Shortest counterexample |
|---|---|---|---|
| F1 | No settlement (the ordinary profile today) | stuck (62 of 82 states) | gate k0, A times out k0 |
| F2 | Release unknown (4E), retry under a fresh key | S1 duplicate | gate k0, transmit k0, A times out, release k0, gate k1, transmit k1, deliver send k0 (B admits), deliver send k1 (B admits) |
| F3 | Read-only lookup; absent means not applied | S2 contradicted | gate k0, transmit k0, A times out, query k0, B answers absent, deliver send k0 (B admits), A records not applied |
| F4 | Fence-if-absent in two commits at B | S2 contradicted | … query k0, B reads absent, deliver send k0 (B admits), B writes fence k0, A records not applied |
| F5 | Fence-if-absent, B without key deduplication | S1 duplicate | transmit k0, duplicate send k0, B admits, B admits |
| F6 | Fence-if-absent, B restored from backup | S1 duplicate | transmit k0, duplicate send k0, B admits, restore, B admits |
| F7 | Fence-if-absent, A cannot adopt `admitted` (what today's executor can do) | stuck (7,065 of 23,404 states) | gate k0, transmit k0, A times out, deliver send k0 (B admits) |
| **F8** | **Selected: atomic fence-if-absent and adoption** | **no violation, no stuck state** in 24,132 states; reaches exactly-once delivery and an honest failure | — |
| F9 | F8 attacked: A queries while its own transport is pending or live, a pending transport survives A's crash and transmits later, and A accepts replies on any connection from any epoch | **no violation, no stuck state** in 571,877 states | — |
| F10 | F8 with B restored from backup, no duplication | S2 contradicted | transmit k0, A times out, query k0, deliver send k0 (B admits), **restore**, deliver query (B fences), A records not applied |
| F11 | Read-only lookup with eager query | S2 contradicted | transmit k0, query k0, B answers absent, deliver send k0 (B admits), A records not applied |

At larger bounds (3 drops, 2 duplicates, 1 crash, 2 spurious timeouts) F8 has 674,933 states, no violation and no stuck state. `TestSelectedReachesTheAttacks` checks that F9 actually reaches each attack (a send refused after its key was fenced, an adoption, a transport outliving its owner, a discarded stale reply), so its result is not vacuous.

These rows are a bounded, model-checked property of the specification, not of any implementation.

## Evidence 2: process experiment (`research/crosshost`)

A and B are two real ALAN stores on the research executor. B runs a TCP server that admits each send with `Store.AdmitInput` under A's external key. A's adapter talks to B through a fault-injecting TCP proxy. Per connection the proxy can pass, drop the request, drop the reply after B processed it, or **hold** the request until A has given up and forward it later (a partition that heals). A's program retries M up to three times under fresh keys; each attempt carries its attempt number, so a retry is not byte-identical to its predecessor. A settlement driver runs between A's runs with A's store closed and applies one policy to each unknown send.

**The fence needs no format change.** A refused input admission is already retained in the same `UNIQUE(domain, transport_id)` slot an accepted one would take. B writes a fence as an input admission under the key whose target is a subject that never exists (`fence.tombstone`), so it is refused with `target_missing` and retained. An arriving send under a fenced key then fails with `ErrConflict` inside the admission transaction, and B answers `fenced`. Check and write are one SQLite transaction, as P2 requires, and `Replay` accepts the store. This is a tested implementation property, and it is a reuse of an existing row shape, not a designed API: a fence is visible in inspection only as an input admission refused with `target_missing`.

**A cannot adopt.** The research executor has no profile that records B's answer as the original attempt's result (4H answer 3). The driver can therefore act only through the Phase 4E release, which binds `valid = false` with disposition `released_unknown`. So the experiment measures F7, not F8.

Witnesses (`crosshost_test.go`, ordinary tests, all pass under `-race`):

| | Schedule | Result |
|---|---|---|
| X1 | no fault | delivered once, A succeeds |
| X2 | send held past A's timeout; fence; release; retry; partition heals | B answers `fenced`; the late original is refused; M accepted **once**; A succeeds; both stores replay |
| X3 | X2's schedule with a read-only lookup | **retained counterexample (F3):** B answers `absent`, the late original is admitted, M accepted **twice**, the not-applied claim is contradicted |
| X4 | X2's schedule with naive release | **retained counterexample (F2):** M accepted twice |
| X5 | B admits, the reply is dropped; fence twice | B answers `admitted` both times; A's run stays open at the await forever (**the adoption gap, F7**); nothing duplicated |
| X6 | fence kept in a sidecar file, written after an absence read; the held send lands between read and write | **retained counterexample (F4):** B answers `fenced` for a key it admitted; M accepted twice |
| X7 | B admits, reply dropped; B restored from a backup; fence | **retained counterexample (F10):** the fence succeeds on the restored store; A retries; B's run receives M twice |
| X8 | X2's schedule, but the retry is byte-identical to the fenced attempt | **retained counterexample (R4 interaction):** the Phase 4E fence refuses the retry as `unresolved_duplicate`, though B proved the fenced attempt never applied; M is never delivered and A fails |
| X9 | B's run has closed, so B refuses the second message; the reply is dropped | the fence query answers `refused`, which is final; the driver settles it as not applied and A fails honestly (finding 7) |

Two mutation checks: a fence that answers `fenced` without writing anything is caught by X2 (the late original was admitted), and a driver that ignores `refused` is caught by X9.

Campaign (`TestCampaign`, 200 seeded schedules per policy, two messages, three attempts each, four faulty rounds of A-run and settlement, then a fault-free tail of three A runs). Per send, the proxy passes 45%, drops the request 15%, drops the reply 15% and holds 25%; per query, passes 70% and drops or holds the rest. Totals are in [`campaign-200.json`](campaign-200.json).

| Policy | Exactly once | Failed honestly | Stuck (all on an admitted send) | Duplicate | Contradicted | Invented |
|---|---|---|---|---|---|---|
| none | 42 | 0 | 158 (117) | 0 | 0 | 0 |
| release | 57 | 6 | 0 | **137** | **142** | 0 |
| lookup | 59 | 1 | 97 (97) | **64** | **65** | 0 |
| **fence** | **104** | 10 | 86 (86) | **0** | **0** | 0 |

"Exactly once" means A's run succeeded and B's run accepted each message once. "Failed honestly" means A's run failed with no message accepted twice. For `none`, 41 stuck trials hold an unknown send that B does not hold (the request was lost or arrived after the key was settled elsewhere); every other stuck trial, under every policy, waits on a send that B admitted. Every store replayed in every trial. Timing is not deterministic: the fault plan is a function of the seed, but A's 300 ms timeout races the proxy. Even so, two full runs (before and after the change in finding 7) produced identical totals and fault counts.

## What the attack found

1. **Stability is the whole game (F3, F11, X3).** The first candidate, a read-only lookup, is what 4H's reconciler already does. Acting on "absent" is wrong as soon as any request can still be in flight, whether A's own transport has ended or not. Over the campaign it duplicated M in 32% of trials. Fence-if-absent replaces the only unstable answer with a stable one, and the model finds no other unstable answer in the protocol.
2. **The fence must share the admission's key slot (F4, X6).** A fence kept anywhere else, read and written in two steps, reproduces F3's race with a narrower window. Using the existing unique slot makes the exclusion a database constraint, not an algorithm.
3. **Naive release is the worst policy (F2, X4).** Releasing every unknown send and retrying delivered more messages than doing nothing (57 versus 42 exactly-once) but duplicated in 69% of trials. Phase 4E is honest because a release claims nothing. The duplicate comes from the program's retry, which is a business decision the runtime cannot see (§6.6).
4. **A peer fence removes the owner-end assumption for cross-store sends (F9).** Phase 4E needed R1's epoch condition and the assumption that an owner epoch ends only after its transports end (M4, M9, FR-20261212-1), because a release acts at the sender, before the point of application. A fence acts at the point of application. F9 lets A query while its own transport is still pending, lets that transport outlive a crash and transmit afterwards, and lets A accept stale replies, and finds no violation: whichever of send and fence reaches B's key slot first decides, and the other one learns the decision. This holds only for receivers that implement P2. For an arbitrary external endpoint, R1 and the owner-end assumption remain necessary.
5. **The gap that remains is in A, not B (F7, X5, campaign).** With a fence, safety held in all 200 trials, but 43% of trials ended stuck, every one of them on a send B had admitted. A knows the send applied and cannot say so. F8 shows that adoption closes the gap: no stuck state.
6. **A release cannot stand in for "not applied" (X8).** After a fence, the honest result is "known not applied", which should allow an identical retry. Routed through a release it becomes "unknown", and R4 correctly refuses the identical retry. P5 therefore asks for a result, not a release.
7. **Every answer path must agree on what is final (review).** Reviewing the driver against the known pattern of predicates that disagree across gates found one asymmetry: B's `refused` (a send B received and refused, for example because its run had closed) is retained under the key and as final as `fenced`, but the first driver draft acted only on `absent` and `fenced` and would have left a refused send unknown. The campaign never produced a refusal, because B's run has more slots than A sends, so no counted result depended on it. The driver now treats `refused` as not applied.
8. **The fence is exactly as durable as B (F6, F10, X7).** Restoring B from a backup resurrects absence. The fence then succeeds, and a message B's run already received is delivered again. This is not a defect of the design; it is hypothesis (W) for the receiver, and P3 states it.

## Answers

- **Can an unknown cross-store send be settled honestly?** Yes, under P1–P6, eventual connectivity and a receiver that never rolls back: bounded model-checked (F8, F9, larger bounds) and, for the receiver half, tested over TCP with partitions (X2, campaign). Not proved.
- **What must B retain?** One row per key in its admission slot: an accepted admission, a refused one, or a fence. Today's store retains all three with no format change.
- **What must A retain?** The key of each attempt (already retained, 4H), and a result for the original attempt that is bound to B's answer. Today's executor cannot record that result; that is the remaining executor work.
- **Does multi-host add anything beyond this?** Not for safety, in this experiment: partitions, holds and lost replies over TCP reduced to the unknown outcomes the model already covers. The experiment runs on one host over loopback TCP, so clock skew, asymmetric routes and real network stacks are not tested.

## Assumptions and limits

- Trusted single writer for each store (W), and B answers truthfully. A lying or rolled-back receiver breaks S1 and S2 (F6, F10, X7).
- One logical message per program position, identified by the program, not by payload. Deduplication of *business* intent across different programs or rephrased payloads is out of scope (§6.6).
- The model has one message, three attempts and small fault bounds. The experiment uses one host, loopback TCP, in-process B, no process kills in the campaign (4H covers kills; the model covers A crashes), and a 300 ms timeout.
- The experiment's adoption is absent, so its fence row measures F7, not F8. F8 is model-checked only.
- The fence row reuses `target_missing`. A real B must reserve the fence target name so that no application subject can take it.

## Remaining obligations

Update 2026-12-14: obligations 1 and 2 are implemented in the research executor (formats 124/125, `Store.AdoptPeerAnswer`, `Store.FenceInput`); see [01-runtime.md](01-runtime.md). Obligation 3 is alan formats 51–54. The text below is kept as written.

1. **Adoption profile in the research executor (P5).** A result kind for an adapter attempt bound to a peer's stable answer: `admitted` as a validated result, `fenced` as a known not-applied result that lifts R4 for that operation. It needs a format number in the registry of both repositories, a Replay check of the evidence binding, and witnesses for F8's schedules. Sprints ALN-83.
2. **A first-class fence at B.** A `Store.FenceInput` (or a lifecycle of the admission slot) with its own inspection shape and a reserved target, instead of a refused admission to a missing subject. Sprints ALN-84; it can share the format with obligation 1.
3. **alan port.** Out of scope tonight by instruction; both obligations are research first.
4. **Manuscript.** Section 6.7's Phase 4H paragraph now has a Phase 4I successor that states the result as a bounded model-checked property and a tested receiver property, not a theorem.

## Reproduce

```sh
go test -count=1 -v ./research/peerfence/                       # F1-F11, attacks, larger bounds (~15 s)
go test -count=1 -race -v ./research/crosshost/                 # X1-X9 and a 4-trial campaign
CROSSHOST_TRIALS=200 CROSSHOST_OUT=campaign-200.json \
  go test -count=1 -timeout 60m -run TestCampaign ./research/crosshost/   # ~6 min
```
