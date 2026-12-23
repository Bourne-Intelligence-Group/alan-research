# Drain semantics for a graceful shutdown

Status: research result (ALN-177). Workstream D of the maintainer's ruling of 2026-12-23. Research and isolated prototypes only. Nothing here changes `alan`, a store format or the protocol, and building it needs a further ruling. It follows [the first report](02-graceful-shutdown.md), which has the measurements for today's behavior.

Baseline: `alan` `200ed33d`, `alan-protocol` 0.1.0, `alan-research` `13037c19`.

## Result

1. **A bounded, runtime-managed drain keeps every invariant in the ruling**, in a bounded model and in the prototype.
2. **Each rule of the drain is needed.** Dropping any one of six breaks an invariant, with a short counterexample.
3. **Runtime-managed draining is better than adapter-managed draining.** Both are safe. Only the runtime can store each answer as it arrives and avoid cutting off a call during admission.
4. **A drain that ends without being killed loses only calls that did not finish.** In the prototype, a stop at each of the 32 boundaries of a two-call run lost nothing. Killing the process at each later boundary as well (111 cases) never repeated a call and never left a false result.

**Recommendation:** build the runtime-managed drain, after the announcement-critical work. Decisions needed are at the end.

## State model

### Durable and volatile state

| Durable | Volatile |
| --- | --- |
| Request committed | Signal received |
| Attempt reserved | Draining |
| Result stored | Call running, answer in memory |
| Outcome delivered to the run | Contexts and timers |

A shutdown touches only the right-hand column.

### Linearization points

| Point | Where in `alan` | What it decides |
| --- | --- | --- |
| **B, boundary** | The run loop reads the closed `Stop` at the start of a turn | No turn after this one admits a call. The arrival of the signal itself decides nothing |
| **A, admission** | Commit of `reserveAdapterAttempt` | The effect's one attempt is spent. From here a restart must assume that it may have been sent |
| **T, transmission** | Somewhere inside `Execute` | Nothing the store can see. It is after A, or never |
| **C, cancellation** | The call's context ends: its own limit or the end of the grace | Only that the client stops waiting |
| **R, result** | Commit of `recordAdapterResult` | The outcome is known. An answer in memory is not yet a result |
| **E, end of ownership** | The store lock is released | Another process may open the store |

B and A are in the same loop, so they are ordered. A signal can arrive between the read of `Stop` and A. That call was admitted by a turn before B, and it is drained like any other. **At most one call can be admitted after the signal arrives, and none after B.**

### Transitions

| State | Event | Next |
| --- | --- | --- |
| Running | First signal | Running, `Stop` closed |
| Running | B, calls active | Draining |
| Running or draining | B, no call active | Ended |
| Draining | An answer arrives | Validate, then R. Draining, or ended if it was the last |
| Draining | A call reaches its own limit | Unknown. Draining, or ended |
| Draining | The grace ends | C for every call |
| Cancelled | A call does not return within 5 s | Abandoned: unknown |
| Any | Second signal, SIGKILL, crash | Gone. Durable state stands |

## Invariants

The model is [`research/shutdownmodel`](../../../research/shutdownmodel). It shares no code with the runtime. It has two effects, one signal, one kill at any step, one restart, a provider that can apply a request after the client is gone, and adapters that can ignore cancellation. It visits all 54,209 states of the drain within its bounds (call limit 3, grace 2, abandonment 1 tick).

| Ruling, D2 | How it is kept | Without the rule: shortest counterexample |
| --- | --- | --- |
| Shutdown cannot authorize a dispatch | Nothing is admitted after B | signal; request; boundary; **admit** |
| Cancellation cannot establish non-execution | A cancelled call that was sent is unknown | admit; reserve; call; send; limit ends; adapter gives up; **store "failed"**, and the provider can still apply it |
| Draining cannot extend indefinitely | The grace, then abandonment | admit; signal; reserve; call; boundary; **tick for ever**, if the runner never abandons or the grace has no end |
| Existing deadlines stay effective | A call's limit runs from its start and is not reset | With no grace, the call limit alone still ends a drain (3 ticks). Without both, it does not end |
| A result is not durable before it is stored | Nothing uses an answer before R | answer arrives; **use result** |
| Forced termination cannot weaken restart safety | A reserved attempt is never sent again | reserve; call; send; kill; restart; **send again** |
| Replay does not depend on the shutdown | Nothing about it is stored | See below |
| No hidden retry | As for restart safety | The same |

**Replay.** The model compares logs. Every log that a signaled run can leave (152 of them) is also left by some run that was only killed, or not disturbed at all. So no check that reads the log can depend on whether a graceful shutdown happened, or finished. This held for all four policies below.

## Races

*Observed* on the prototype unless marked. "Boundary test" is [`stop_boundaries_test.go`](../../../research/gracefulshutdown/candidate/stop_boundaries_test.go.txt): two calls, stopped at each of the runtime's own 32 boundaries, then killed at each later one, then run again. The provider side counts the calls.

| Race | Result |
| --- | --- |
| Shutdown and admission | 32 of 32 stops finish with each call made once. At most one call was admitted after the stop |
| Durable intent and transmission | Killed after A and before `Execute`: unresolved, though never sent. This is the price of recording first, and is the same without a drain |
| Completion and cancellation | Whichever the runner receives first counts. A stored answer stands. A cancelled call is unknown |
| Validation and persistence | They are one commit. Killed before it: unresolved. After it: the next run delivers the result |
| End of the grace and arrival of the answer | 40 trials 1 ms apart around the end of a 300 ms grace. Each ended either stored or unresolved, with one booking |
| Repeated signals | The second ends the process at once |
| Restart after an interruption at each boundary | 111 stop-and-kill cases: 57 completed, 54 left one call unresolved. No call was repeated, no email followed an unresolved booking, and Replay accepted every store |
| Adapter ignores cancellation or never returns | The process ends about 5 s after the grace. Unresolved |

**The same 32 stops by cancelling the context,** as `host` does today: 26 completed, 4 failed because a call was recorded as `not_called`, and 2 were left unresolved with a call that was never sent. The two unresolved cases and the failures come from cancelling between the start of admission and the call.

**If the application does not exit after `Run`.** An abandoned adapter still runs in the process, and could still send. The runtime already keeps the store lock until it returns, so no new owner can release or settle the effect in the meantime. A drain does not change that. *From the code and its documentation; not tested here.*

## Runtime-managed or adapter-managed

Each policy was explored in the model. All four keep every safety invariant.

| | Cancel at once (today) | Adapter outlives the cancellation | Gate from the public API | Runtime-managed |
| --- | --- | --- | --- | --- |
| Finishes calls in flight | No | Up to 5 s | Up to the grace | Up to the grace |
| Can cut off a call after it is reserved | Yes | Yes | No | No |
| Can give a call a context that is already over | Yes | No | No | No |
| A kill during the drain loses answers that have arrived | Yes | Yes | Yes | No |
| Needs work in each adapter | No | Yes, against its contract | No | No |
| Needs work in each application | No | No | Yes | No |

The row on lost answers was also observed with three runs, one slow call and SIGKILL. The gate and the adapter-managed version left two bookings unresolved, and the runtime-managed version only the slow one. The model takes local steps to be instantaneous. In a real process, an answer that arrived a moment before the kill can still be lost, as at any other time.

## Proposed API

```go
// In runtime.
type RunOptions struct {
	// ...
	// Stop, when closed, ends scheduling. Calls already admitted keep their
	// context, and each result is stored as it arrives. Run returns
	// ErrStopped when the last of them has ended.
	Stop <-chan struct{}
}

var ErrStopped error

// In host.
type App struct {
	// ...
	// Drain bounds how long Main lets calls in flight finish after the first
	// SIGINT or SIGTERM.
	Drain time.Duration
}
```

- **`ErrStopped`, not `nil`.** Today `nil` means that no supported work remains. A stopped run can have work left, and a caller that loops until `nil` must be able to tell.
- **A channel, not a second context.** A context would suggest that ending it cancels something.
- **Exit status.** `host` exits 130 after a drain, as it does after an interrupt today.
- **A finished drain does not mean that every call is settled.** `RunReport` already lists what is unknown.

## Compatibility

| Area | Effect |
| --- | --- |
| Program identity, canonical encoding, protocol, store formats, Replay | None |
| Older releases | Can open a store that a drained process left, if they could open it before |
| Public API | One field on `RunOptions`, one on `host.App`, one error. Code with keyed literals is unaffected. `TestPublicTypeSurface` needs a reviewed update |
| Default behavior | None if `Stop` is nil and `Drain` is zero. With a drain by default, a signal takes longer to end the process, up to the call limit |
| Deployment | The store stays locked while it drains, so a replacement gets `ErrLocked` for longer |
| Call deadlines (PR 130) | The candidate applies unchanged to `87999429`, and the four deadline cases of the first report pass with it |
| Keyed retries (Phase 5C) | A send still ends within its call limit, which the retry window relies on. *Reasoned, not tested* |

## Limits

- The model is bounded, with integer time and no more than two effects. It is evidence for these bounds, not a proof.
- The model was written by the author of the candidate, so its view of the runtime can share the author's mistakes. The boundary test uses the real runtime and reduces that risk. No independent review has been done.
- The boundary test covers adapter calls in one ordinary store. Compositions, controlled receipt reads and the older external-call path use the same loop, and were not tested with a stop.
- On the candidate: the ordinary `host`, `runtime` and `internal/executor` tests pass, apart from the intended API-surface change. The `host` integration tests pass, and its signal, kill and boundary tests pass under the race detector. The full integration and race suites were not run.

## Decisions for the maintainer

| Question | Recommendation |
| --- | --- |
| D-1. Build it? | Yes, after the announcement-critical work. Severity P2, small |
| D-2. On by default in `host.App`? | Yes, bounded by each call's `ExternalTimeout`. A kill during the drain costs nothing that cancelling would have kept. The alternative, off by default, changes nothing until an application asks |
| D-3. Independent review before the merge? | Yes, one round. It changes the run loop |

## Reproduce

```sh
go test -count=1 -v ./research/shutdownmodel     # about two seconds

cd /path/to/alan && git checkout 200ed33d
git apply /path/to/alan-research/research/gracefulshutdown/candidate/drain.diff
cp /path/to/alan-research/research/gracefulshutdown/candidate/stop_boundaries_test.go.txt host/stop_boundaries_test.go
go test -count=1 -tags integration -run TestStopAtEveryBoundary -v ./host
```

The signal tests run as described in [the first report](02-graceful-shutdown.md#reproduce).

Disposition: COMPLETE for the research. Implementation is AWAITING_AUTHORIZATION.
