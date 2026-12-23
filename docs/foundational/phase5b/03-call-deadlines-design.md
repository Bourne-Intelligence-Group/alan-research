# Phase 5B production design: deadlines on model and tool calls (stage 2)

Status: **approved by the maintainer on 2026-12-23, 13:35 UTC, to be built after the upgrade work has merged** (design I150). Decisions are in §12. Built for `alan` as formats 170 to 173 and `alan/1n/v1` (build I154). This document assigns no format number, semantics string or registry entry; names are the design's and may change. Base: `alan` `651b7b6`, `alan-research` `a40dc914`, the Phase 5B [paper](00-paper.md), and the [stage 1 design](02-production-design.md), which is built (formats 162 to 165).

**What the maintainer decided (2026-12-23 13:10 UTC).** A design for timeouts on calls to models and tools. No runtime code until it has been reviewed. The review is recorded in §12.

**Scope.** `AwaitWithin` in the `alan` runtime: rules R7 to R9 of the paper, and what they change in dispatch, results, operator release, Replay and `ToolLoop`. How a waiting deadline behaves when a running agent is upgraded.

**Out of scope.** Code, format numbers, a protocol extension, the manuscript paragraph (still held), deadlines on sub-agents and on `AwaitTerminal` or `AwaitLifecycle`, and sending an unknown call again.

**How this was checked.** By reading `alan` at the base commit (paths are in `internal/executor` unless they say otherwise), and by a bounded model with a separately written replay (§9).

## 1. The design in brief

1. **`AwaitWithin` waits for a call's result for at most a given time.** It is the stage 1 timed wait on an adapter call: same retained deadline, same firing, same cutoff.
2. **A timeout says one of two things.** Either the call was never sent and never will be, or it was sent and may have happened or may still happen. The program is told which (§2.2).
3. **An unsent call is withdrawn** in the commit that records the timeout. No later owner can send it (§4.1).
4. **A sent call is left alone.** The timeout does not cancel it, does not settle it and records no outcome. A late result is kept, and the program can wait for the same call again (§4.2).
5. **The same request cannot be sent twice by accident.** After a timeout on a sent call, a byte-identical request from the same run is refused until the run has read the first call's result (§4.4).
6. **An agent no longer needs an operator to get past a lost call.** Today a call whose result was lost in a crash keeps its run waiting until someone releases it. With a deadline, the run goes on by itself, and still says honestly that it does not know what happened.
7. **It needs a new store format**, used only by programs that contain `AwaitWithin` (§7).

## 2. For authors

### 2.1 The step

```go
// AwaitWithin waits for the result of request. If none is admitted before d
// has passed, it runs onTimeout instead of onResult.
func AwaitWithin(effect, request string, d Expr, bindings map[string]string, onResult, onTimeout []Step) Step

// Sent names a variable that an AwaitWithin sets in onTimeout: whether the
// call had been sent.
func (s Step) Sent(variable string) Step
```

```go
author.Request("call", "search", map[string]author.Expr{"query": author.Var("query")}, nil),
author.AwaitWithin("search", "call", author.For(2*time.Minute),
    map[string]string{"text": "found", schema.ResultValid: "ok"},
    []author.Step{ /* use the result */ },
    []author.Step{ /* go on without it */ },
).Sent("was_sent"),
```

- **The deadline starts when the run reaches the wait**, as in stage 1. Time in the queue, time with no process running and the call itself all count.
- **Durations, bounds and bindings** follow stage 1: milliseconds, 0 to 3,650 days, `For` for a constant, result bindings only in `onResult`.
- **Only adapter calls.** An invocation of a sub-agent runs in a composition store, which has no timed form (§10).

### 2.2 What the timeout branch knows

| `Sent` | Meaning | What a program can do |
| --- | --- | --- |
| `false` | The call was not sent and never will be | Request it again, or do without |
| `true` | It was sent, or was about to be. It may have happened, or may still happen. Nobody knows yet | Wait again, do without, ask a person, or check by another call |

**Waiting again is allowed.** A second `Await` or `AwaitWithin` on the same request takes the result if it has arrived since. For a withdrawn call, it gets a known result at once: `valid` is false and the disposition is `withdrawn`.

**What a plain `Await` does is unchanged.** It has no deadline. A program that reads the timeout and then uses `Await` on a lost call waits without limit, as today.

### 2.3 Asking again

After a timeout with `Sent` true, a request with the same effect and the same input gets the known result `unresolved_duplicate` and is not sent. That is the disposition the runtime already uses for a repeat of a released call.

- **It lifts when the run reads the first call's result.** Then the program knows what happened, and repeating is an ordinary decision, as it is today.
- **A different request is not a repeat.** Only the bytes are compared. A program that wants a second model answer adds a field, such as an attempt number, and both calls may then run and be paid for. The runtime cannot tell a harmless repeat from a harmful one, so this has to be the author's explicit step.

## 3. What the store retains

On top of stage 1's waits, firings and readings:

| New | Content | Why |
| --- | --- | --- |
| `sent` in the firing's payload | Whether the awaited call has an allowed dispatch gate | The program branches on it, and Replay recomputes it from log order |
| Withdrawal row | The call, and the wait whose firing withdrew it, with its own log record | Marks a call that must never be dispatched. An attempt row cannot serve, because it needs a prepared request |
| Withdrawal observation | An adapter observation with `valid=false`, disposition `withdrawn` and typed defaults, with a derived ID | The call has a known outcome, so a later wait for it ends |
| Reading on a dispatch gate | The clock at the gate, only when the run is in an unfired timed wait for that call. The gate's log record covers it | Shows that the call was not sent after its deadline |

`withdrawn` joins the dispositions that only the runtime may produce (`runtimeDisposition`). An adapter that returns it is recorded as `protocol_invalid`, as for the others.

## 4. Running

### 4.1 Firing and withdrawing (R7, R8)

`fire` gets one more step for a wait on a call, in the same transaction:

| The call at that moment | `sent` | Effect of the timeout |
| --- | --- | --- |
| No attempt yet, authorized or not | false | Withdrawn: the row, the log record and the observation, directly after the firing |
| Attempt refused (grant, source or duplicate) | false | None. Its known refusal follows as today |
| Allowed gate, no result yet | true | None |
| Already withdrawn, or its result already read by an earlier wait | as it was | None |

A pending result decides the wait, so a firing never meets one.

### 4.2 The call in flight

- **The timeout does not cancel it.** Cancelling cannot undo a request that left the machine, and it would throw away a result that may arrive a moment later. `RunOptions.ExternalTimeout` stays the operator's bound on how long a call may run, and it keeps its slot of `MaxInFlight` until then.
- **The two limits are independent.** `ExternalTimeout` is 2 seconds unless set, which is short for a model. When it ends a call first, the outcome is unknown at that moment, but the run still waits until its deadline, because the abandoned call may yet return a result (`recordAbandonedResult`).
- **While the call runs, the agent goes on.** `Run` already wakes at the next deadline during a call (stage 1), so the firing and the steps after it do not wait for the call to end.

### 4.3 The cutoff (R5)

Three commits can meet a due deadline. Each checks it inside its own transaction.

1. **Dispatch.** `reserveAdapterAttempt` is the point of no return. If the run is in an undecided timed wait for this call and the clock is at or past the deadline, it fires and withdraws instead of reserving. It also refuses a call that has been withdrawn since it was prepared, because an input admitted in between can cause the firing.
2. **Result.** `insertObservation` already fires a due wait first. What has to change is the step before it. Today a result is recorded in one transaction and admitted in the next. If the process dies between the two and restarts after the deadline, a result that was recorded in time would lose to the timeout. In these stores, **recording a result and admitting its observation are one commit**. That includes refusals and the late result of an abandoned call.
3. **Operator release.** See §4.5.

### 4.4 The fence (R9)

`fencedDuplicate` refuses a repeat of a released call. In these stores the rule covers both cases:

> A request is refused if the run, when it committed the request, had been told that a byte-identical earlier call was sent and timed out, or was released, and had not read a result of that call.

- **It depends only on the run's own history**: the firing or release it consumed, and whether it consumed a result, all before the request's sequence. So it does not depend on when a result happens to arrive, and Replay recomputes it.
- **A result that has arrived but is unread does not lift it.** Otherwise the repeat could be sent by a program that still believes the outcome is unknown.
- **A release does not lift it.** After a release no result of that call is ever read, so for released calls the fence is permanent, as now.
- **R9 in the paper is stricter:** there the fence never lifts. Part 4 of Theorem 5B.1 then reads: *after a timeout on a dispatched call, no byte-identical request that the same run commits before reading that call's result is dispatched.* The argument is the same, since such a request is refused at its gate.

**What it does not cover**, as with the release fence: requests that differ in any byte, two identical requests that were both committed before either timed out (`TestStage2ParallelRepeat`), and another generation of the run.

### 4.5 Operator release

A deadline makes a release unnecessary in most cases, but not all: a plain `Await` can still wait forever.

- **Before the deadline**, a release works as today and decides the wait. It needs an owner later than the one that sent the call.
- **When the wait has fired or is due**, the release is refused with the reason `timed_out`, and nothing is written. Otherwise the run would consume the timeout, and the release would be left behind, which Replay treats as corrupt.
- **After the timeout**, a release is possible again once the run waits for the same call again.

### 4.6 Crashes

| The process dies | After reopening |
| --- | --- |
| Before the dispatch gate | The call is sent if the deadline is ahead. Otherwise it is withdrawn |
| After the gate, before a result is recorded | Never sent again. The run waits until the deadline, then continues with `Sent` true |
| After the result's commit | The result decides the wait if it was admitted in time |
| After the firing, before the run consumes it | The firing is retained with the withdrawal, if any. The timeout stands |

### 4.7 Safe retries, a separate question

This design never sends a call twice. Sending the *same* call again with the *same* provider key can be sound under conditions, which Phase 5C studies ([PR 136](https://github.com/Bourne-Intelligence-Group/alan-research/pull/136), under review). Phase 5C did not model wait deadlines, so the two have not been checked together.

If they are combined, a resend is a further attempt of the same call and not a new request. It has to meet these conditions:

- **From this design:** no resend after the wait has timed out unless the run is waiting for the call again, and a deadline check at every resend.
- **From Phase 5C:**
  - A resend has its own window, counted from the first send. The wait's deadline does not replace it (K4).
  - A refusal of a resend says nothing about the earlier sends. It neither settles the call nor lifts the fence (K5).
  - A release is judged by the owner of the latest send, and not of the first gate (K8).
  - Every send has its own retained record, not only a reading (K1).

A run told `Sent` true would still have been told the truth.

## 5. `ToolLoop`

`ToolLoop` is where most authors would meet this. Today an unknown tool or model outcome stops the loop until an operator releases it. Three options, each off by default:

| Option | On a timeout |
| --- | --- |
| `Tool.Timeout` | The turn's result row has the disposition `timed_out` (sent, outcome unknown) or `withdrawn` (not sent), and the model decides what to do next. If it proposes the same call again after `timed_out`, the fence refuses it and the row says `unresolved_duplicate` |
| `ToolLoopOptions.ModelTimeout` and `ModelAttempts` | The loop asks again, up to `ModelAttempts` times, then fails. The model's input gets an integer field `attempt`, so the second request is not a repeat. Both calls may be paid for |
| `Tool.ApprovalTimeout` | The call is not made, and the row says `approval_timed_out`. This is a stage 1 `ReceiveWithin` and needs nothing else from this design |

- **A late tool result is not shown to the model.** It is retained and appears in inspection.
- **A tool's text about a timeout must not say that the call failed.** The row's disposition tells the model that the action may have happened, and `docs/tool-loop.md` has to say the same to authors.
- **With sub-agent tools**, timeouts are refused at compile time, because such a loop needs a composition store.

## 6. Replay

Replay reads no clock. Added to the stage 1 checks:

| Check | Rule |
| --- | --- |
| A firing's `sent` is true exactly when the call's allowed gate precedes it in the log | R7 |
| A firing is directly followed by a withdrawal exactly when the call had no attempt and was not already withdrawn | R8 |
| No gate or attempt exists for a withdrawn call | R8 |
| A gate has a reading exactly when the run was in an unfired timed wait for that call, and the reading is below the deadline | R5 |
| An attempt is refused as a duplicate exactly when the rule of §4.4 says so | R9 |
| A result and its observation are adjacent, and so is a refusal | §4.3 |
| A release was admitted to an undecided wait, with a reading below the deadline if the wait is timed | §4.5 |

The limits of stage 1's Replay stand: it cannot show that a reading was right.

## 7. Formats and compatibility

- **New numbers are needed.** Formats 162 to 165 cannot be reused: they have no dispatch gates in the log and no release tables, and an older reader would send a withdrawn call.
- **Which line.** The timed forms of the release line, 146 to 149. Only the release and peer settlement lines retain when a call was sent, and the fence and release rules above are already there. That is four numbers, to be assigned when the build starts. The upgrade work is reserving numbers at the same time, so the next free one has to be read from both registries then.
- **Chosen by the program.** `Create` picks the new line when a provisioned program contains `AwaitWithin`. Stores with only stage 1 waits stay on 162 to 165. Such a store also accepts an operator's release, even if `Provision.UnknownRelease` was not set. A release is always a deliberate act, so nothing happens by itself.
- **`UnknownRelease` with timers.** Stage 1 refuses that combination. The new line allows it for any timed program.
- **Refused with `ErrVersion`:** composition, reconciliation, peer settlement and protocol stores, `WithoutAdmissionLog` and `WithoutListSegments`.
- **No migration** into or out of the new numbers.
- **New semantics string** for programs with `AwaitWithin`, so older readers refuse them. Other programs keep their bytes and identities.
- **alan-protocol** version 0.1 has no notion of time. This stays outside its profile, as stage 1 is.

**For whoever runs the host.** `status` prints `waiting for tool search until …`, and for a run that has moved on, lists the calls that timed out with an unknown outcome. `NextDeadline` includes these waits. `BlockedRuns` does not report a run that waits with a deadline.

**Cost.** One withdrawal row and record per unsent timeout, one reading per dispatch under a deadline, and a fence check at each dispatch that looks at the run's timed-out calls. One transaction fewer per result. Not measured.

## 8. Upgrading an agent while a deadline is open

Upgrades are being built now, from the [Phase 5A design](../phase5a/04-production-design.md). That design re-executes the new program over the run's recorded past. Stage 1 asked it to refuse any run that has used a timed wait until there is a rule. **Upgrades should keep refusing such runs for now.** This section proposes the rule. It is not proved and not in any model.

**Proposed rule D4 (timed waits).** A timed wait is an event in the one recorded order of rule D2, and the new program must reach it at the same place in that order: for the same request or the same port, with the same duration in milliseconds.

- **An open wait** keeps its deadline. The upgrade writes no new deadline and takes no new reading. A new program that waits there without a deadline, or with another duration, is refused.
- **A wait that ended with a result** must also match. With a shorter duration, the new program might have timed out, and its past would not be one it could have produced.
- **A firing** is matched like any observation, `sent` included. Its identity holds the position at which the *old* program reached the wait, so the new program's receive is evaluated at the recorded position. That is what rule D1 does for requests.
- **A `Token`** also depends on a position. It has to be evaluated at the recorded one, so each token step has to be an event too, or the upgrade is refused.

**What needs no rule.** Gates, withdrawals, releases and readings belong to the run and not to a program version, and an upgrade does not touch them. A call in flight stays in flight. The fence compares bytes within the run, so it also refuses the new program's repeat of a call that timed out under the old one.

**What the guarantee has to add.** A firing depends on elapsed time, and a new program may take longer to reach a wait. The weaker guarantee (R°) compares the two versions under the same responses, so firings would have to count as responses. An upgrade then promises nothing about *whether* a later wait times out. That has to be stated as a further assumption beside H3.

**Changing a deadline by upgrading** is not possible under D4. A person who wants to end a long wait has to cancel or retry the run.

## 9. How the rules were checked

[`stage2.go`](../../../research/durabletimers/stage2.go) is a new model for this design. It does not import the executor. Every request in a program is for the same external action, which is the worst case for the fence. The model covers waiting again, asking again at any point, dispatch while the run sleeps, operator release, one crash with downtime, a clock that jumps, and the world applying a call at any time after it was sent.

**Objective and limits, fixed before running:** find a violation of any invariant, or explore every program of up to 4 instructions, in at most 5 minutes per run. That took 5 seconds, so the design alone was also run once at 5 instructions.

**The design:** no violation in 479 programs of up to 5 instructions (1,437 scenarios, 9,628,066 states). The separately written replay accepted all 3,755,554 logs and rejected every forgery tried, about 28.7 million.

**Each rule is needed.** 73 programs of up to 4 instructions, 219 scenarios for each row:

| Changed rule | Scenarios with this violation | Shortest case |
| --- | --- | --- |
| The dispatch ignores the deadline | 177 | A call is sent after its deadline |
| No withdrawal | 177 | The run is told "not sent", then the call is sent and applied |
| The dispatch ignores a withdrawal | 177 | The same, through a call that was already prepared |
| The timeout settles a sent call | 210 | The store says it did not happen, and it did |
| No fence | 51 | Applied twice, while the run did not know about the first |
| The fence lifts when a result arrives | 39 | The same: the result is there, but the run has not read it |
| The fence lifts on a release | 51 | The same, after a release |
| The fence never lifts | 9 | A repeat is refused although the run knows the outcome |
| A result takes two commits | 177 | A result recorded in time loses to the timeout |
| A release ignores the timeout | 177 | The release is left behind |

To reproduce, from `research/durabletimers`: `go test -run Stage2 -v .` (about 5 s) and `DURTIMER_STAGE2_MAXLEN=5 go test -run Stage2Family -v .` (about 15 s).

**What this does not show.**

- It is bounded: one run, one crash, three calls, straight-line programs, one duration. It is evidence and not a proof.
- The fence and the invariant it protects use the same notion of "the run does not know". The model shows that the fence, checked at dispatch, prevents every double application of that kind. It does not show that this is the right notion.
- The same author wrote the design, the model and the replay. There has been no independent review.
- `ToolLoop`, upgrades (§8) and resending (§4.7) are not modeled.

## 10. Limits

- A timeout never says that a call failed. Programs that treat it so are wrong, and the runtime cannot detect that.
- The fence sees bytes. A model that rephrases a tool call gets it sent, as after a release today.
- Asking a model again with a new attempt number may cost twice.
- Agents with sub-agents cannot use deadlines, because composition stores have no timed form.
- A deadline limits one wait. There is still no deadline for a whole task.
- A timer fires at the first run after its deadline, and time is the host's clock (stage 1).

## 11. Testing, if it is built

Each check of §6 needs a store edited to break it, with its digests recomputed. Each row of §4.6 needs a killed process. Beyond that:

- An input admitted between a call's preparation and its reservation fires the wait, and the call is not sent.
- A result recorded by an abandoned call, before and after the deadline.
- A real adapter whose server applies the request and never answers: the run continues, and the server sees one request.
- `alantest` moves its clock to the next deadline and can hold a call open, so an author can test both timeout branches in milliseconds.
- `ToolLoop`: a tool that times out, the model repeating it, a model call that times out and succeeds on the second attempt.

The full check list of the repository applies, including `-race`, because a firing can now happen while the call it concerns is in flight.

## 12. Decisions

**Taken by the maintainer on 2026-12-23 at 13:35 UTC: Q1(a), Q2(a), Q3(a) and Q4(a), as recommended.** That authorizes runtime code and new store formats for this design, starting once the upgrade work has merged. The options are kept as they were put.

**Q1. When may the same request be sent again after a timeout?**
- *(a) After the run has read the first call's result (recommended).* The program then knows what happened.
- *(b) Never in that run.* As after a release. Simpler, but it blocks legitimate repeats.
- *(c) Also when the author marks an effect as harmless to repeat.* Convenient for model calls. It weakens the rule on one word from the author, and Phase 5C does not support it: that study covers only calls with a provider key. Without one, a late first copy can overwrite a later write, and a repeated model call is paid for twice.

**Q2. What does `ToolLoop` get?**
- *(a) All three options of §5 (recommended).* Most agents use `ToolLoop`, and without them they gain nothing.
- *(b) Only the author step now.*

**Q3. Which stores?**
- *(a) The timed release line, four numbers (recommended).* Operator release is then always available in these stores.
- *(b) Eight numbers,* so that a store can have deadlines and still refuse releases.

**Q4. When is it built?**
- *(a) After the upgrade work has merged (recommended).* Both change dispatch, Replay and the format registries.
- *(b) At the same time,* with conflicts to resolve.
- *(c) Not now.*

## 13. Disposition

**COMPLETE** for the design requested on 2026-12-23. The build is approved and waits for the upgrade work to merge. **AWAITING_AUTHORIZATION** for rule D4 in the upgrade design, a protocol extension and the manuscript paragraph.
