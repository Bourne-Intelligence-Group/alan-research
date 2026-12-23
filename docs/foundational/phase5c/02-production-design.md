# Phase 5C production design: automatic retries under a provider's key

Status: **approved with conditions by the maintainer on 2026-12-23, 13:57 UTC** (design I153, revision I155). §14 lists the conditions and where each is met. Nothing here is built. This document assigns no format number, semantics string or registry entry. Names are the design's and may change. Base: `alan` `bf36d52`, `alan-research` `12218587`, the Phase 5C [paper](00-paper.md) and [decision record](01-decision.md).

**What the maintainer decided (2026-12-23 13:35 UTC).** A design for opt-in retries per provider, for review, with no code. Everything that is not opted in keeps the rule that ALAN never resends. The ruling of 13:57 UTC is in §13 and §14.

**Scope.** Sending one adapter call again, by itself, under the same provider key, in the `alan` runtime: options, records, dispatch, answers, release, wait deadlines, Replay, formats.

**Out of scope.** Code, format numbers, a protocol extension, the manuscript paragraph (still held), calls without a provider key, and retries across agent generations or stores.

**How this was checked.** By reading `alan` at the base commit (paths are in `internal/executor` unless they say otherwise), and by extending the Phase 5C model for wait deadlines, the clock mark and the stop rules (§10). The rest of the design is not modeled. §10 says what is argued only.

## 1. The design in brief

1. **Opt-in per capability, when the store is created.** The host declares how long the provider keeps a key, how long a request may be on its way, which account the key belongs to, and how many sends are allowed.
2. **A call whose answer was lost is sent again** with the same key and the same bytes, after a pause, while the window counted from the first send is open.
3. **The answer decides less than it does today.** After a resend, "refused" and "in progress" say nothing about the earlier send, so they are kept as evidence and settle nothing.
4. **If no answer settles the call, it stays unknown**, and a person releases it, exactly as today.
5. **Programs do not change.** An agent that awaits a call gets its result later instead of never.
6. **Replay checks that every resend was allowed.** It cannot check that the provider, the network and the clock behaved as declared.
7. **The guarantee is conditional.** The effect happens at most once *if* the declared provider, network, adapter and clock assumptions hold. This is not exactly-once execution, and no text about the feature may say so.
8. **It needs a new store format**, and adapters that say what kind of answer they got.

## 2. Declaring it

### 2.1 The host

```go
runtime.Provision{
	Keyed: map[string]runtime.Keyed{
		"payments": {Window: 23 * time.Hour, Lifetime: 5 * time.Minute, Scope: "stripe:acct_1", Sends: 5, Pause: 10 * time.Second, Contract: contract},
	},
}
```

| Field | Meaning | `Create` refuses |
| --- | --- | --- |
| `Window` | How long the provider keeps a key, minus a margin for the clock | Zero, not greater than `Lifetime`, or greater than the retention in `Contract` |
| `Lifetime` | The longest time from the store's clock reading to the arrival of the request, a paused host included | Zero |
| `Scope` | The account, region and mode that the key belongs to | Empty |
| `Sends` | Most sends of one call, the first included | Less than 2 or more than 32 |
| `Pause` | Least time before the second send. It doubles for each later one | Zero |
| `Contract` | What the provider promises about its keys, with the evidence (§2.3) | Missing or incomplete |

Durations are whole milliseconds, up to 3,650 days (§4.4). `Create` refuses anything else.

- **No field has a default.** Retention differs between providers by a factor of thousands (paper §2), so a default would be wrong for someone.
- **The declaration is retained and never changes**, as `PeerRoutes` are now. A new configuration cannot widen the window of a call that was already sent (paper §8).
- **It belongs to the store and not to the program**, because it describes a deployment: an account, a network and a clock. The author's `Effect` stays as it is.
- **The declaration is a promise that ALAN cannot check.** If it is wrong, the effect can happen twice. The documentation has to say this first, before it says how to turn the feature on.

### 2.2 The adapter

A capability can be declared `Keyed` only with an adapter that does three more things.

**It names its scope.** `KeyScope() string`, built from its own configuration. The store compares it with the declared scope before every send, the first included, and does not send if they differ (K9). It is the adapter's word, like everything an adapter says.

**It sends the retained bytes.** `Prepared.Wire` must not be empty, and `Execute` sends exactly that, with `Request.Key` as the provider's key. `effects.Func` cannot do this, because it retains no wire bytes and builds its request inside the function. So it needs a second form with two functions: one builds the bytes, the other sends given bytes.

**It says what kind of answer it got**, in a new field `Candidate.Answer`:

| `Answer` | Meaning | Example |
| --- | --- | --- |
| `applied` | The effect happened under this key | `200`. Also a `200` whose body does not fit the output schema |
| `failed` | It was executed under this key, did not happen and never will | `402 card_declined`, if the provider stores it under the key |
| `stored_error` | The provider will repeat this answer and does not say what happened | Stripe's `500` |
| `refused` | *This request* was not executed | `401`, `429`, a connection that was never made |
| `in_progress` | The provider is still working on a request with this key | Stripe's `409` |
| `key_mismatch` | The provider holds this key for a request with other content | Stripe's idempotency error, a `422` as the IETF draft suggests |
| *(empty)* | No answer, or one that the adapter cannot place | A timeout, a `502` from a proxy |

- **When in doubt, empty.** An empty class settles nothing, whatever the disposition says. An existing adapter that reports `http_rejected` without a class can therefore not settle a keyed call wrongly.
- **The class must fit the disposition.** `validated` goes only with `applied`. `applied` also allows a disposition for a body that could not be used, such as `schema_invalid`. `failed` and `refused` need a disposition that is neither `validated` nor `unknown`. Any other combination of a settling class is treated as empty, so a program can never read `valid=true` for a call that was settled as not applied.
- **Outside keyed capabilities `Answer` and `EffectID` are dropped** before anything is retained. All new fields in retained structures are left out of the encoding when empty. So the records of existing formats keep their bytes, and an older reader accepts them.

**It sends nothing after its context has ended.** The store counts on that when it allows the next send (§4.2).

**It names the effect, if the provider does**, in `Candidate.EffectID`: the charge, the message, the order. The ID is checked like the other response IDs: UTF-8, at most 512 bytes. Two "applied" answers with different IDs show that the effect happened twice (§5.3).

**It must not repeat a request below ALAN's sight (A7).** Go's client does so for a request that carries an `Idempotency-Key` header, on a kept-alive connection (paper §3). The design adds a public helper that makes one HTTP request on a fresh transport without a rewindable body. `adapters/internal/httpguard` already does this for the built-in adapters and is not public.

**Built-in adapters** are not declared keyed by this design. Whether the model APIs offer a usable key was not checked.

### 2.3 Evidence about the provider

No keyed capability can be created on someone's memory of how a provider works. `Contract` has to state, for one named provider and API version:

| Point | Needed for |
| --- | --- |
| How long a key is kept, and from when it counts | K4, A2 |
| What a key is scoped to | K9 |
| What a repeat gets while the first request still runs, and that it is not executed | K5, A6 |
| What a repeat with other content gets | `key_mismatch` |
| Which answers are stored and repeated, and which of them leave the outcome open | K6, A5 |
| That recording the key and applying the effect are one step | A1 |

Each point carries one of three kinds of evidence:

- **`documented`**: the provider's own page, with its address, the date it was read and the quoted sentence.
- **`tested`**: the report of a test against the provider's own test environment, with its date and digest. The build ships the test kit that writes it. A test can show how a mismatch is answered. It cannot show that a key is never lost.
- **`accepted`**: nobody could find evidence. A named person accepts the risk in writing. Allowed only for the last two points, because providers rarely state them: none of the pages read for the paper says that the key and the effect are one step.

**Rules.**

- **`Create` refuses** a contract with a missing point, a point without its evidence, or `accepted` where it is not allowed. It also refuses a `Window` above the stated retention.
- **The contract is retained** with the declaration and bound by the log. `status` shows the provider, the oldest date and every `accepted` point.
- **ALAN checks that the evidence is there, not that it is true.** Pages change. The dates are there so that a person can see how old the evidence is.
- **Tests need no provider.** Only `alantest` can create a store with a fixture contract, through a context that applications cannot build, as it does for the test clock. Such a store also refuses to send to anything but a loopback address, and `status` says what it is. A public option would not be enough: a local proxy on `127.0.0.1` would turn it into a way around the evidence.
- **ALAN ships no contract and no default for any provider.** The table in the paper's §2 is a survey, and not evidence for a deployment.

## 3. What the store retains

New tables, each covered by the admission log:

| Table | Content | Log record |
| --- | --- | --- |
| `keyed_capabilities` | The declaration of §2.1. Written by `Create`, never changed | Bound by the `store` record, as routes are |
| `call_sends` | Call, number from 1, clock reading, clock era (§4.3), owner epoch | `send`, one for each row |
| `call_answers` | Call, send number, class, disposition, effect ID, clock reading and the bounded response evidence of an answer that did not settle the call | `answer` |
| `clock_regressions` | Era that ended, its mark, the lower reading, owner epoch | `clock` |
| `clock_mark` | One row: the current era and the highest reading retained in it | None. See §8 |
| `answer_contradictions` | Call, the answer, the settlement that it contradicts and the kind of contradiction (§5.3) | `contradiction` |

- **Key, bytes and digest are not repeated in each send.** They are in the call's single `adapter_attempts` row, and every send uses that row. A send with other bytes cannot be expressed. The same holds for the scope, which the declaration fixes.
- **`adapter_attempts` and `dispatch_gates` keep one row per call**, written with the first send as today.
- **The settling result** stays in `adapter_results`, with more fields: the class, the send that it answers, the effect ID and the clock reading. Today a result has no log record of its own, and the record of its observation does not cover these fields. So a keyed store adds a **`result` record over the whole row**, in the result's own commit. That gives it a place in the log that Replay can compare with the sends.
- **The result and its observation are one commit**, as in the wait-deadline design (its §4.3), whose store line this one extends.
- **One reading for each commit.** The gate of a first send under a wait deadline has a reading too. It is the same one as that of send 1.
- **Nothing here is ever deleted or overwritten**, except that `clock_mark` moves. The volume is bounded: at most one answer for each send, at most 32 sends, and the response limit that the call already has.

## 4. Sending

### 4.1 The first send

`reserveAdapterAttempt` reads the clock and adds the row for send 1 in the transaction that reserves the attempt and records the gate. The reading is taken *before* the commit, so the window starts too early rather than too late.

### 4.2 A resend

Today `prepareAdapterWork` stops at a retained, allowed attempt. For a keyed call it goes on to a new transaction, which **commits a new `call_sends` row before anything leaves (K1)** if all of this holds inside it:

| Condition | Rule |
| --- | --- |
| No result, release or terminal state: the run is open, and its subject is current, not retired and at the revision of the request (`dispatchSourceReason`) | K7 |
| The run's wait for this call has not timed out, or the run waits for it again (§6) | K7 |
| *reading + Lifetime < first reading + Window*, computed as in §4.4 | K4 |
| The clock has not been seen to run backwards since the first send (§4.3) | K10 |
| No answer to any send of the call was a stored error or a key mismatch | K11 |
| No earlier `Execute` of this call is still running in this process, **an abandoned one included** | A3. An abandoned call can still send, for as long as it runs |
| Fewer than `Sends` rows, and the pause since the latest one is over | Limits only |

**If the transaction refuses, it still commits a clock regression** that its reading showed (§4.3). It must not roll back what it has seen.

The adapter's scope is compared just before. `Prepare` is **not** called again: `Execute` receives the retained request (K3), so a newer adapter or binary cannot change it.

**After the commit, before the call**, two checks apply to every keyed send:

- **`admitDispatch`**, as for every call. A cancelled or retired run stops there.
- **The clock again, in a transaction of its own.** The call is not made if `Lifetime` has passed since the send's reading, if the new reading is below *the mark*, or if the store is no longer in the send's era. The check must not look only at the send's own reading: another call may have seen the clock go back in between, and after a long pause the clock can be past this send's reading again. The send stays recorded, and it counts. This covers a host that slept between the commit and the call. Otherwise the call's timeout is the smaller of `ExternalTimeout` and what is left of `Lifetime`.

These help to keep A3 true, but cannot ensure it: bytes that have left the host may still be delayed, and the host can still sleep between this check and the call. Go's timers may stand still while a machine is suspended, so the timeout does not cover that. `Lifetime` has to. A resend also takes the owner's hold and the late-answer path that a first send has (`hold` and `late`), because the release rule depends on them.

### 4.3 The clock mark (K10)

**K10.** *A resend is allowed only if no clock regression has been observed since the call's first send.*

- **The mark.** The store retains the highest reading it has taken. It takes one at the start of every `Run`, in every commit of a send or an answer, in the check before a call, and wherever a wait deadline already reads the clock.
- **Readings are taken inside a transaction**, under the store's lock, so that their order is the order of the log.
- **A regression** is any reading below the mark. There is no tolerance, because the size of the visible step says nothing about the real one.
- **What happens then.** The store commits the regression, whatever else that transaction refuses, with its log record before any record that carries the lower reading. It starts a new *era* with the lower reading as its mark. Every call that was first sent in an earlier era is never sent again. It can still settle by a late answer, or be released.
- **Waiting is not enough.** The obvious rule, to refuse until the clock has passed the mark again, still allows a duplicate: the clock passes the mark, but more time has gone by than it shows. The model finds this (§10).
- **A first send is allowed in the new era.** It depends on no earlier reading, because its window starts with it. Without this, a clock that once jumped far ahead would block a store for ever.
- **Timers are not affected.** Wait deadlines keep using raw readings, as Phase 5B requires (R10). They only feed the mark.

**What no mark can see.** All of these can still cause a duplicate:

| Failure | Why it stays hidden |
| --- | --- |
| The clock is set back while nothing reads it, and the next reading is at or above the mark | The time that really passed hides the step |
| The clock runs slowly, or stands still for a while, as in a paused virtual machine whose clock is not corrected | Readings never fall |
| The clock was ahead at the first send and is corrected later, hidden in the same way | The window starts too late in real time |
| The store is rolled back to an old copy | The mark goes back with it |
| The provider's clock or its deletion of keys is wrong | The store never sees it |

A margin in `Window` helps against the second and third as long as the error is smaller than the margin (paper §6, corollary). Nothing in the store helps against the first.

### 4.4 Arithmetic

All values are whole milliseconds in 64-bit signed integers. The functions are written out in [`arithmetic.go`](../../../research/keyedretry/arithmetic.go) and compared with exact integers at the limits and at 200,000 random points.

- **Limits first.** Declared durations are from 1 ms to 3,650 days. A reading outside the years 1970 to 9999 is refused: nothing is sent, and `Run` reports an error for it. For the mark, the era and any row that keeps it, such a reading counts as the nearest limit, and §4.3 applies to it like to any other. So a clock that jumps past the year 9999 and comes back is a regression. Within these limits no sum below can overflow.
- **The window is tested by subtraction:** *now ≥ first* and *now − first < Window − Lifetime*. `Create` has ensured that the right side is positive.
- **The pause before send n + 1** is `Pause` doubled n − 1 times. It is doubled in a loop that stops at `Window`, and never by a shift or a power.
- **A due time outside the window** is not a due time. The call is then reported as closed and `NextDeadline` leaves it out.
- **The time left for a call** is *Lifetime − (now − reading)*, and zero if the clock is below the reading. Zero means that the call is not made. The largest value fits a Go `Duration`.

### 4.5 The runner

- **`Run` tracks when a call is due**, instead of trying each call once (`attempted`). `retryEligibleWork` and the query for `NextDeadline` must use the same condition as the transaction in §4.2. If they drift apart, the runner spins on a call that it cannot send, or sleeps past one that it could.
- **A send that is not due does not keep `Run` busy.** If nothing else is left, `Run` returns, and `NextDeadline` includes the next send. The host runs again then, as for timers. ALAN still has no background process.
- **Each send counts against `MaxDispatch`** and holds a `MaxInFlight` slot only while it runs.
- **A call that cannot be resent never stops the others.** A missing adapter or another scope is not an error for a call that was already sent. It is reported and skipped.

## 5. Answers

### 5.1 What an answer settles

`recordAdapterResult` decides this in its own transaction, by class and by the number of retained sends.

| Class | One send so far | More than one send | Rule |
| --- | --- | --- | --- |
| `applied` | Settles | Settles | |
| `failed` | Settles | Settles | |
| `refused` | Settles as not applied. The program sees the disposition, as today | Kept in `call_answers` | K5 |
| `stored_error` | Kept. No further send | Kept. No further send | K6, K11 |
| `key_mismatch` | Kept. No further send | Kept. No further send | K11 |
| `in_progress` | Kept. It cannot answer an only send if A7 holds, so it never settles | Kept | K5, A7 |
| empty, with a disposition | Kept | Kept | K6 |
| empty, `unknown` | Nothing is recorded, as today | Same | |

**A classified answer is never lost on the way.** Today `accountAdapter`, `recordAbandonedResult` and `recordAdapterResult` drop a candidate with the disposition `unknown`, and `checkCandidateMetadata` and `checkAdapterResult` reject one with bad text, an ID that is too long or a response that is too big. For a keyed call the class is read first. A `key_mismatch` or `stored_error` is always retained, and parts that cannot be kept are dropped or cut, with a mark that says so. Otherwise a lost mismatch would be followed by another send.

- **A first refusal settles, and the program decides.** A `429` on the only send means that nothing happened. The program gets it as a known result and may ask again, which is a new call with a new key. ALAN does not retry it by itself.
- **Counting sends in the same transaction matters.** The answer to send 1 may be recorded just after send 2 was. It must then not settle. SQLite's single writer orders the two.
- **The adapter does not know which send it serves**, so the runtime makes this decision and not the adapter.

### 5.2 When resending stops

After a settlement or a release, when the window closes, when `Sends` is used up, after an observed clock regression, and by this rule:

**K11.** *No send is committed after an answer `stored_error` or `key_mismatch` to any send of the call has been retained.*

- **A stored error** would only be repeated by the provider.
- **A key mismatch** means that something the design relies on is already false: the bytes changed, the key was used elsewhere, or the store was rolled back. It is therefore its own class with its own retained answer, and not a kind of refusal. It settles nothing, even as the answer to the only send. The `Run` that retains it returns an error, `status` shows it for as long as the store exists, and a person has to look.
- **A send that was already committed** when the answer arrived may still leave. The log shows the order.

In all these cases except the first two, the call stays unknown until a late answer settles it or a person releases it.

### 5.3 A second answer to a settled call

With one send, a second, different answer is a conflict (`commitReceiptConflict`). With several, **two different "applied" answers are normal**: both sends were answered, and only the request IDs differ. Today's code would report a conflict, promote the store's format and return an error. So for a keyed call every later answer goes to `call_answers`, and the first settlement stands.

**An answer contradicts the settlement** in one of three ways:

| Settled as | Later answer | What it shows |
| --- | --- | --- |
| Applied | `failed` | The provider executed twice, or one of its answers is untrue |
| Not applied, by `failed` or by the refusal of an only send | `applied` | The program was told something false |
| Applied, with an effect ID | `applied`, with another effect ID | The effect happened twice |

Under K1 to K11 and A1 to A7 this cannot happen, and in the model it does not. **A contradiction is proof that an assumption of the declaration was false.** The opposite does not hold: most broken assumptions leave no contradiction.

- **Retained** in `answer_contradictions` in the same commit as the answer, with a log record. It is never deleted and never resolved by a later answer.
- **Reported** as an error of its own type by the `Run` that retains it. If the process dies before `Run` returns, nothing reports it a second time. The record, `status` and the snapshot are what a person can rely on. The error names the call and comes after the answer has been accounted for, and other runs go on.
- **Inspected** in the snapshot, which lists each contradiction with both answers, and in `status`, which prints it on every call: `payments charge: CONTRADICTION: settled as applied by send 1 (ch_1), send 3 answered applied (ch_2)`. `Replay` returns the list too, because a valid log can contain one.
- **The program is not told.** Its history has already used the first result, and changing it would break replay. Correcting the world is a person's task.
- **An answer after a release** is not a contradiction, because a release claims no outcome. It is kept and shown as evidence.
- **The capability is not switched off.** Other calls go on being resent under a declaration that is known to be false until the host stops running the store.

## 6. Release and wait deadlines

**Release.** `checkUnknownAwait` compares the run's epoch with the epoch of the **latest** send instead of the gate's (K8). `ReleaseBasis` gets the number of sends, and its `GateEpoch` becomes that of the latest send. A basis that was read before another send is then stale, as it should be. A result that arrives after the release is kept in `call_answers` and never consumed.

**A person can release while the window is open**, from an owner that has not resent the call itself. `Run` in the same process may resend first, and then the release is refused with `gate_owner_current`. The documentation should say to release with the command, while no run is active.

**Wait deadlines** ([Phase 5B stage 2](https://github.com/Bourne-Intelligence-Group/alan-research/pull/135), approved, not built). The two fit together under these rules:

- **A resend belongs to the call and not to the wait.** The two windows are independent.
- **After a timeout, no resend**, unless the run waits for the same call again. The program was told that the call was sent and that its outcome is unknown, and it moved on.
- **A send commit checks the wait's deadline** and fires it if it is due, like the first dispatch in that design.
- **The fence lifts only when the run has read a settled result.** A refused resend does not lift it. In the model, lifting it there leads to a second application that the program does not know about.
- **A call that has not been awaited yet** may be resent. Only a timeout stops it.

## 7. Crashes

| The process dies | After reopening |
| --- | --- |
| Before a send's commit | The send does not exist |
| After the commit, before the bytes leave | The send counts, although nothing left. A later refusal then settles nothing, which is the safe side |
| After the bytes leave, before an answer is recorded | The call is unknown and resent when it is due |
| After an answer that does not settle | The answer is evidence. Resending goes on, except after a stored error or a mismatch |
| At any point, and the clock is set back meanwhile | The next reading records a regression if it is below the mark. Otherwise nobody notices |
| Before the commit of the settling result and its observation | The answer is lost. The call is resent when it is due |
| After that commit | Settled, never resent |
| After a release | Never resent |

**A restored backup** is not covered. A store that is rolled back may send under a key that it has already used. The provider then either deduplicates it or reports a mismatch, as long as it still has the key.

## 8. Replay

Replay reads no clock and sends nothing. The rows below are about allowed attempts. An attempt that was refused before any send, by a grant, its source or the fence, has a `result` record but no send and no class, and is checked as today.

| Check | Rule |
| --- | --- |
| Every allowed attempt of a keyed capability has sends 1 to n without a gap, in log order, and send 1 is in the commit of its gate. No other call has any | K1 |
| Key, bytes and scope come from the attempt and the declaration, whose digests are checked as today | K2, K3, K9 |
| Each later reading satisfies the window, against the declaration in this store. There are at most `Sends` | K4 |
| Every result of a keyed call has its `result` record, over the whole row, next to that of its observation | §3 |
| A settling result names a retained send and a class that settles and fits its disposition. `refused` only if one send precedes it in the log | K5, K6 |
| No send follows the result or the release in the log | K7 |
| No send follows a retained `stored_error` or `key_mismatch` answer of the same call in the log | K11 |
| Within an era, readings never fall in log order. Each era ends with a regression record whose reading is below its mark. A resend is in the era of the call's first send | K10 |
| Every answer names a retained send. An answer that contradicts the settlement has its contradiction record, and no other answer has one | §5.3 |
| The declaration and its contract are complete, by the same function that `Create` uses | §2.3 |
| No send lies between a timeout and the next wait for the same call | K7 |
| The release's epoch is greater than that of the latest send, and its basis has the right count | K8 |
| Send epochs never decrease and never exceed the run's | K8 |

Pauses are not checked, because they are not a safety rule. `clock_mark` can only be checked to be at least as high as the readings in the log. A mark that was raised at the start of a `Run` and then edited goes unnoticed, and lowering it hides a regression. **What Replay cannot see:** a last send that left without a record, a reading that was wrong, or a provider that broke its promise.

## 9. Formats, compatibility, and the rule itself

- **New numbers are needed.** An older reader of a release store would accept a refusal as an outcome and would judge a release by the first gate.
- **Which line.** The release line (146 to 149), because it retains gates, has operator release and has a log. If this is built after the wait deadlines, one line of four numbers can carry both, with the timer tables empty in a store that does not use them. Built before, it needs four numbers now and four more later. No number is assigned here.
- **Chosen by `Provision.Keyed`.** A store without it is created exactly as now. A keyed store always permits operator release, because release is the only way out when the window closes.
- **Refused with `ErrVersion`:** composition, and so agents with sub-agents, reconciliation, peer settlement, protocol and upgrade stores, `WithoutAdmissionLog` and `WithoutListSegments`. No migration in either direction.
- **`alan-protocol` 0.1 forbids this.** INV-4 says that each call is dispatched at most once over the life of the store. A keyed store is therefore outside the protocol profile. A protocol extension would be a separate decision.
- **Public API, additive:** `Provision.Keyed`, `Candidate.Answer`, `KeyScope`, `Candidate.EffectID`, the contract types and the test kit, the two-function form of `Func`, the HTTP helper, one field in `ReleaseBasis`, two error types, and sends, answers, regressions and contradictions in the inspection snapshot.
- **`status`** prints, for example, `payments charge: sent 3 times, no answer that settles it; next send 14:05 UTC, window closes 2026-12-24 13:00 UTC`. The words "never sent again" stay for every other call.

**The standing rule in `alan`'s CLAUDE.md** changes with the build (approved) from "Never automatically re-send an ordinary effect whose outcome is unknown" to:

> Never automatically re-send an effect whose outcome is unknown, unless its capability was declared `Keyed` when the store was created. A keyed call is re-sent only with its retained bytes and key, inside its declared window, never after an observed clock regression, a stored error or a key mismatch, and after a second send a refusal never settles it.

The same exception goes into the README, the technical guide, the comment on `effects.Adapter`, and the pages that say "never sent again": `first-agent`, `getting-started`, `tool-loop`, `host`, `long-lived-agents`, `testing` and `mcp`.

## 10. How the rules were checked

The Phase 5C model was extended for wait deadlines ([`waits_test.go`](../../../research/keyedretry/waits_test.go)), for the maintainer's conditions ([`conditions_test.go`](../../../research/keyedretry/conditions_test.go)), and in the same file for the pause that the independent review found missing. Objective, fixed before each run: find a violation or explore the four bounds of the paper, in at most 10 minutes.

- **Waits.** The run's wait can time out once, at any moment, and be taken up again. The run can ask for the same thing again as a new call after it has read a result.
- **Clock.** The store keeps the mark and takes a reading when it opens, sends and records an answer. In one variant it sees every step back when it happens. That is the best that any mark could do.
- **Pauses.** A host can sleep between a send's commit and the call. The check before the call is then the only thing that keeps the send within its lifetime.
- **Stops and contradictions.** A stored error ends resending. An answer that contradicts the settlement counts as a violation.

| Rule set | World | States | Bounds with a violation |
| --- | --- | ---: | ---: |
| **K1 to K11, waits, contradictions** | A1 to A7 hold | 4,507,365 | **0 of 4** |
| Resend after a timeout | same | 1,679,480 | 4: resent after the program moved on |
| A refused resend lifts the fence | same | 3,193,732 | 4: applied again, and the program does not know |
| Any refusal settles | same | 2,283,985 | 4: invented outcome |
| K11 dropped | same | 358,542 | 4: resent after a stored error |
| **K10** | Clock steps, each step back seen | 6,289,531 | **0 of 4** |
| K10, but waiting for the mark | Clock steps, each step back seen | 5,780,342 | 4: applied twice |
| K10 | Clock steps, not always seen | 7,779,554 | 4: applied twice. This is §4.3's first hidden failure |
| **K10, K11, contradictions** | Host pauses | 1,031,986 | **0 of 4** |
| **K10, K11, contradictions** | Host pauses and clock steps, each step back seen | 11,017,465 | **0 of 4** |
| The check before the call looks only at the send's own reading | same | 9,803,496 | 4: applied twice |
| Contradictions counted | Key forgotten early (A2) | 595,432 | 4, contradictory answers among them |

The log check accepted every log of the revised rules and rejected 711 logs in which a send was moved behind the entry that ended resending, and 228 that hide a second wait. The rows of the paper were run again with the extended model and are unchanged. To reproduce: `KEYEDRETRY_FULL=1 go test -v ./research/keyedretry` (about 180 s). Wait deadlines and clock steps were not explored together, because the bounds become too large. The rows with clock steps have no waits.

"Resend after a timeout" and K11 are rules about what the store said or learned. The model shows that they are kept, not that breaking them would apply anything twice.

**Argued, not modeled:**

- **Pauses, `Sends` and the second look at the clock** only remove schedules that the model already allows, or treat a send that never left as one that did. The model includes a send that is recorded and lost.
- **The reading is taken before the commit.** `Lifetime` has to include the commit itself. A3 is worded from the commit in the paper, so in this design it reads "arrives within L of its *reading*". The proof of Theorem 5C.1 uses only the reading's real time.
- **Several calls** are independent because each has its own key. That needs the provider to keep keys apart, and says nothing about the order in which their effects happen. The clock mark is shared, and the model has one call.
- **A key mismatch** cannot occur in the model while the bytes stay the same. The log check for it was tested on a constructed log.
- **A pause between the check before a call and the call itself.** The model takes them as one step.
- **Effect IDs**, the fit of class and disposition, and an adapter that sends after its context has ended are not in the model.
- **The transactions of §4 and §5** were read against the code. They are not executable yet.

## 11. Limits

- **The guarantee is conditional** on the declared provider, network, adapter and clock assumptions. The clock mark catches some clock failures and misses those in §4.3.
- **Evidence ages.** A provider can change its keys after the contract was written. Nothing in the store notices.
- **A visible clock step ends resending for every open call**, even a step of one millisecond. On a host whose clock is often stepped back, retries will seldom help.
- **`Lifetime` cannot be measured.** Nobody can prove how late a request may arrive. A generous value costs only a shorter time for resending.
- **Business duplicates are out of reach.** A retry of the agent, or a second request by the program, has a new key.
- **A resend may cost money** where the provider charges for repeats. Budgets exist only in composition stores, which this excludes.
- **`Retry-After` is ignored.** The pause doubles, and nothing else.
- **A call whose sends were all refused**, with the first refusal arriving late, stays unknown although it could be known. This is rare and errs on the safe side.

## 12. Testing, if it is built

Each check of §8 needs a store edited to break it, with its digests recomputed, and each row of §7 a killed process. Beyond that:

- A test provider with a real key table that expires, that can apply and never answer, answer "in progress", store an error, and forget a key early. Counting its applications is the oracle, not the store.
- Send 1 is refused just before and just after send 2 is committed.
- Two "applied" answers with different request IDs: no conflict, no promotion.
- A changed adapter that would build other bytes: the provider sees the old ones.
- The clock moves past `Lifetime` between commit and call: nothing leaves.
- Release by the owner that resent (refused), by the next one (accepted), and with a basis from before the last send (stale).
- A keyed call that cannot be resent, *in front of* a healthy one, over two runs. Head-of-line blocking has been missed here before.
- A clock set back during a run and between runs, visibly and hidden. The visible one ends resending for old calls and not for new ones. The hidden one is a test that documents the duplicate.
- Another call records a regression between a send's commit and its call: nothing leaves.
- A refused resend whose reading shows a regression: the regression is retained.
- An abandoned call that is still running blocks a resend, and the next owner cannot open the store.
- A `key_mismatch` with invalid text, an oversized body, or the disposition `unknown` is retained and stops resending.
- Stores of every existing format read back byte for byte with the new fields in the code.
- A send edited in behind a stored error, a mismatch or a regression: `Replay` rejects each.
- Each kind of contradiction, across a crash and a reopen: retained, reported by the `Run` that retains it, shown by `status` every time, and other runs go on.
- Declarations and readings at both ends of their limits, and a clock that jumps past the year 9999 and back.
- `Create` with each point of the contract missing, and a fixture contract with a real address.
- The due time in `NextDeadline`, the runner's choice and the transaction agree in every state of §4.2.
- `alantest` moves its clock to the next send, so an author can test a lost answer in milliseconds.

The full check list of the repository applies, including `-race`.

## 13. Decisions

**Taken by the maintainer on 2026-12-23 at 13:57 UTC: Q1(a) and Q2(a), with conditions (§14).** The direction of the design and the exception to the standing rule are approved. The options are kept as they were put.

**Q1. Should this be built, with the new wording of the standing rule in §9?**
- *(a) Yes, after the upgrades and the wait deadlines (chosen).* All three change dispatch, Replay and the registries, and one new line of formats then covers retries and deadlines together.
- *(b) Yes, before the wait deadlines.* Sooner, for four more format numbers and a second round of changes to the same code.
- *(c) Not now.* The design stays on file and the rule stays as it is.

**Q2. What comes with it for adapter authors?**
- *(a) The HTTP helper and the two-function form of `Func` (chosen).* Without them each author has to know about Go's silent repeat, and a mistake there breaks the guarantee.
- *(b) Only the interface.* Less public API.

## 14. The maintainer's conditions

Before implementation:

| Condition | Where it is met |
| --- | --- |
| 1. A durable clock high-water mark that rejects observed regressions, and the remaining undetectable failures documented | §4.3, K10, §8 |
| 2. Provider-specific contract evidence before production provisioning | §2.3 |
| 3. Key mismatch as explicit, retained evidence | §2.2, §5.2 |
| 4. Replay rejects sends after stored errors or key mismatches | K11, §8 |
| 5. Overflow-safe backoff and deadline arithmetic | §4.4 |
| 6. Durable retention and inspection of contradictory settlement evidence | §5.3 |
| 7. Independent review of the revised design and model | [03-review.md](03-review.md) |

**Kept as ruled:** every scope exclusion, protocol stores, composition, retries across stores and generations, and guarantees for restored backups among them. No defaults for provider declarations. No claim of unconditional exactly-once execution. Format numbers go through both registries. The protocol extension and the manuscript paragraph need separate authorization.

## 15. Disposition

The build is authorized once the conditions in §14 are met and the upgrade and wait-deadline work has merged. **AWAITING_AUTHORIZATION** for a protocol extension and the manuscript paragraph.
