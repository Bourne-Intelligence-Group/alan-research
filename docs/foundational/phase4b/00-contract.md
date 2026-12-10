# Phase 4B: supervision written with `author`

Status: specification and attack review. Base: `alan-research` at `468114ac` and `alan` at `4b93d8c`. Tracked as Sprints ALN-51. The `alan` implementation will follow this contract.

## Question

The runtime already supports supervision: lifecycle requests (`Retry`, `CancelRun`, `RetireSubject`), terminal notifications and peer messages. Only raw `alan/1d/v1` programs can use the first two. The nested demo (`internal/executor/examples.go`) and `examples/delegation` hand-write them.

Can `author` express a supervisor while meeting four conditions?

- Lifecycle authority, communication permission and provenance stay separate grants.
- Physical recovery is never counted as a logical retry.
- Every authored program still terminates.
- No existing program profile is reinterpreted.

## Construction

The lowering uses only instructions the reducer already has. It is the nested demo's inner program, written in structured form.

1. **Declaration.** A definition names each supervised worker: its subject, the terminal obligation, and the lifecycle operations it may request. A worker with no operations is observed only.
2. **Waiting for an outcome.** `AwaitTerminal` lowers to `receive` with kind `terminal` and provenance `runtime-terminal`. The source is the declared worker as a literal, and the obligation is the declared one. The generation is an operand, usually a variable holding the expected generation. It binds `outcome`.
3. **Requesting a lifecycle operation.** `RequestLifecycle` lowers to `emit` of kind `lifecycle`. The target is the declared worker, the generation is an operand, the obligation is the declared one, and the payload holds the operation literal and authority revision 1. The intent ID is stored in a handle variable, as `Request` does for adapters.
4. **Waiting for the decision.** `AwaitLifecycle` lowers to `receive` with kind `lifecycle`, provenance `runtime-lifecycle` and the handle as its operation. It binds `accepted`, `reason`, `successor` and `disposition`.
5. **Messages to a later generation.** After an accepted retry the worker runs as generation g+1. A send to a declared worker may take a generation operand. Sends to every other peer keep generation 1.
6. **Bounded retries.** A retry policy is a `Repeat(limit+1)` around wait, branch and request. It has no backward jump. The counter is an ordinary variable, updated in the same commit as the lifecycle intent, as in the raw demo.
7. **Grants.** `Application.Provision` derives the grants from the declaration, one per kind:
   - an `observation`/`terminal` grant from the worker to the supervisor for the obligation;
   - one `lifecycle` grant from the supervisor to the worker for each declared operation;
   - `message` grants for ports, as it does today.
   No grant implies another.

## Profile

Definitions without supervision compile exactly as today, to `alan/1e/v1` or `alan/1g/v1`, byte for byte. A definition with any supervision declaration compiles to a new profile:

| | |
|---|---|
| Semantics string | `alan/1h/v1` (collection semantics plus declared supervision) |
| Compiler string | `alan/author/v3` |
| Validator | Everything `alan/1g/v1` checks, including the refusal of backward `jump` and `branch` targets, plus the declaration checks below |
| Store format | Unchanged. No new format number. |

Declaration checks at program validation and at each intent and receive:

- A lifecycle intent must name a declared worker and one of its declared operations.
- A terminal or lifecycle receive must match a declared worker and obligation.
- A send with a generation operand must target a declared worker.

Reusing `alan/1g/v1` with a new optional metadata field was rejected. It would reinterpret a published label: a v0.1.0 reader decodes program metadata strictly and would fail with a JSON unknown-field error, not with `ErrVersion`. A new string makes the old reader's answer `ErrVersion` at validation, before any reduction.

## Claims and evidence

| Claim | Kind | Evidence |
|---|---|---|
| Physical recovery is not a retry: a crash after the lifecycle intent keeps one budget charge, the same supervisor generation and the original operation, even across a second crash | Tested implementation property (raw lowering) | `internal/durabletest/crash_test.go` `TestAutomaticNestedAuthorizationDecisionTerminalAndRepeatedCrash`, passing at `468114ac` |
| An accepted retry starts generation g+1 at its initial projection with a recorded origin | Tested implementation property | `internal/executor/supervision_test.go` `TestNestedOrdinaryProgramsExecuteRealSuccessor`; `lifecycle_test.go` |
| Observation of an outcome does not grant lifecycle authority | Tested (raw); to be retested through `author` | `internal/executor/lifecycle.go` `decideTarget` refuses a request without a `lifecycle` grant with reason `grant_denied`, whatever observation grants exist; `lifecycle_test.go` `TestLifecycleObserverWithoutGrantGetsRetainedRejection` checks it for an observer that has no grant |
| Every `alan/1h/v1` program terminates within the `alan/1g/v1` bound | Proof by inclusion | 1h adds no instruction form and keeps the forward-only rule. Theorem 2.6's hypothesis is the 1g validator, and 1h's validator includes it |
| Existing author programs are unchanged | To be tested in `alan` | Golden bytes for 1e and 1g compilations before and after |

All the commands above were run for this contract (with `TestLifecycle` covering the observer case): `go test -tags integration -run 'TestNested|TestRetryProbe|TestLifecycle|TestRetryRaces|TestAutomaticNested|TestAutomaticCLINested' ./internal/executor ./internal/durabletest` passed.

## Attacks

1. **A crash counted as a failure.** The supervisor's counter is a retained variable, changed only by the commit that emits the lifecycle intent. A crash between commits leaves it unchanged. A recovered worker does not emit a terminal, so `AwaitTerminal` keeps waiting. *Holds* (row 1).
2. **A refused request is free.** The counter is charged when the request is emitted, not when it is accepted, so a refused or denied request still uses a slot. This is conservative and is the policy the raw demo chose. *Documented.*
3. **A stale outcome.** Each generation has one terminal. The supervisor waits on the generation it expects and updates that variable only after an accepted decision. A terminal from generation g cannot satisfy a wait for g+1. *Holds* by matching on the generation operand.
4. **Provenance spoofing.** A peer message on the same obligation cannot satisfy `AwaitTerminal` or `AwaitLifecycle`, because the receive matches kind and provenance as well as the obligation. *Holds.*
5. **Authority by observation.** A worker declared with no operations gets only the terminal grant. A `RequestLifecycle` for it fails at compile time. A hand-edited program fails at validation, and a missing grant still yields a refused decision (`grant_denied`) at run time. *Three independent refusals.*
6. **Retrying an invoked member.** The runtime refuses `Retry` on a composition member (`invocation_retry_unsupported`). `author` supervision is limited to static subjects of the same application, and provisioning rejects a worker that is not one. *Limit.*
7. **A retried supervisor.** An author worker admits messages only from generation-1 sources (`authorAdmissionValid`). If a supervisor is itself retried, its new generation's messages to an author worker are refused. *Finding.* The first version supports one level: a supervisor that is not itself retried. Nested retry chains stay raw until the worker-side admission rule is designed.
8. **Reciprocal serial wait.** Two author peers that each send a request and then wait for the other's reply, without servicing the other's request while waiting, wait forever. This is the known serial-wait limit (Monograph §6.11; `examples/delegation`). `author` adds no servicing construct. *Limit, to be documented with the author messaging guide.*

## Requirements for the `alan` implementation (ALN-51)

- Add the declaration, `AwaitTerminal`, `RequestLifecycle`, `AwaitLifecycle` and a generation-operand send. Emit `alan/1h/v1` only when a declaration exists.
- Add golden tests that 1e and 1g output bytes are unchanged.
- Add a supervisor that retries a failed worker once, written with `author`. Process tests must cover:
  - kill during the worker, which is recovered with the budget not charged;
  - kill after the lifecycle intent, with one charge kept across recovery;
  - a worker that fails twice, so the supervisor fails after one retry;
  - replay.
- Add a two-peer exchange written with `author` (existing `Send` and `Receive`) and document the serial-wait limit.
- Make `ErrVersion` the old reader's answer for a 1h program. Test it with a v0.1.0 reader.
- Call out the API golden diff.

## Assumptions

- One trusted writer and a single host, as for the rest of the runtime.
- Terminal routing is static. The destinations come from the grants at provisioning.
- A lifecycle decision is local and immediate. There is no unknown external outcome for lifecycle operations.
