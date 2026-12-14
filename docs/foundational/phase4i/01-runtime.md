# Phase 4I in the executor: sender adoption and a first-class fence (ALN-83, ALN-84)

Status: implemented and tested in the research executor on 2026-12-14. Jake lifted the runtime freeze for these two tickets that day. The design follows the [Phase 4I contract](00-contract.md) (P1–P6, the selected design: fence-if-absent in the admission's unique slot plus adoption in A) and Jake's [D1–D3 decisions](../phase4j/01-decisions.md). The alan port is a separate change (alan formats 51–54).

## Question

Can the executor record, for one unknown adapter call, the stable answer of the peer that holds the call's key, so that A settles the call without inventing a receipt and without a release, and can B give that answer through an API instead of a refused admission to a made-up subject?

## What was built

**Receiver (ALN-84, obligation 2).** `Store.FenceInput(ctx, key)` reads B's input admission slot for `key` and, if it is empty, writes a fence into it in the same transaction (P2). It returns an `InputFence` whose `State` is `admitted`, `refused` or `fenced`; never `absent`.

- A fence is a refused input admission with reason `target_missing`, obligation `fence`, an empty payload and `LogicalID = key`, addressed to the reserved subject `alan/input-fence` (`InputFenceTarget`). `Create` refuses a subject with that ID. No format change: every store with input admissions can hold fences.
- `AdmitInput` under a fenced key fails with `ErrInputFenced`, which wraps `ErrConflict`. Without the fence the second write would be the existing duplicate-key conflict; the new error only names it.
- `Inspection.InputFences` lists fences. `Replay` checks every fence's shape and refuses a row that names the reserved subject but is not a fence.

**Sender (ALN-83, obligation 1).** New formats 124 and 125 (registry: "Phase 4I runtime assignment"), created by `Provision.PeerSettlement`, which implies `UnknownRelease`. Three tables: `peer_adoptions`, `peer_adoption_conflicts`, `peer_late_results`.

`Store.AdoptPeerAnswer(ctx, basis, PeerEvidence{Key, Answer, Payload, Receipt})` binds the awaited call's result to the peer's answer:

| Answer | Bound result | Effect on the program |
|---|---|---|
| `admitted` | a validated adapter observation carrying the peer's payload (checked against the effect's output schema; `payload_invalid` otherwise) | continues as if the reply had arrived |
| `refused`, `fenced` | `valid = false`, disposition `peer_not_applied`: a known not-applied result | the program's own retry, even a byte-identical one, is a new send |

Rules, each with a test:

- **Same gate as a release.** The call must be awaited with no result, and the adopting owner's epoch must exceed the epoch retained in `dispatch_gates` (R1). The check is shared with `ReleaseUnknown` (`checkUnknownAwait`).
- **Key-bound.** `Key` must equal the call's external key. Evidence for another key is refused (`ErrAdoptionRefused`).
- **First durably adopted answer wins (D1).** A second, different answer for the same call is retained in `peer_adoption_conflicts` (at most 16 distinct per call) and returns `ErrAdoptionConflict` (wraps `ErrConflict`). The adoption is not rewritten. Repeating the same answer is idempotent.
- **Release is not settlement (D1).** Release and adoption are mutually exclusive for a call (`ErrStale` for whichever comes second). R4 reads only releases, so a release still refuses an identical retry and an adoption does not.
- **Late results.** A transport result that arrives after an adoption is retained in `peer_late_results` and never consumed.
- **Replay.** `Replay` checks that every adoption names a gated, awaited call of the right run, that its key is the call's key, that its observation is exactly the one the descriptor derives, and that every conflict and late result belongs to an adoption. It cannot check that the peer told the truth.

D2: no rollback anchor exists anywhere in the runtime, API or format. D3: nothing reclaims fences or adoptions; both are retained for the life of the store.

## Evidence

Executor tests (`internal/executor/peer_settlement_test.go`): admitted and not-applied adoption; refusals (another key, `absent` as an answer, admitted with no payload or a payload outside the output schema, a payload on a not-applied answer, an oversize receipt); R1 (the gate's own owner may not adopt) and the format gate (adoption refused in 120); first answer wins with conflicts retained; release/adoption exclusion; stale after a result; late result retained and unconsumed; crash before commit (boundary `adoption.staged`, nothing retained); nine tamper cases rejected by `Replay`; 124→125 promotion on conflicting receipts; `FenceInput` on formats 100 and 3; reserved subject.

Process experiment (`research/crosshost`, the same TCP fault proxy as 00-contract):

| | Schedule | Result |
|---|---|---|
| X10 | B admits, the reply is dropped; fence; adopt | A adopts `admitted`, its run succeeds without sending again; X5's stuck state is gone |
| X11 | X8's schedule (identical retry after a fence) with adoption | the identical retry is sent, B accepts it once and refuses the healed original; A succeeds. Closes X8 |
| X12 | X9's schedule with adoption | `refused` is adopted as not applied; A fails honestly |

X1–X9 still pass unchanged; X2–X9 still use the old fence-or-release driver policies, so the retained counterexamples X3, X4, X6, X7 and X8 are still reproduced as before.

Campaign, 200 trials per policy, same parameters as [`campaign-200.json`](campaign-200.json); totals in [`campaign-200-adopt.json`](campaign-200-adopt.json). The rows for `none`, `release`, `lookup` and `fence` are byte-identical to the archived run. Prediction written into the test before the run: `adopt` has no stuck trial.

| Policy | Exactly once | Failed honestly | Stuck | Duplicate | Contradicted | Invented |
|---|---|---|---|---|---|---|
| fence (00-contract) | 104 | 10 | 86 | 0 | 0 | 0 |
| **adopt** | **190** | 10 | **0** | 0 | 0 | 0 |

The prediction held. The 10 honest failures are trials in which every one of the program's three attempts was settled as not applied. This is the tested counterpart of F8 for this protocol; it is not a proof.

## Limits

- The executor trusts the evidence. `Replay` checks its binding to the key and the call, not that B answered truthfully or that B never rolls back (F6, F10, X7).
- A flip of a stored descriptor between `refused` and `fenced` is detected by `Replay` only when a conflict record contradicts it (tamper case "answer flipped"). Without one, both answers bind the same not-applied observation, so the store is internally consistent either way.
- A semantic retry (different payload) after a release is still invisible to R4; only an adoption makes "not applied" known.
- An adoption after a release is refused. A store that released a call before it could adopt must keep the release.
- The line has no composition, reconciliation or template admission form, and the fence answer is only as stable as B's single trusted writer (W).
- One host, loopback TCP, a 300 ms timeout, in-process B, no process kills in the campaign.

## Reproduce

```sh
go test -count=1 -run 'Peer|Fence' ./internal/executor/
go test -count=1 -race ./research/crosshost/
CROSSHOST_TRIALS=200 CROSSHOST_OUT=campaign-200-adopt.json \
  go test -count=1 -timeout 60m -run TestCampaign ./research/crosshost/   # ~9 min
```
