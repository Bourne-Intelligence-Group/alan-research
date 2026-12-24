# Graceful shutdown while a call is in flight

Status: research result with executable witnesses. Part 2 of the external-consumer investigation of 2026-12-23. Research and design only: `alan`, its specification and the original seatbooker program are unchanged. The experiment is [`research/gracefulshutdown`](../../../research/gracefulshutdown).

Versions tested: `alan` v0.4.0, `main` at `200ed33d`, and PR 130 (call deadlines, not merged) at `87999429`.

## Result

1. **The trial's report is correct, on all three versions.** SIGTERM during an HTTP call cancels the request, and the run is left unresolved, although the provider may have done the work. ALAN is honest here. It gives up a result that it could usually have had by waiting.
2. **A drain period fixes most of it without weakening a guarantee.** On the first signal, admit no new call, let the calls in flight finish under the time limit they already have, and store each result as it arrives. It needs no new store format, no replay change and no protocol change.
3. **Cancelling early has a second cost that the trial did not see.** A stop that lands while a call is being admitted can leave a call that was *never sent* unresolved for good, or can turn it into a failed booking. With a drain, neither happened in 600 trials.
4. **A drain does not remove uncertainty.** SIGKILL, a crash, and a call that outlives the grace still leave an unknown outcome. Those need reconciliation or a keyed retry.

**Recommendation:** add a stop signal to `RunOptions` and make `host.App` drain by default. The change is small. A candidate of about 50 lines passes the same tests and is kept as [a diff, not applied](../../../research/gracefulshutdown/candidate/drain.diff).

## Four different things

| Event | What it is | What it proves about the remote effect |
| --- | --- | --- |
| Host shutdown | A process was asked to stop | Nothing |
| Local transport cancellation | The client stopped listening | Nothing |
| Remote cancellation | The provider was asked to stop, and answered | Only what the answer says |
| Confirmed completion | The provider's answer was received and passed the adapter's checks | What the provider reported, if it is truthful |

Today, `host` turns the first event into the second at once.

**Minimal counterexample to "cancelled means not done".** Two providers get the same request, and the process gets SIGTERM in both cases. One provider ignores the disconnect and books. The other honors it and does not. The store holds the same evidence in both: one reserved attempt, no result. No rule that reads only the store can tell them apart, so any rule that turns a cancellation into a known outcome is wrong for one of them (`TestDuringCall`).

## What happens today

*Observed* on v0.4.0 and `main`, with the original seatbooker sources and `host.App.Main`. PR 130 behaves the same when the wait has no deadline. "Later" is the state after one more ordinary run.

| When the signal arrives | Provider | Later |
| --- | --- | --- |
| Before the call is reserved | Not contacted | Sent once, succeeds |
| During the call, provider ignores the disconnect | Booked | **Unresolved** |
| During the call, provider honors the disconnect | Not booked | **Unresolved** |
| Booked, answer not yet received | Booked | **Unresolved** |
| Answer received, not yet stored | Booked | Stored during shutdown, succeeds |

No run ever sent a second booking or an email for an unresolved booking, and Replay accepted every store.

*From the code.* `Store.run` already has two contexts, one for scheduling and one for admitted calls, so that a run that ends on a budget lets its calls finish. Both derive from the caller's context, and `host.App.Main` cancels that on the first signal. After that, a call has 5 seconds to return before it is abandoned. `ExternalTimeout` (2 seconds by default) bounds every call in any case.

### The test program and the documentation

The trial said that `host/testdata/hostapp` fabricates a result when its context ends. It does return a validated result at that point, but only with `HOSTAPP_FINISH_ON_CANCEL=1`, and its comment says that this stands in for a call that completes during shutdown. Without the variable it reports unknown, and a separate test covers that.

The criticism still holds. The documentation row "SIGTERM, and the adapter reports a result" describes something that an ordinary HTTP adapter cannot do, because it is also told to honor its context.

### Stopping while a call is being admitted

600 runs per row, stopped 0 to 6 ms after `Prepare` returned, with a provider that takes 2 ms. The numbers depend on the machine and the spacing. That the outcomes occur does not.

| Version | Stop by | Never sent, unresolved for good | Never sent, booking failed | Sent, unresolved | Succeeded later |
| --- | --- | --- | --- | --- | --- |
| v0.4.0 | cancelling the context | 48 | 13 | 201 | 338 |
| `main` | cancelling the context | 58 | 14 | 222 | 306 |
| v0.4.0 | drain | 0 | 0 | 0 | 600 |
| `main` | drain | 0 | 0 | 0 | 600 |

- **Never sent, unresolved.** The attempt was stored, and the context ended before the adapter was called. The next run cannot know that nothing was sent. *Inferred from the code:* the process that stopped did know, and stored nothing about it.
- **Never sent, booking failed.** `effects.Func` found its context already ended and reported `not_called`. That is true, but it is a final result. The program takes its failure branch, so a routine deployment becomes a failed booking.

Both are honest and safe. Severity P2: a bounded loss of progress, with no wrong claim. A drain avoids them on shutdown. They remain possible when an application cancels the context of `Run` itself.

## What a drain changes

On the first signal the program admits no new call and leaves the calls in flight alone. When the grace ends, it cancels them, as today. A second signal ends the process at once, as today.

*Observed.* The first version is built from the public API of v0.4.0 only ([`overlay/drain.go.txt`](../../../research/gracefulshutdown/overlay/drain.go.txt)). The candidate is the runtime change, tested on `main`.

| Scenario | Later, with a drain |
| --- | --- |
| Signal before the call is reserved | Succeeds. The public-API version sends it in the next run. The candidate may still send it, and then waits for it |
| Signal during the call, either provider | Result stored, succeeds |
| Signal after remote completion, before the answer | Result stored, succeeds |
| Signal after the answer, before it is stored | Result stored, succeeds |
| Grace of 300 ms, provider takes 2 s | Process ends after 300 ms. Unresolved, and the provider still books |
| Grace ends, adapter ignores the cancellation | Process ends 5 s later. Unresolved |
| SIGKILL during the drain | Unresolved, as today. Not sent again |
| Second SIGTERM during the drain | The same |
| SIGKILL during the drain, one answer already in, one call still running | Public-API version: both unresolved. Candidate: only the running call |

The last row is why this belongs in the runtime. Once `Run` has left its loop, it waits for *all* calls before it stores *any* result. A drain must store each answer as it arrives, or one slow call puts the others at risk. An application cannot arrange that from outside.

### Safety, replay, durability, protocol

- **At most one send.** Unchanged. A drain admits nothing new and sends nothing again.
- **No invented result.** Unchanged. A result still comes only from the adapter and passes the same checks. When the grace ends, the outcome is unknown.
- **Lateness.** A call still ends within its `ExternalTimeout`, counted from its start, so no call lives longer than it may today. The designs for [call deadlines](../phase5b/03-call-deadlines-design.md) and [keyed retries](../phase5c/02-production-design.md) depend on that bound, and it does not move.
- **Replay, formats, `alan-protocol`.** No change. Nothing new is stored. A shutdown leaves no record, and should not: it says nothing about an effect.
- **Store lock.** Held until the drain ends. A replacement process gets `ErrLocked` for that time, so a deployment must stop the old process before it starts the new one, or retry.
- **The manuscript.** No claim changes. This moves the moment of a cancellation that the model already allows at any time.

### With call deadlines (PR 130)

*Observed* at `87999429`, with a deadline on the booking:

| Case | Later |
| --- | --- |
| Today's host, the deadline passes while the process is down | The run continues on its timeout branch. The booking stays unknown |
| Drain, answer before the deadline | Succeeds |
| Drain, answer in time, next run after the deadline | Succeeds |
| Drain, answer after the deadline | Timeout branch. The late answer is kept |

**Correction, 2026-12-24 (RI-20261224-1).** As first committed, the experiment never applied the deadline when it also drained through the public API, so the recorded command failed on the last row and the two other drain rows passed without testing a deadline. Only the candidate had shown those rows. The setup now applies the deadline first, and the test checks that the store has a call-deadline format. All four rows hold at `87999429`, with the public-API drain and with the candidate, and at PR 130's later head `c7abb11a` with the public-API drain.

The two complement each other. A deadline stops a run from waiting for ever, and a drain gives it the real answer more often. PR 130 does not change the shutdown behavior.

## Who owns what

| Owner | Responsibility |
| --- | --- |
| Runtime | Stop admitting calls when asked. Keep admitted calls alive until their own limit or the caller's cancellation. Store each result as it arrives. Never read a cancellation as an outcome |
| `host` | Turn signals into "stop", then "cancel". Choose the grace. Let a second signal end the process |
| Effect adapter | Honor the context. Report a known failure only with proof. Ask the provider to cancel only through an API that answers, and report that answer |
| Application, operator | Set `ExternalTimeout` and the platform's stop timeout so that they fit. Reconcile what stays unknown |

ALAN should not offer "cancel the remote effect" as a shutdown step. A cancellation request is another external effect, with its own unknown outcome. A program that needs one should declare it as an effect.

## Proposal

1. **`RunOptions.Stop <-chan struct{}`.** When it closes, `Run` commits no further step and admits no further call. It stores each result as it arrives and returns `ErrStopped` when the last call has ended. Cancelling the context means what it means today.
2. **`host.App.Drain time.Duration`**, a cap on the drain. Proposed meaning: zero drains until each call's own `ExternalTimeout`, a positive value caps that, and a negative value cancels at once, as today. The candidate implements the cap only. There, zero still means cancel at once.
3. **Documentation.** Replace the interrupt table in `docs/host.md`, and say how to fit the times together.

**Choosing the times.** The process ends within the grace, plus up to 5 seconds if an adapter ignores its context, plus the time to store results (bounded at 5 seconds). [Docker](https://docs.docker.com/reference/cli/docker/container/stop/) sends SIGKILL 10 seconds after SIGTERM by default on Linux, and [Kubernetes](https://kubernetes.io/docs/concepts/workloads/pods/pod-termination/) does so after 30 seconds by default. Model calls often take longer than that, so an application that makes them should raise the platform's limit. If SIGKILL comes first, the calls still running are unresolved, which is what they would have been without a drain.

### Alternatives

| Alternative | Why not |
| --- | --- |
| Document it only | Every HTTP adapter keeps losing results on each deployment |
| Let the adapter ignore its context | Works today for up to 5 seconds (tested: 0.5 s succeeds, 7 s is lost). It contradicts the adapter contract, and each author must know it |
| The public-API gate in each application | Works today, on v0.4.0. It puts a side condition into `Prepare`, which must be pure, and it loses finished answers when SIGKILL follows |
| Off by default | Safest for compatibility. But the loss is silent, and the people who need the option are the ones who do not know about it |
| Return the reserved call to "unsent" on cancellation | Fixes the admission window for every cancellation, but withdraws a committed reservation. That is a change to the effect rules and needs its own decision |

For comparison, [Temporal's workers](https://docs.temporal.io/encyclopedia/workers/worker-shutdown) work the same way: activities may finish within a configurable stop timeout, and their context is cancelled when it expires. This was read in the documentation, not tested.

## Priority and size

| Item | Severity | Priority | Size |
| --- | --- | --- | --- |
| `RunOptions.Stop` and `host.App.Drain` | P2 | High. Every deployment with a call in flight is affected | Small: about 50 lines, plus tests and documentation. One intended addition to the public API |
| Admission window under plain cancellation | P2 | Low once the drain exists | Medium. Touches the effect rules |

The candidate passes `alan`'s ordinary tests for `host`, `internal/executor` and `runtime`, and the `host` integration tests, except `TestPublicTypeSurface`, which fails because the public API grew, as intended. The race detector, the full integration suite and an independent review were not run on it.

## Limits

- One machine, Linux, a local HTTP provider and a single-host store. The signal tests use separate processes. The 600-trial sweep runs in one process and cancels the context directly, which is what the signal handler does.
- The sweep shows that the outcomes occur. It does not measure how often they occur in production.
- Several of the timing tests rest on sleeps. A very slow machine could fail them without a defect.
- Whether a provider told the truth is outside this study.

## Reproduce

```sh
cd research/gracefulshutdown
go test -count=1 -v .                                            # alan v0.4.0, about a minute
ALAN=/path/to/alan go test -count=1 -v .                         # a checkout, such as main
ALAN=/path/to/pr130 ALAN_TIMED=1 go test -count=1 -v .           # with author.AwaitWithin
ALAN=/path/to/patched ALAN_NATIVE_DRAIN=1 go test -count=1 -v .  # main 200ed33d + candidate/drain.diff
```

The module is separate, so this repository's `./...` and CI do not run it. `testdata/seatbooker` holds the original sources and tests byte for byte (without the trial's notes), with `.orig` added to each name so that no tool builds or changes it. `TestFixtureIsUnchanged` checks its hashes. The program's own seven tests also pass on `main`.

Disposition: COMPLETE. Building the proposal needs the maintainer's approval.
