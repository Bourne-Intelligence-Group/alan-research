# Phase 4A: a bounded loop in which a model proposes the next tool call

Status: specification with executable witnesses. Base `alan-research`
`7d36173c`. Runtime counterpart: `alan` v0.1.0 (`680b1d2`). Tracked as
Sprints ALN-45.

## Question

Most agents that developers want to build let a language model choose the next
tool, observe its result and choose again. Can ALAN express that loop so that
the model only *proposes*, the retained program *decides*, and the existing
guarantees still hold: no tool runs on an undeclared or unauthorized proposal,
no committed proposal is requested again after a restart, no unknown tool
outcome is re-sent or turned into an invented result, and replay dispatches
nothing?

## Construction

The loop uses only existing reducer steps (`Repeat`, `Request`, `Await`,
`IfEqual`, `Set`, `Append`, `Add`, `Success`, `Failure`). It needs no new
step, store format or format number. The witness program is
`research/toolchoice/toolchoice_test.go` (`agent`).

1. **Turn budget.** `Repeat(N)` bounds the loop. Each turn makes at most one
   model request and at most one tool request, so a run makes at most `2N`
   effect requests. After `N` turns without a finish proposal the program fails.
   Runner step and dispatch budgets and root budgets still apply on top.
2. **Proposal.** The model effect's input is the task and the retained
   transcript. Its output is one closed record: `tool`, `query` and `text`.
   `tool` is either an enum of the declared tool names (closed contract) or a
   bounded string (open contract).
3. **Validation.** The proposal arrives as an ordinary adapter observation. The
   program checks `valid` first. An invalid proposal (malformed, refused, out of
   bounds, or outside the enum) ends the run before any tool intent exists.
4. **Dispatch by branch.** The program compares `tool` against each declared
   tool name with `IfEqual`. Only a matching branch issues that tool's
   `Request`. A name that matches no branch fails the run. A finish proposal
   sets the output and succeeds.
5. **Result as value.** A tool's validated result, or a known rejection's
   `disposition`, is appended to the transcript with the proposal. The next
   model request sees both.

A host does not interpret the proposal. It cannot run a tool the program did
not request, and the program cannot request a tool whose effect it did not
declare at compile time or whose grant the store does not hold.

## Claims and evidence

All rows are tested implementation properties of the research executor at the
base commit, for the witness program and the stated fixtures. They are not
proofs over all programs, models or hosts.

| # | Claim | Witness |
| --- | --- | --- |
| W1 | Over three turns (search, note, finish) the run succeeds with five transcript rows. The model is called 3 times and each tool once. Replay agrees and dispatches nothing. | `TestToolLoopCompletes`: 34 history entries, 5 intents |
| W2 | If the host stops after the proposal is consumed and the tool intent committed, but before the tool's adapter is available, a fresh owner dispatches that tool once and does not ask the model for that turn again. | `TestCommittedProposalSurvivesRestart`: model 3, search 1 across two owners |
| W3 | With the closed contract, a proposal naming an undeclared tool is an invalid observation. Its `tool` binds the typed default `""`. The run fails with the model request as its only intent. | `TestUndeclaredToolIsInvalidObservation` |
| W4 | With the open contract, the same proposal is a *valid* observation that retains `delete_everything`. Only the branch structure keeps it from any tool. The run fails with one intent. | `TestUndeclaredToolWithoutEnumStopsAtBranch` |
| W5 | A provider refusal is a known rejection with typed defaults. The run fails with no tool intent. | `TestRefusedProposalFails` |
| W6 | A model that never finishes is asked exactly `N` times. The run fails with `2N` transcript rows. | `TestTurnBudgetBoundsModelCalls` (`N = 4`) |
| W7 | A known tool rejection is a value. The next model request receives the disposition `rejected` in the transcript and can finish. | `TestKnownToolRejectionIsShownToModel` |
| W8 | An unknown tool outcome is not a value. The run stays open at the tool's `Await`, the runner is quiescent, and a fresh owner neither re-sends the tool call nor asks the model again. | `TestUnknownToolOutcomeBlocksLoop` |
| W9 | If the store was provisioned without a tool's grant, a proposal for that tool commits an intent that authorization refuses. The tool is never called. The refusal reaches the program as disposition `grant_denied`, so the model sees it and can choose differently. | `TestWithheldGrantIsNotDispatched` |

Reproduce with `go test -count=1 -v ./research/toolchoice/`. The package is in
the CI smoke and blocking Staticcheck sets.

## What the attack found

- **The enum is load-bearing, not cosmetic (W3 vs W4).** Without it, an
  arbitrary model-chosen string is retained as valid program data. That is safe
  only while every use of `tool` is an equality test against literals. Under the
  earlier compiler weaknesses (an unconstrained string flowing into an enum sink,
  or constraints erased at a branch join), an open `tool` is the value most
  likely to reach a sink the author did not intend. The helper in ALN-47 must
  therefore emit the closed contract, and the adapter in ALN-46 must send the
  enum to the provider and validate against it.
- **Denial and rejection are distinguishable values (W7, W9).** A program that
  binds `disposition` can tell `grant_denied` from a tool's own `rejected`. A
  program that maps every invalid result to one string loses that distinction.
  The helper should pass the disposition through.
- **Unknown outcomes stop the loop (W8).** Inside one run there is no construct
  that turns an unresolved paid request into a value. That is the honest
  semantics: the model cannot be told "the call might have happened" without the
  program inventing an outcome. Continuing requires a new run that starts from
  retained evidence, which in `alan` is the protected continuation
  (`BoundedSeries`, `Store.ApproveContinuation`). The research executor does not
  have that construction, so this note does not test it. *Correction after
  ALN-47:* the runtime's continuation slot restricts its successor to one
  ordinary adapter operation with the same prepared action as its predecessor,
  so it cannot continue a multi-effect tool loop. Continuing past an unknown tool
  outcome is therefore an open obligation, not a runtime feature (ALN-53). [Phase 4E](../phase4e/00-contract.md) specifies the way forward: an operator release of one settled unknown await inside the same run, with a fence against identical resends.
- **A missing adapter is an error here, an identity in the runtime.** The
  research runner returns a plain error for an unregistered capability (W2). The
  runtime exposes a Go error identity for the same state. The behavior that
  matters (the committed request stays unspent) is the same.

## Requirements for ALN-46 and ALN-47

1. The model adapter accepts the transcript as a bounded list input and returns
   one closed proposal record. The tool name is an enum of declared tools; each
   tool's arguments are explicit bounded fields (a flattened union). The adapter
   never executes a tool.
2. The helper compiles to the construction above: validate, branch on literal
   tool names, append proposal and result-or-disposition, `Repeat(N)`, fail on
   exhaustion. It rejects a tool set whose names are not distinct, or whose
   argument fields would collide in the flattened record.
3. Each turn's two requests keep distinct operation identities within the
   generation (W1 and W2 rely on it).
4. An unknown tool outcome leaves the run open. Any way forward must start a new
   run that receives the unresolved operation as retained evidence, never a
   synthesized result. No existing construct does this for a tool loop (see the
   correction above).

## Assumptions and limits

- Single trusted host and store, as in the runtime's stated fault model.
- Adapters are trusted deployment code. A tool adapter that ignores its
  declared input is outside these claims.
- The model is untrusted. Nothing here depends on its proposals being sensible,
  only on their being validated before use.
- Transcript size is bounded by the list declaration (`2N` rows and a byte
  bound). Exceeding the byte bound on append is not exercised here.
- No manuscript claim moves. The construction is an application of existing
  observation, intent and authorization semantics. A worked example in the
  monograph is left to the manuscript goal (G4).
