# Phase 4C: descendant draining for dispatch admissions, continuations and request authority

Status: contract and runtime qualification. Base: `alan-research` at `f440a85e` and `alan` at `5285a8f`. Tracked as Sprints ALN-52. Implemented in `alan` (formats 39–46).

## Question

Composition v2 (research `3d1d63fa`, `alan` formats 31–38) changes one thing. When a root succeeds, it closes only the static members of its scope. Invocations the root accepted but never awaited keep running until they publish, are frozen or are closed.

In v1 the root's success fences such a child. The root's publication still waits for that child, so the root's outcome stays pending forever.

`alan` did not offer v2 for three opt-in protocols that exist only in the runtime:
- dispatch-admission journaling (formats 9/10);
- protected continuations (11/12);
- request authority (13–16).

Does each of them need a v2 line? If so, does draining keep each protocol's own guarantees?

## Claims

| # | Claim | Kind | Evidence |
|---|---|---|---|
| 1 | Request authority cannot reach the stuck-root schedule, so v1 and v2 are observably identical for it and no v2 line is needed. | Argument from the admission rules | `Create` and the profile reader require `len(Templates) == 0` for request authority (`alan` `internal/executor/composition_store.go`, `store.go`, `inspection_deployment.go`). With no template, no invocation can be accepted, so no scope has a descendant. The drain rule only differs when a descendant exists (`compositionPrefix.closed`). |
| 2 | A dispatch-admission composition whose root succeeds without awaiting an accepted child drains under v2. The child's adapter call is admitted, its gate is journaled once, the root then publishes, and replay, inspection and reopen accept the store. | Tested implementation property | `alan` `TestAcceptedChildAdapterDrainsAfterRootSuccess/drain/dispatch-admissions` (format 39). |
| 3 | The same schedule under v1 still refuses the child with `scope_closed`, and retirement still closes a v2 scope. | Tested implementation property | `.../legacy/dispatch-admissions` (format 9) and `.../retirement/dispatch-admissions` (format 39). |
| 4 | Continuation approval, selection and receipt-conflict promotion behave on the v2 lines as on 11/12, scoped and unscoped. | Tested implementation property | `TestDrainContinuationConflictPromotion` (41→42) and `TestScopedDrainContinuationConflictPromotion` (45→46). |
| 5 | The lineage marker cannot be changed on one side: a v2 profile on a v1 number, or the reverse, is refused by replay, inspection and open. | Tested implementation property | `TestDrainLineageCannotBeChangedOnOneSide`, including the four dispatch cases. |
| 6 | Readers older than `alan` v0.2.0 refuse the new numbers with `unsupported version`. | Checked by hand | A consumer module pinned to `alan` v0.1.0 opened and replayed a format-39 store and got `unsupported version` for both. |

## Why the guarantees carry over

- **Dispatch admission.** The journal records that the local call gate admitted a prepared request after a given composition fact. Draining changes which scopes count as closed, and the gate already asks the same closure question. On v2 that question includes the drain rule. The journal's own rules are unchanged:
  - one admission per intent;
  - the prepared digest is bound;
  - the admission is ordered after a fact.
- **Continuation.** A continuation's predecessor and successor are static members, and each has its own root. v2 closes static members exactly as v1 does. Draining affects only invocations accepted by some root. So an approval's basis is computed over the same facts as before:
  - the predecessor's reservation, gate and result;
  - the target's authority.

## Attacks

1. **Mislabel the line.** Set number 39 under a v1 profile, or 9 under a v2 profile, or 31 on a dispatch store. Refused (claim 5).
2. **Promote across lines.** A losing receipt on a 39 store must give 40, not 33 or 10. The table maps it (`TestDrainFormatTable` checks that every promotion keeps base, scope and features).
3. **Explicit v2 with request authority.** Still `ErrVersion` (`TestCreateDefaultsToDrainOnlyWhereALineExists`).
4. **Old reader.** Refused (claim 6).

## Limits and open obligations

- **Not qualified in research.** The research executor has none of these three protocols. The qualification is `alan`'s tests. This document is the research-side record of the contract and of the request-authority argument.
- **Continuation untested with a drained descendant.** No schedule exercises a continuation approval alongside a drained descendant in the same store. The argument above says the two cannot interact. That is an argument, not a test.
- **Outing planner stays on v1.** It pins format 9, because its independent Python oracle models exactly that format. Porting the oracle is separate work.
- **`author.BoundedSeries` stays on v1.** It names v1 and has no templates, so claim 1's reasoning applies to it too.
