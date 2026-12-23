# Phase 5C production design: automatic retries under a provider's key

Status: **proposal for the maintainer's review** (design I153). Nothing here is built. This document assigns no format number, semantics string or registry entry. Names are the design's and may change. Base: `alan` `bf36d52`, `alan-research` `12218587`, the Phase 5C [paper](00-paper.md) and [decision record](01-decision.md).

**What the maintainer decided (2026-12-23 13:35 UTC).** A design for opt-in retries per provider, for review, with no code. Everything that is not opted in keeps the rule that ALAN never resends.

**Scope.** Sending one adapter call again, by itself, under the same provider key, in the `alan` runtime: options, records, dispatch, answers, release, wait deadlines, Replay, formats.

**Out of scope.** Code, format numbers, a protocol extension, the manuscript paragraph (still held), calls without a provider key, and retries across agent generations or stores.

**How this was checked.** By reading `alan` at the base commit (paths are in `internal/executor` unless they say otherwise), and by extending the Phase 5C model once, for wait deadlines (§10). The rest of the design is not modeled. §10 says what is argued only.

## 1. The design in brief

1. **Opt-in per capability, when the store is created.** The host declares how long the provider keeps a key, how long a request may be on its way, which account the key belongs to, and how many sends are allowed.
2. **A call whose answer was lost is sent again** with the same key and the same bytes, after a pause, while the window counted from the first send is open.
3. **The answer decides less than it does today.** After a resend, "refused" and "in progress" say nothing about the earlier send, so they are kept as evidence and settle nothing.
4. **If no answer settles the call, it stays unknown**, and a person releases it, exactly as today.
5. **Programs do not change.** An agent that awaits a call gets its result later instead of never.
6. **Replay checks that every resend was allowed.** It cannot check that the provider, the network and the clock behaved as declared.
7. **It needs a new store format**, and adapters that say what kind of answer they got.

## 2. Declaring it

### 2.1 The host

```go
runtime.Provision{
	Keyed: map[string]runtime.Keyed{
		"payments": {Window: 23 * time.Hour, Lifetime: 5 * time.Minute, Scope: "stripe:acct_1", Sends: 5, Pause: 10 * time.Second},
	},
}
```

| Field | Meaning | `Create` refuses |
| --- | --- | --- |
| `Window` | How long the provider keeps a key, minus a margin for the clock | Zero, or not greater than `Lifetime` |
| `Lifetime` | The longest time from the store's clock reading to the arrival of the request, a paused host included | Zero |
| `Scope` | The account, region and mode that the key belongs to | Empty |
| `Sends` | Most sends of one call, the first included | Less than 2 or more than 32 |
| `Pause` | Least time before the second send. It doubles for each later one | Zero |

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
| `refused` | *This request* was not executed | `401`, `429`, a `409` for a request in progress, a connection that was never made |
| *(empty)* | No answer, or one that the adapter cannot place | A timeout, a `502` from a proxy |

- **When in doubt, empty.** An empty class settles nothing, whatever the disposition says. An existing adapter that reports `http_rejected` without a class can therefore not settle a keyed call wrongly.
- **Outside keyed capabilities the field is dropped** before anything is retained, so the records of existing formats keep their bytes.

**It must not repeat a request below ALAN's sight (A7).** Go's client does so for a request that carries an `Idempotency-Key` header, on a kept-alive connection (paper §3). The design adds a public helper that makes one HTTP request on a fresh transport without a rewindable body. `adapters/internal/httpguard` already does this for the built-in adapters and is not public.

**Built-in adapters** are not declared keyed by this design. Whether the model APIs offer a usable key was not checked.

## 3. What the store retains

New tables, each covered by the admission log:

| Table | Content | Log record |
| --- | --- | --- |
| `keyed_capabilities` | The declaration of §2.1. Written by `Create`, never changed | Bound by the `store` record, as routes are |
| `call_sends` | Call, number from 1, clock reading, owner epoch | `send`, one for each row |
| `call_answers` | Call, send number, class, disposition and the bounded response evidence of an answer that did not settle the call | `answer` |

- **Key, bytes and digest are not repeated in each send.** They are in the call's single `adapter_attempts` row, and every send uses that row. A send with other bytes cannot be expressed. The same holds for the scope, which the declaration fixes.
- **`adapter_attempts` and `dispatch_gates` keep one row per call**, written with the first send as today.
- **The settling result** stays in `adapter_results`, with two more fields: the class and the send that it answers.

## 4. Sending

### 4.1 The first send

`reserveAdapterAttempt` reads the clock and adds the row for send 1 in the transaction that reserves the attempt and records the gate. The reading is taken *before* the commit, so the window starts too early rather than too late.

### 4.2 A resend

Today `prepareAdapterWork` stops at a retained, allowed attempt. For a keyed call it goes on to a new transaction, which **commits a new `call_sends` row before anything leaves (K1)** if all of this holds inside it:

| Condition | Rule |
| --- | --- |
| No result, release or terminal state: the run is open, its subject is current and not retired | K7 |
| The run's wait for this call has not timed out, or the run waits for it again (§6) | K7 |
| *reading + Lifetime < first reading + Window* | K4 |
| Fewer than `Sends` rows, and the pause since the latest one is over | Limits only |
| No other send of this call is running in this process. An abandoned one does not count | Limits only |
| The latest answer is not a stored error or a key mismatch (§5.2) | Avoids useless sends |

The adapter's scope is compared just before. `Prepare` is **not** called again: `Execute` receives the retained request (K3), so a newer adapter or binary cannot change it.

**After the commit, before the call**, two checks apply to every keyed send:

- **`admitDispatch`**, as for every call. A cancelled or retired run stops there.
- **The clock again.** If `Lifetime` has passed since the reading, or the clock is now below it, the call is not made. The send stays recorded, and it counts. This covers a host that slept between the commit and the call. Otherwise the call's timeout is the smaller of `ExternalTimeout` and what is left of `Lifetime`.

These help to keep A3 true, but cannot ensure it: bytes that have left the host may still be delayed.

### 4.3 The runner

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
| `stored_error` | Kept | Kept | K6 |
| empty, with a disposition | Kept | Kept | K6 |
| empty, `unknown` | Nothing is recorded, as today | Same | |

- **A first refusal settles, and the program decides.** A `429` on the only send means that nothing happened. The program gets it as a known result and may ask again, which is a new call with a new key. ALAN does not retry it by itself.
- **Counting sends in the same transaction matters.** The answer to send 1 may be recorded just after send 2 was. It must then not settle. SQLite's single writer orders the two.
- **The adapter does not know which send it serves**, so the runtime makes this decision and not the adapter.

### 5.2 When resending stops

After a settlement or release, when the window closes, when `Sends` is used up, after a `stored_error`, because the provider would only repeat it, and after a refusal that the adapter marks as a key mismatch, because it means that the assumptions are already broken. In the last four cases the call stays unknown.

### 5.3 A second answer to a settled call

With one send, a second, different answer is a conflict (`commitReceiptConflict`). With several, **two different "applied" answers are normal**: both sends were answered, and only the request IDs differ. Today's code would report a conflict, promote the store's format and return an error.

So for a keyed call every later answer goes to `call_answers`. Only one that contradicts the settled outcome, "applied" against "not applied", is reported as an error, because an assumption of the declaration is then false. The first settlement stands in both cases.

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
| After an answer that does not settle | The answer is evidence. Resending goes on |
| After the settling result, before its settlement | Settled at the next run, never resent |
| After a release | Never resent |

**A restored backup** is not covered. A store that is rolled back may send under a key that it has already used. The provider then either deduplicates it or reports a mismatch, as long as it still has the key.

## 8. Replay

Replay reads no clock and sends nothing.

| Check | Rule |
| --- | --- |
| Every allowed attempt of a keyed capability has sends 1 to n without a gap, in log order, and send 1 is in the commit of its gate. No other call has any | K1 |
| Key, bytes and scope come from the attempt and the declaration, whose digests are checked as today | K2, K3, K9 |
| Each later reading satisfies the window, against the declaration in this store. There are at most `Sends` | K4 |
| A settling result names a retained send and a class that settles. `refused` only if one send precedes it in the log | K5, K6 |
| No send follows the result or the release in the log | K7 |
| No send lies between a timeout and the next wait for the same call | K7 |
| The release's epoch is greater than that of the latest send, and its basis has the right count | K8 |
| Send epochs never decrease and never exceed the run's | K8 |

Pauses are not checked, because they are not a safety rule. **What Replay cannot see:** a last send that left without a record, a reading that was wrong, or a provider that broke its promise.

## 9. Formats, compatibility, and the rule itself

- **New numbers are needed.** An older reader of a release store would accept a refusal as an outcome and would judge a release by the first gate.
- **Which line.** The release line (146 to 149), because it retains gates, has operator release and has a log. If this is built after the wait deadlines, one line of four numbers can carry both, with the timer tables empty in a store that does not use them. Built before, it needs four numbers now and four more later. No number is assigned here.
- **Chosen by `Provision.Keyed`.** A store without it is created exactly as now. A keyed store always permits operator release, because release is the only way out when the window closes.
- **Refused with `ErrVersion`:** composition, and so agents with sub-agents, reconciliation, peer settlement, protocol and upgrade stores, `WithoutAdmissionLog` and `WithoutListSegments`. No migration in either direction.
- **`alan-protocol` 0.1 forbids this.** INV-4 says that each call is dispatched at most once over the life of the store. A keyed store is therefore outside the protocol profile. A protocol extension would be a separate decision.
- **Public API, additive:** `Provision.Keyed`, `Candidate.Answer`, `KeyScope`, the two-function form of `Func`, the HTTP helper, one field in `ReleaseBasis`, and sends in the inspection snapshot.
- **`status`** prints, for example, `payments charge: sent 3 times, no answer that settles it; next send 14:05 UTC, window closes 2026-12-24 13:00 UTC`. The words "never sent again" stay for every other call.

**The standing rule in `alan`'s CLAUDE.md** would change from "Never automatically re-send an ordinary effect whose outcome is unknown" to:

> Never automatically re-send an effect whose outcome is unknown, unless its capability was declared `Keyed` when the store was created. A keyed call is re-sent only with its retained bytes and key, inside its declared window, and after a second send a refusal never settles it.

The same exception goes into the README, the technical guide, the comment on `effects.Adapter`, and the pages that say "never sent again": `first-agent`, `getting-started`, `tool-loop`, `host`, `long-lived-agents`, `testing` and `mcp`.

## 10. How the rules were checked

**Extension of the model** ([`waits_test.go`](../../../research/keyedretry/waits_test.go)): the run's wait can time out once, at any moment, and be taken up again, and the run can ask for the same thing again as a new call after it has read a result. Objective, fixed before running: find a violation or explore the four bounds of the paper. Limits: one extension, 10 minutes.

| Rule set | States | Bounds with a violation |
| --- | ---: | ---: |
| **The design** | 1,679,480 | **0 of 4** |
| Resend after a timeout | 1,679,480 | 4: resent after the program moved on |
| A refused resend lifts the fence | 3,193,732 | 4: applied again, and the program does not know |
| Any refusal settles | 2,283,985 | 4: invented outcome |

The log check accepted all 560 logs of the design in one bound and rejected 228 forgeries that hide the second wait. It reaches the cases that matter: resending after a second wait, settling while timed out, and asking again after a resend failed for good. The rows of the paper were run again with the extended model and are unchanged. To reproduce: `KEYEDRETRY_FULL=1 go test -v -run Waits ./research/keyedretry` (about 25 s).

"Resend after a timeout" is a rule that follows from what the program was told. The model shows that the rule is kept, not that breaking it would apply anything twice.

**Argued, not modeled:**

- **Pauses, `Sends`, the stop after a stored error, and the second look at the clock** only remove schedules that the model already allows, or treat a send that never left as one that did. The model includes a send that is recorded and lost.
- **The reading is taken before the commit.** `Lifetime` has to include the commit itself. A3 is worded from the commit in the paper, so in this design it reads "arrives within L of its *reading*". The proof of Theorem 5C.1 uses only the reading's real time.
- **Several calls** are independent because each has its own key. That needs the provider to keep keys apart, and says nothing about the order in which their effects happen.
- **The transactions of §4 and §5** were read against the code. They are not executable yet.

The author of the design also wrote the model. There has been no independent review.

## 11. Limits

- **The guarantee is only as good as the declaration.** A clock set back while the host is down can cause a duplicate that nothing detects (paper §7).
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
- The due time in `NextDeadline`, the runner's choice and the transaction agree in every state of §4.2.
- `alantest` moves its clock to the next send, so an author can test a lost answer in milliseconds.

The full check list of the repository applies, including `-race`.

## 13. Decisions for the maintainer

**Q1. Should this be built, with the new wording of the standing rule in §9?**
- *(a) Yes, after the upgrades and the wait deadlines (recommended).* All three change dispatch, Replay and the registries, and one new line of formats then covers retries and deadlines together.
- *(b) Yes, before the wait deadlines.* Sooner, for four more format numbers and a second round of changes to the same code.
- *(c) Not now.* The design stays on file and the rule stays as it is.

**Q2. What comes with it for adapter authors?**
- *(a) The HTTP helper and the two-function form of `Func` (recommended).* Without them each author has to know about Go's silent repeat, and a mistake there breaks the guarantee.
- *(b) Only the interface.* Less public API.

## 14. Disposition

**COMPLETE** for the design requested on 2026-12-23. **AWAITING_AUTHORIZATION** for code, format numbers, the change to the standing rule, a protocol extension and the manuscript paragraph.
