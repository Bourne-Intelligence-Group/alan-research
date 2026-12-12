# Phase 4E: continuing a tool loop after an unknown tool outcome

Status: contract and attack note with a bounded model and one executable counterexample (ALN-53, base `alan-research` at `2990b922`, `alan` at `283ade1`). **Implemented in the research executor by ALN-55** on store formats 120 and 121; see [Implementation](#implementation-aln-55). The alan port is ALN-56.

## Question

A tool loop stops when a tool call's outcome is unknown ([Phase 4A](../phase4a/00-contract.md) W8). The run stays open at that tool's `Await`. A fresh owner does not send the call again and does not ask the model again. That is honest, but the agent can never finish.

How can the agent go on without breaking any of these?
- No unknown call is sent again automatically.
- No result is invented.
- Replay dispatches nothing.
- One agent never becomes two agents making progress at once.

## Decision

**A new construct: an operator *release* of one unknown await, inside the same run.** This does not generalize the continuation slot.

Once the owner that admitted a call's dispatch gate has ended, a trusted local operator can release that call. The program's `Await` then binds a known non-result: `valid = false`, disposition `released_unknown`, and typed defaults for every result field. The tool loop appends that disposition to the transcript, and the model sees it on its next turn. The call itself stays unresolved forever, unless a real receipt arrives later.

### Rules

1. **R1. Only a settled unknown can be released.** In its write transaction, a release checks all of the following:
   - The awaited operation has a dispatch gate.
   - No result is retained for it.
   - The owner epoch that admitted the gate is earlier than the releasing owner's epoch.

   A later owner never sends gated work, so after R1 no send of this operation can still start. The runtime retains no durable "transport ended" fact. The gate epoch is the only evidence of this that Replay can check. In practice the operator closes or loses the owner that dispatched the call, opens a new owner, and releases from that one.

   **Assumption: an owner epoch ends only after its transports end.** The epoch condition says nothing about a call that outlives the owner that admitted it. It is sound only if a later owner cannot exist while such a call may still send, that is, the owner lock is held until every admitted call has returned or its process has exited. This executor meets the assumption by joining every admitted call before `Close` releases the lock, so an `Execute` that ignores cancellation blocks `Close` (witness `TestReleaseWaitsForContextIgnoringCall`). The runtime stops waiting on such a call after a grace; there the assumption failed until the owner was made to keep its lock while the abandoned call runs (alan failure-recovery finding FR-20261212-1, 2026-12-12). The bounded model `research/unknowncontinuation` checks this assumption (M9, ALN-75): when a close can leave a started transport running, the selected release reaches dispatch after release, and when a close waits for its transports, it reaches no violation (M7). R1 also assumes the owner lock excludes a second live owner, which fails if the lock file is unlinked or replaced while held. The executor now detects that loss before its next commit or dispatch (`ErrOwnershipLost`, ALN-78), but a transport the stale owner already started is not stopped ([retained counterexample](../../history/2026-12-12-owner-lock-loss.md)).
2. **R2. The basis is rechecked when the release commits.** The operator submits a basis taken from inspection:
   - the run;
   - the operation ID;
   - the prepared digest;
   - the gate's owner epoch;
   - the absence of a result.

   If a result or a later fact makes the basis wrong, the release fails with `ErrStale`. Submitting an identical committed release again returns the original decision.
3. **R3. A release binds a value, not a result.** The await reduces with a disposition that says only that the outcome was not observed. It never binds result fields from evidence, because none exists. The program can branch on the disposition but learns nothing about the world.
4. **R4. The run is fenced.** After a release, and while any operation in the run is gated with no result, committing an intent is refused if its effect, capability and typed parameters match that operation byte for byte. The refusal is the known disposition `unresolved_duplicate`. It reaches the program the way `grant_denied` does (Phase 4A W9), so the model sees it. The check runs at intent commitment, before reservation or expenditure.
5. **R5. A late receipt is evidence, never input.** A receipt for a released operation can still be recorded, for example by controlled reconciliation. It settles the operation as known, and inspection shows it as retained after release and unconsumed. The program has already moved on, so the receipt never reaches it. It does not refund anything.
6. **R6. No new budget.** The released call's opportunity and charge stay spent. The loop's `Repeat(N)`, the run's root allowance and the runner budgets apply unchanged. A release on a closed run, a closed scope or a retired subject is refused.
7. **R7. Replay and inspection validate without an adapter.** Each release is an ordered fact. An independent check verifies:
   - it follows the gate;
   - the gate's epoch is earlier than the release's epoch;
   - no result precedes it;
   - the await consumed it and not a result;
   - the fence refused every identical action committed after it.

### Why not generalize the continuation slot

The ticket proposed a successor run seeded from the predecessor's transcript. The model below shows what that needs before it is safe:
- The predecessor's wait must be closed in the same transaction, or a late receipt revives it next to the successor (M2).
- The successor must be fenced, or it re-sends the call (M3).

With both added, the successor becomes a release plus extra machinery:
- a copied transcript bound by digest;
- a new root and budget;
- one statically provisioned slot for every await that might turn out unknown.

The continuation slot also restricts its successor to one effect with the same prepared action, which is the opposite of a tool loop. A release reuses the run's own identity, transcript and budget, so it needs no copy and no new slot.

## Evidence

All model rows are a bounded, model-checked property of the specification in `research/unknowncontinuation/model_test.go`, not of any implementation. The model:
- shares no code with the executor;
- has an adversarial model propose actions A, B or finish over a 2-turn budget;
- explores every interleaving of gate, transport start (only by the owner that admitted the gate), send (applied and answered, or applied or not with a lost response), late receipts, owner ends (at most 2), and at most 2 operator actions;
- ends an owner by crash or by close. A crash kills its in-flight transports, each applied or not. By default a close waits until every started transport has returned (the owner-end assumption of R1). M9 drops that assumption, so a close can leave a transport running that sends under a later owner.

Each rejected design must reach a named violation. The selected design must reach none, and it must still reach both a finish after a release and a late receipt retained without being consumed.

| # | Design | Result | Shortest counterexample |
|---|---|---|---|
| M1 | Host copy: the application starts a new, unlinked run | blind resend; fork | propose A, gate, owner closes, copy, propose A, gate, start, send |
| M2 | Linked, fenced successor; predecessor left open (today's slot shape) | fork | propose A, gate, start, owner crashes (applied), successor, late receipt, predecessor consumes |
| M3 | Successor that closes the predecessor, with no fence | blind resend | as M1 |
| M4 | Release once the gate exists (no epoch check) | dispatch after release | propose A, gate, start, **release**, send |
| M5 | Release before the gate | dispatch after release | propose A, release, gate, start, send |
| M6 | Release on a basis read earlier and not rechecked | invented ignorance | propose A, gate, start, owner crashes (applied), read basis, late receipt, release |
| M7 | Selected release (R1, R2, R4) | **no violation** in 906 states; can continue to finish; late receipt retained unconsumed | — |
| M8 | Selected release without the fence | blind resend | propose A, gate, owner closes, release, propose A, gate, start, send |
| M9 | Selected release when a close can leave a started transport running | dispatch after release (1,090 states) | propose A, gate, start, **owner closes**, release, send |

In M1, M3 and M8 the gated operation never started a transport, but the store cannot tell: a gate with no result is unknown, so sending the same action again is a blind resend. M7 and M9 differ only in the close rule.

An executable counterexample on the research executor backs M1. `research/toolchoice` `TestHostCopyResendsUnknownTool` leaves one store open at an unknown `search`. A second store with the same program and task then sends the identical search again, so the endpoint sees `search` twice with query `opening date`. Nothing links the two stores, so no runtime rule could refuse it.

To reproduce:

```sh
go test -count=1 -v ./research/unknowncontinuation/
go test -count=1 -v -run TestHostCopyResendsUnknownTool ./research/toolchoice/
```

## What the attack found

- **The gate is not the send (M4).** The first draft let a release follow any gated operation with no result. The model found the window between the gate commit and the actual send. The gating owner is still alive and will send, so the program would be told "unknown" about a call that has not been made yet, and then the call would go out. The fix is R1's epoch condition. The runtime has no durable fact that marks the end of a transport, so an in-memory "not in flight" check would be true but could not be verified by Replay. The epoch condition can be.
- **The fence is load-bearing (M8).** Without it, the model, which is untrusted, can propose the same call and the run re-sends it. That is exactly the automatic retransmission the runtime forbids.
- **The fence is not business deduplication.** R4 refuses only byte-identical actions. A model that rephrases the same request (`"opening date"` versus `"date it opens"`) gets through. By §6.6, deduplication across generations cannot be decided from local evidence. The operator who approves the release accepts that risk, and the release records the operator's reason.
- **The owner-end assumption is load-bearing (M9, ALN-75).** R1's epoch condition proves that no *later* owner will start the call. It says nothing about a transport the ended owner already started. If a close can return while that transport still runs, the next owner passes R1 and releases, and then the call goes out. This is alan finding FR-20261212-1, where the runtime stopped waiting on an adapter call that ignored cancellation. Both executors now hold the owner lock until every started call returns.
- **Successors fork unless the predecessor is closed (M2).** This also applies to any future multi-effect continuation, not only tool loops.

## Format and versioning

A release is a new ordered fact and a new reduction rule for `Await`. A reader that does not know about it could replay a released await as still open, or miss a fence refusal. So the construct needs new store format numbers in each repository. **This contract assigns none.** *(Update, ALN-55: research assigned 120 and 121, and alan reserved 47–56 for its port.)* The implementation ticket assigns them in both registries before any code uses them (research: [format-registry.md](../../format-registry.md); alan: `docs/releases/format-registry.md`). Program syntax does not change. The new `Await` rule fires only on a release fact, and only formats that admit releases can hold one.

## Manuscript implications (not edited here)

- **§6.3 (window W3).** A release is a new transition out of W3. It is an external, labelled operator input in the open transition system (§3.3), not a silent step.
- **§6.4–6.5.** After a release, continuation convergence with an uninterrupted run fails by construction: one run saw a result and the other saw `released_unknown`. This is the asymmetric case §8 already warns about, now with an explicit label. The directed epistemic prefix simulation should still hold, because a release only adds an observation of ignorance and removes nothing.
- **§5.3.** `released_unknown` is a known disposition about the *program's* knowledge. It does not move the effect up the epistemic lattice. The effect stays unknown until a receipt arrives.

These edits belong to the implementation ticket. *(Update: made by ALN-55 in §5.3 and §6.3–6.5 of both manuscript files.)*

## Assumptions and limits

- Single trusted host and store. The operator is trusted local code with the owner API, as for `ApproveContinuation`.
- The model's bounds are small: 2 turns, 2 actions, 2 owner ends, 2 operator actions, one agent. It checks safety properties of the specification, not liveness, and not the executor or the runtime.
- It assumes that a later owner never starts gated work. That holds in both executors today (Phase 4A W8; the runtime's unknown-outcome rule). M7 also assumes that a close waits for its started transports; M9 shows what happens without that.
- Adapters are trusted. An adapter that sends after reporting failure is outside the claims.

## Follow-up tickets

- **Research implementation (Sprints I55):**
  - the release fact;
  - the `Await` rule;
  - the R4 fence;
  - inspection and Replay checks;
  - format numbers;
  - a runtime witness for each of M4–M8;
  - the manuscript paragraphs above.
- **alan port (Sprints I56):**
  - after the research implementation, citing its commit;
  - `Store.ReleaseUnknown`;
  - `author.ToolLoop` passing `released_unknown` to the model;
  - docs (`tool-loop.md`, `long-lived-agents.md`).

## Implementation (ALN-55)

Added 2026-12-11. The code is `internal/executor/release.go` plus small hooks in the adapter gate, `Commit`, the runner's observation scan, `Replay` and `Inspect`. Program syntax and the reducer are unchanged.

### How the rules are realized

| Rule | Realization |
|---|---|
| R1 | Format 120 adds `dispatch_gates(intent_id, epoch)`, written in the same transaction as an allowed `adapter_attempts` row. `ReleaseUnknown` refuses with `gate_owner_current` unless the gate's epoch is earlier than the run's current epoch, and with `not_gated` when no allowed gate exists. |
| R2 | `ReleaseBasis{Run, Operation, PreparedDigest, GateEpoch}` is rechecked inside the release transaction. A mismatch or a retained result is `ErrStale`. The same basis and reason again returns the stored release; a different reason is `ErrStale`. `UnknownBases` lists the bases of gated operations with no result and no release. |
| R3 | The release inserts one observation with the adapter kind, provenance and correlation of the operation, but its own identity, and the payload `effects.Result` gives for disposition `released_unknown`: `valid=false` and typed defaults. The existing `Await` reduction binds it. Nothing is written to `adapter_results` or `settlements`. |
| R4 | At the adapter gate, before the reservation decision: an allowed intent of the same run, committed after the release (sequence greater than the release's run sequence), with the same kind, capability, effect and payload bytes as a released operation, gets an attempt with `Allowed=false` and reason `unresolved_duplicate`. Its result carries that disposition to the program, like `grant_denied`. `validateAdapterAttempt` recomputes the same decision from retained rows. |
| R5 | A result recorded for a released operation also writes `late_results` in its own transaction. `Commit` and the runner refuse every adapter observation for a released operation except the release's own, so a late receipt stays unconsumed. |
| R6 | No budget is touched. A release is refused on a closed run (`source_closed`), a retired subject (`source_retired`) or a replaced generation. Format 120 is the ordinary line only, so no composition scope exists to be closed. |
| R7 | `validateReleases`, run by `Replay` and `Inspect`, checks for each release: contiguous decision order; the basis matches the allowed gate; gate epoch < release epoch ≤ run epoch; the release's run sequence is at or after the operation's own commit and the step it waited at ran in an epoch no later than the release; the release observation equals the expected one and was consumed exactly by the next step (or the run is still waiting); no other adapter observation for that operation was consumed; and a result exists only with its late marker. Every allowed attempt has exactly one gate. |

**Additional precondition.** A release is also refused with `not_awaiting` unless the run is currently waiting at an `Await` that the release observation satisfies. This makes "the await consumed it" exact: the release is consumed by the run's next step and by nothing else.

### What implementing it found

- **The authorization's epoch is not the gate's epoch.** The executor commits an authorization, then the gate, in separate transactions. If the owner crashes between them, the next owner reuses the retained authorization, gates and sends. Measuring R1 from the authorization's epoch would let that sending owner release its own call, which is M4 again. The gate therefore records its own epoch. Witness: `TestReleaseUsesGateEpochNotAuthorization` (authorization epoch 2, gate epoch 3, release refused at epoch 3 and accepted at 4).
- **"No result precedes the release" needs an ordering fact.** `adapter_results` carries no order, so Replay could not tell a result recorded before a release (which R2 forbids) from a late one. The `late_results` marker, written with the result, supplies that order.
- **A late receipt can be present before the run moves.** Both the release and a late receipt can satisfy the same `Await`. Without the selection rule in `Commit` and the runner, which one the run consumed would depend on observation identity order.
- **The fence belongs at the gate.** Refusing the identical intent at `Commit` would leave the program stuck, because the model's proposal had already been consumed. Refusing at the gate gives the program a known value, as R4 requires, and still happens before any reservation or send.

### Runtime witnesses

Public API, in the PR smoke set (`research/toolchoice/release_test.go`):

| Test | Model row | Result |
|---|---|---|
| `TestReleaseLetsLoopFinish` | M7 | search sent once; model sees `released_unknown`; run succeeds; Replay and Inspect accept; store is format 120 |
| `TestReleaseFencesIdenticalCall` | M8 | identical search refused as `unresolved_duplicate` and shown to the model; a rephrased search is sent; 2 searches in total |
| `TestReleaseRefusedToGatingOwner` | M4 | release refused (`gate_owner_current`) while the search is in flight and after its transport ends, by the same owner; accepted by the next owner with the same basis |
| `TestReleaseRefusedBeforeGate` | M5 | committed but ungated search: not listed, release refused (`not_gated`) |
| `TestReleaseBasisIsRecheckedAndIdempotent` | R2 | wrong gate epoch or digest is `ErrStale`; repeat returns the original; a new reason is `ErrStale` |
| `TestReleaseSurvivesRestartBeforeConsumption` | crash after commit | the release does not advance the run itself; the next owner consumes it; the search is not re-sent |
| `TestReleaseNeedsReleaseFormat` | format | a format-100 store refuses releases with `ErrVersion` |

Internal entry points (`internal/executor/release_test.go`, run by Main validation):

| Test | Row | Result |
|---|---|---|
| `TestReleaseLateReceiptRetainedUnconsumed` | R5 | an earlier owner's completion accounted after the release is recorded and settled; the run consumes the release anyway (valid=false); Inspect shows the release consumed with a late result and exactly one unconsumed observation, the receipt's |
| `TestReleaseStaleAfterReceipt` | M6 | a basis read before the receipt is `ErrStale` after it; the run consumes the real result |
| `TestReleaseUsesGateEpochNotAuthorization` | M4 variant | see above |
| `TestReleaseCrashBeforeCommit` | crash in the release transaction | nothing retained; Replay accepts; the release succeeds on retry |
| `TestReleaseWaitsForContextIgnoringCall` (`internal/executor/release_owner_end_test.go`) | R1 owner-end assumption | an `Execute` that ignores cancellation blocks `Close`; `Open` returns `ErrLocked` until it returns; the next owner then releases, after exactly one send |
| `TestReleaseRefusedWhenNotAwaiting` | precondition | `not_awaiting` when an instruction separates the request from its `Await` |
| `TestReleaseTamperRejected` | R7 | 7 edits (late marker removed, gate epoch, reason, receipt consumed, release unconsumed, release payload, decision order) each rejected by Replay as corrupt |
| `TestReleaseFormatGate` | format | 120 without a release table is `ErrVersion`; `UnknownRelease` with `LegacyFormat` is refused |

To reproduce:

```sh
go test -count=1 -v -run Release ./research/toolchoice/
go test -count=1 -v -run TestRelease ./internal/executor/
```

### Limits of the implementation

- **Adapter effects only.** External (`external_attempts`) effects have no release.
- **The ordinary line only.** Composition, reconciliation and the asset-scoped lines of alan are not covered here; the port decides which runtime lines gain a release.
- **Late receipts are reachable only through internal paths here.** The ordinary line has no controlled reconciliation, and a later owner never sends gated work, so a late receipt arises only from an earlier owner's in-process completion. The R5 witnesses use that path.
- **Release facts are not in the admission log.** The release observation is logged as an ordinary observation, but `dispatch_gates`, `unknown_releases` and `late_results`, like `adapter_attempts` and `adapter_results`, are not covered records. Replay checks their consistency, not their integrity against a consistent rewrite.
- **The fence compares bytes, as specified.** It is not business deduplication (see "What the attack found").
- The witnesses are tests of this executor under the scenarios named. They do not extend the bounded model's result to the implementation.
