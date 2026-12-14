# Phase 4H: two ALAN stores on one host

Status: experiment with executable witnesses (ALN-68, base `alan-research` at `34eac72e`). No store format, program semantics or executor change. The code is `research/twostore`.

## Question

The [multi-host position note](../multi-host-position.md) conjectures that ALAN's existing effect protocol is already the right semantics for a message from one store to another. In that protocol a send is an intent, gated and attempted, with a recorded result or an unknown outcome, and an unknown outcome is never resent. The note asks four questions:

1. Does B admit each of A's operations at most once across every crash cut of either process?
2. Does A keep the outcome unknown, without resending, when B admitted but A lost the receipt?
3. What must A retain so that a later reconciliation, which reads B's admission, settles the outcome honestly?
4. Is there a cut of the two stores that both replays can agree on?

## Setup

- **A, the sender**, is an ordinary store. Its program sends two texts in order. Each send is `Request` and `Await` on effect `deliver` with capability `peer`, output `{admitted: bool}`. The run fails unless every send returns a validated admission.
- **The peer adapter** (`Peer`) dials B's Unix socket and writes one line, `{op: "send", transport_id, text}`. The transport identity is A's external key `Prepared.Request.Key`, which is namespace-scoped and fixed when the attempt is reserved.
  - A refused dial is `connect_failed`, a known "not sent" (Phase 4D).
  - Every failure after the connection opened is `unknown`, including a timeout while B holds the request and an error reply from B.
  - A reply is `validated` with B's `Accepted` flag.
- **B, the receiver**, is a second process that owns a second store. Its single run receives two messages and succeeds. For each send it:
  1. calls boundary `peer.admit` / `pre-commit`;
  2. calls `Store.AdmitInput` with `TransportID = LogicalID = A's key`;
  3. calls `peer.admit` / `post-commit`;
  4. runs B, then replies.
- **Lookup.** B also answers `{op: "lookup"}` with whether it holds an input admission under a key. It reads B's store through `runtime.Inspect` and changes nothing.
- **Reconcile** is A's side of reconciliation. It lists A's authorized `peer` attempts with no recorded result and asks B about each key. It is read-only on both stores: it writes nothing to A. Why it stops there is part of the answer to question 3.
- **Test instrument.** B appends every received send's key to a log and fsyncs it before admitting, so the tests can count transmissions across kills. The log is outside both stores.

## Checks

Every scenario runs both stores to quiescence after the cut: the killed process is restarted, and A is then run twice more. Then:

| | Check |
|---|---|
| C1 | A transmitted each send at most once over all its runs (B's received log). |
| C2 | B holds at most one admission per key, and every admitted key is one of A's authorized attempts. |
| C3 | A recorded "validated" only where B holds the admission. No receipt is invented. |
| C4 | The reconciler's reading of an unknown send matches B. |
| C5 | `Replay` accepts both stores, and their run statuses follow the first send's state. |

## Results

Process matrix: `TestProcessCrashMatrix` (integration tag). Each cut is a SIGKILL at the first occurrence of the boundary.

| Cut | A's first send after recovery | B admission | Transmissions | Reconciler | A / B status |
|---|---|---|---|---|---|
| no fault | validated | 2 of 2 | 1 each | none | succeeded / succeeded |
| A at `adapter.authorized` (pre-transport) | unknown | none | 0 | absent | open / open |
| A at `adapter.response` (pre-record) | unknown | 1 | 1 | admitted | open / open |
| A at `adapter.result-recorded` | validated | 2 of 2 | 1 each | none | succeeded / succeeded |
| A at `adapter.settled` | validated | 2 of 2 | 1 each | none | succeeded / succeeded |
| B at `peer.admit` pre-commit | unknown | none | 1 | absent | open / open |
| B at `peer.admit` post-commit | unknown | 1 | 1 | admitted | open / open |

C1 to C5 held at all seven cuts, and the matrix passed three times under `-race`.

A mutation check made the adapter report a validated admission on any transport error. C3 caught it at the B pre-commit cut: A recorded "admitted" while B held nothing.

In-process witnesses: `twostore_test.go`, no build tag.

- **W1** `TestBaselineEachSendAdmittedOnce`: each send is transmitted once and admitted once, under A's key.
- **W2** `TestRefusedDialIsKnownNotSent`: with B down, A records `connect_failed`, B holds nothing, and A's run fails on a known result.
- **W3** `TestRedeliveryIsAdmittedOnce`: the same request delivered twice gives one admission and equal replies. A different text under the same key is refused (`ErrConflict`), so B never treats payload equality as identity.
- **W4** `TestAbsenceIsNotSettlement`: B holds A's request past A's 200 ms timeout, so A's send is unknown.
  - The reconciler reads **absent**.
  - B is released and admits the same request.
  - The reconciler now reads **admitted**.
  - A rerun of A neither resends nor settles.

## Answers

1. **Yes, at every tested cut.** Two mechanisms guard it, and the matrix exercises only the first. A never transmits a reserved attempt twice (C1). B's `UNIQUE(domain, transport_id)` admission refuses a second admission under the same key (W3). C1 shows A never gave B's deduplication anything to do; W3 shows it holds when a duplicate does arrive.
2. **Yes.** At the cuts `adapter.response` and B post-commit, B holds the admission while A's send stays unknown. Neither of A's two later runs resends, and A's run stays open at the await. This is window W3 of §6.3 with an ALAN store as the endpoint.
3. **A already retains enough to ask. It cannot yet settle.**
   - A's attempt holds the key that B admitted under, so the question "did B admit k?" is well-posed and B can answer it.
   - **"admitted" is stable**, because B never deletes an admission. A profile that recorded it as A's result would be honest.
   - **"absent" is not a fact.** W4 shows that absence can become admission later. So does the B pre-commit cut, where the request died with B's process, but A cannot tell those two cases apart. Absence settles "not applied" only if B can fence the key: refuse any later arrival of k, durably and atomically with its admission check. ALAN's input admission has no such fence.
   - Even "admitted" cannot be adopted today. The research reconciliation profile (Phase 2C, `adapters/receiptquery`) is bound to the counter-ledger protocol, and its trusted read is not a generic peer lookup.
   - The honest exit available now is the Phase 4E operator release: the await binds `valid = false` with disposition `released_unknown`, and it never claims "not applied".
4. **Yes, the pair of quiescent stores is a consistent cut, and C2 checks it.** A commits its attempt reservation before the adapter transmits, so every admission in B has its sending intent in A. No receive comes without a send. A's unknown sends are the cut's channel state, but A alone cannot determine it. Reading B determines it when B says admitted, not when B says absent.
   - Each replay validates only its own store (Proposition 6.8 is per store). The cross-store edge, from B's admission key to A's attempt, is checked by the external checker C2 and by no replay.
   - This is tested at seven cuts, not proved.

**Verdict on the conjecture.** It is not falsified for safety: B admits at most once, A sends no duplicate, and A invents no receipt, at every cut tried. It is **narrowed** for settlement. The effect protocol leaves an unknown cross-store send unknown forever, unless an operator releases it. Settling it honestly needs two things the code lacks:

- (i) a receipt-query profile that maps a peer's admission to a result in A;
- (ii) a key fence at the peer, so that absence becomes final.

## Assumptions and limits

- One host, one Unix socket, two sends, one kill at a time, first occurrence of each boundary only. There are no simultaneous crashes, network partitions or clock effects. A partition looks the same to A as W4's held request, which is an argument, not a test.
- B is trusted (W) and answers lookups truthfully. Nothing here covers a lying peer.
- The transmission log is a test instrument outside both stores.
- Both stores use the ordinary profile with no reconciliation, release or composition.
- The checks share the executor's code for replay. C1 to C4 are independent of the reducer, but they are not an independent model.

## Follow-up

A contract ticket for a peer receipt query plus a key fence: what B must record so that "absent" becomes final, and which profile in A may adopt the answer. Nothing should be built before that contract exists.

Done in [Phase 4I](../phase4i/00-contract.md) (ALN-82): fence-if-absent in the admission's key slot, plus adoption in A, which remains unimplemented.
