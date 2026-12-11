# Phase 4E: continuing a tool loop after an unknown tool outcome

Status: contract and attack note with a bounded model and one executable counterexample. Nothing is implemented. Base `alan-research` at `2990b922`, `alan` at `283ade1`. Tracked as Sprints ALN-53.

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
- explores every interleaving of gate, dispatch (applied and answered, applied or not with a lost response, or applied or not with the owner crashing mid-send), late receipts, owner ends (at most 2), and at most 2 operator actions.

Each rejected design must reach a named violation. The selected design must reach none, and it must still reach both a finish after a release and a late receipt retained without being consumed.

| # | Design | Result | Shortest counterexample |
|---|---|---|---|
| M1 | Host copy: the application starts a new, unlinked run | blind resend; fork | propose A, gate, dispatch (applied, owner crashes), copy, propose A, gate, dispatch |
| M2 | Linked, fenced successor; predecessor left open (today's slot shape) | fork | propose A, gate, dispatch (applied, owner crashes), successor, late receipt, predecessor consumes |
| M3 | Successor that closes the predecessor, with no fence | blind resend | as M1 |
| M4 | Release once the gate exists (no epoch check) | dispatch after release | propose A, gate, **release**, dispatch |
| M5 | Release before the gate | dispatch after release | propose A, release, gate, dispatch |
| M6 | Release on a basis read earlier and not rechecked | invented ignorance | propose A, gate, dispatch (applied, owner crashes), read basis, late receipt, release |
| M7 | Selected release (R1, R2, R4) | **no violation** in 852 states; can continue to finish; late receipt retained unconsumed | — |
| M8 | Selected release without the fence | blind resend | propose A, gate, dispatch (crash), release, propose A, gate, dispatch |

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
- **Successors fork unless the predecessor is closed (M2).** This also applies to any future multi-effect continuation, not only tool loops.

## Format and versioning

A release is a new ordered fact and a new reduction rule for `Await`. A reader that does not know about it could replay a released await as still open, or miss a fence refusal. So the construct needs new store format numbers in each repository. **This contract assigns none.** The implementation ticket assigns them in both registries before any code uses them (research: [format-registry.md](../../format-registry.md); alan: `docs/releases/format-registry.md`). Program syntax does not change. The new `Await` rule fires only on a release fact, and only formats that admit releases can hold one.

## Manuscript implications (not edited here)

- **§6.3 (window W3).** A release is a new transition out of W3. It is an external, labelled operator input in the open transition system (§3.3), not a silent step.
- **§6.4–6.5.** After a release, continuation convergence with an uninterrupted run fails by construction: one run saw a result and the other saw `released_unknown`. This is the asymmetric case §8 already warns about, now with an explicit label. The directed epistemic prefix simulation should still hold, because a release only adds an observation of ignorance and removes nothing.
- **§5.3.** `released_unknown` is a known disposition about the *program's* knowledge. It does not move the effect up the epistemic lattice. The effect stays unknown until a receipt arrives.

These edits belong to the implementation ticket. They are not made here because nothing is implemented yet.

## Assumptions and limits

- Single trusted host and store. The operator is trusted local code with the owner API, as for `ApproveContinuation`.
- The model's bounds are small: 2 turns, 2 actions, 2 owner ends, 2 operator actions, one agent. It checks safety properties of the specification, not liveness, and not the executor or the runtime.
- It assumes that a later owner never sends gated work. That holds in both executors today (Phase 4A W8; the runtime's unknown-outcome rule).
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
