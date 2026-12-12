# History

These files are kept for reference and do not describe the current code.

- [`2026-11-15-adversarial-review.md`](2026-11-15-adversarial-review.md) is an independent adversarial review of commit `aa7a1d2181459f7e40803b4fb9709c59af39b796`, taken when the repository was `JakeFAU/alan-research`. Its verdict and findings apply to that commit only. It is kept unchanged, including its repository names and links. For the status of a finding today, read the later qualification records under [`docs/foundational/`](../foundational/) and the [monograph](../../paper/alan-dissertation.md).

- [`2026-12-12-owner-lock-loss.md`](2026-12-12-owner-lock-loss.md) retains the two-owner counterexample for an unlinked lock file (alan finding FR-20261205-2) as it behaved before ALN-78, and records the detection that replaced it.

Failure patterns that earlier reviews missed are listed for agents in [`memory/adversarial/known_weaknesses.md`](../../memory/adversarial/known_weaknesses.md).

## Status of the 2026-11-15 review findings

Checked on 2026-12-10 at `f371e156`. Each regression test named here was run at that commit and passed. Tests marked *(integration)* need `-tags integration`.

| Finding | Counterexample | Status | Fix | Regression evidence |
| --- | --- | --- | --- | --- |
| 1. `selectReady` error aborts `Store.Run` | A, C | Fixed | `6913566b` | `TestRunnerIsolatesReductionFault`, `TestRunnerSkipsObservationWhoseBindingExceedsProjectionLimit` (`internal/executor/runner_fault_isolation_test.go`) |
| 2. `author.Compile` misses `MaxBytes`, enum containment and join constraints | A | Fixed | `28cf2e28` | `TestCompileStringSchemaContainment`, `TestCompileStringSchemaBranchJoin`, `TestCompiledStringBoundsAgainstReducer` (`author/compiler_soundness_test.go`) |
| 3. Root success closes the scope while accepted children are unpublished | C | Fixed in research by composition v2 (drain) | `3d1d63fa` | `TestAcceptedDescendantScopeRemainsOpenAfterRootSuccess`, `TestLegacyCompositionRetainsRootSuccessFenceAcrossReopen`, `TestFailedCancelledAndRetiredRootFenceAcceptedDescendant` (`internal/executor/composition_drain_regression_test.go`); `TestAcceptedChildAdapterDrainsAfterRootSuccess` *(integration)* |
| 4. `SettleRoot` and `PendingInvocations` disagree on rejected children | C | Fixed | `3d1d63fa` | `TestRootPendingInvocationsDistinguishesRejectedAndUnadmitted` (`internal/executor/composition_pending_regression_test.go`) |
| 5. Dynamic `AwaitInvocation` accepts plain string handles | B | Fixed | `28cf2e28` | `TestInvocationAwaitRejectsKnownWrongDeclarationAndNonString`, `TestInvocationHandleProvenanceRejectsUntrustedStrings` (`author/retained_handles_test.go`) |
| 6. Reviewed checkout lacks lifecycle authority operations, formats 13–16 and a retirement revision increment | — | Resolved by rescoping the manuscript, not by code: retirement sets a tombstone at the current revision by design | `49aa0a4f`, `6ae0c047` | Manuscript §4.1 and the retirement rule; no new test |

Stores written under composition v1 (formats 17–20 here) keep the Finding 3 behavior: the root-success fence is retained across reopen, and `TestLegacyCompositionRetainsRootSuccessFenceAcrossReopen` checks that. The separate `alan` runtime has not yet ported composition v2; until it does, its v1 limit stands as documented in its v0.1.0 release notes.
