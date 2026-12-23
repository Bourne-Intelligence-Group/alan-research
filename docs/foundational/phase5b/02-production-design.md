# Phase 5B production design: sleeps and message deadlines (stage 1)

Status: **approved by the maintainer on 2026-12-22, 18:29 UTC, together with building it before the v0.5.0 tag** (design I144, build I146). Decisions are in §12. This document assigns no format number, semantics string or registry entry; names below are the design's and may change in the build. Base: `alan` `87127ade`, `alan-research` `d206eee7`, and the Phase 5B [paper](00-paper.md) and [decision record](01-decision.md).

**What the maintainer decided (2026-12-22 18:20 UTC).** D3 of the decision record: a production design for stage 1, `Sleep` and `ReceiveWithin`, with no code. D1: a deadline is a cutoff. A reply counts only if the store admits it before the deadline by its own clock.

**Scope.** Rules R1 to R6, R10 and R11 of the paper, in the `alan` runtime.

**Out of scope.** Deadlines on effects (`AwaitWithin`, rules R7 to R9), any implementation, the manuscript paragraph (still held), and a protocol extension.

**How this was checked.** By reading `alan` at the base commit; paths below are in `internal/executor` unless they say otherwise. Two points differ from the paper's rules as modeled. §10 argues why each keeps the theorem, and a bounded check of both found no violation.

## 1. The design in brief

1. **A timed wait is a `receive` with a duration.** The commit that brings the run to it retains one clock reading and an absolute deadline, in the same transaction (§3, §4).
2. **A timeout is an observation.** It has its own kind, `timer`, its own place in the admission log, and it is consumed like any other. The reducer never sees a clock (§3.3).
3. **One function enforces the cutoff.** Every observation, from every source, is inserted by `insertObservation`. Before it adds one for a waiting run, it reads the clock and, if the deadline has passed, adds the firing first, in the same transaction (§5.1).
4. **`Run` fires what is due** and reports the next deadline. No process has to stay up; something has to open the store after the deadline (§5.2, §7).
5. **A reply can name its question.** A receive can require fields of a message to match, so a late answer cannot end the next question's wait. The compiler requires this where it matters (§2.3).
6. **Replay needs no clock.** It checks every firing and every deciding reply against the retained readings (§6).
7. **It is a new store format, used only by programs that wait on time.** Every other new store keeps the format it gets today (§8).

## 2. For authors

### 2.1 Steps

```go
// Sleep waits until d has passed, by the store's clock.
func Sleep(d Expr) Step

// ReceiveWithin waits for one message or input on port. If none is admitted
// before d has passed, it runs onTimeout instead of onMessage.
func ReceiveWithin(port string, d Expr, bindings map[string]string, onMessage, onTimeout []Step) Step

// For is a fixed duration for Sleep and ReceiveWithin.
func For(d time.Duration) Expr
```

An approval with an escalation:

```go
author.Token("question"),
author.Send("ask", map[string]author.Expr{"question": author.Var("question"), "text": author.Var("text")}),
author.ReceiveWithin("answer", author.For(48*time.Hour),
    map[string]string{"approved": "approved"},
    []author.Step{ /* use the answer */ },
    []author.Step{ /* escalate */ },
).Matching(map[string]author.Expr{"question": author.Var("question")}),
```

- **Durations are integers in milliseconds.** An `Expr` lets a program sleep for a length it computed or a model proposed.
- **Bounds.** 0 to 3,650 days. The compiler checks literals, and rejects a fraction of a millisecond. A computed value out of range is a fault of the step that would reach the wait: the run stays open at that step and `Run` reports it, as for any reduction fault today.
- **Bindings exist only in `onMessage`.** The compiler's assignment check treats the wait as a branch, as it does `IfEqual`.
- **The deadline starts when the run reaches the wait.** In the example that is the commit of the `Send`, so time spent waiting for a delivery or a restart counts.
- **Each pass of a loop is a new wait** with its own deadline.

### 2.2 What the timeout branch means

No matching message was admitted before the deadline. It does not mean that nobody answered: a reply may be on its way, and one that arrives later is still admitted. It stays pending, and a later receive that matches it can consume it.

### 2.3 Which question a reply answers (R6)

Today a `Receive` matches the port, not the question, so a late answer to one question ends the wait for the next (`TestLateAnswerEndsTheNextQuestion`). A program that reads the wrong answer and waits again would also restart the deadline. So the match has to be part of the receive:

- `Step.Matching(map[string]Expr)`, on `Receive` and `ReceiveWithin`, names fields of the port's `Receive` record and the values they must have. A message with other values is not eligible. It stays pending, and the wait and its deadline are unaffected.
- `Token(name)` stores a text that differs for each step a run commits: the SHA-256 of the run's subject, generation and history position. A program sends it with a question and matches on it. It is an identifier, not a secret.

**The compiler requires `Matching` where a mix-up is possible:** if a port has a `ReceiveWithin` and is received on more than once (at two places, or inside `ForEach`), every receive on that port must use it. A port with a single timed receive needs nothing, with one exception the compiler cannot see: if the run may be retried, an input that names no generation goes to the current one, so an answer to the first generation's question can reach the second. Such a program should use `Matching` too.

What this leaves to the author is whether the peer returns the right token.

## 3. What the store retains

### 3.1 The wait

One row per timed wait, written once by the commit that reaches it:

| Field | Meaning |
| --- | --- |
| `subject`, `generation`, `sequence` | The wait's identity: the run and the history position that reached it (R3) |
| `reading` | The store's clock at that commit, milliseconds since the Unix epoch, UTC |
| `deadline` | `reading` plus the duration |

It is covered by a new admission-log record kind, `wait`, placed directly after the `commit` record.

**Nothing else needs to carry the identity.** A receive is one instruction, so the commit that ends the wait reached at position n is always the run's commit n+1. The reducer already gets that number and can tell which firing belongs to the wait without any state in the program's data.

### 3.2 Readings of admissions

The reading taken when an observation is admitted to a waiting run is retained with it, in a table keyed by the observation's ID. "Waiting" means that the run's latest commit reached a timed wait that has no firing yet. The observation's log record covers the reading. That changes what an `observation` record digests, so these formats use a new record tag, `alan/admission-record/v3`.

Admissions to runs that are not waiting on time retain no reading.

### 3.3 The firing

An ordinary row in `observations`:

| Field | Value |
| --- | --- |
| `Kind`, `Provenance` | `timer`, `runtime-timer` |
| `Source`, `SourceGeneration` | The run itself |
| `Operation` | The wait's identity |
| `Payload` | Empty |
| `ID` | Derived from the wait's identity, so a wait has at most one firing |

It has a reading (§3.2) and an `observation` log record, which gives it its place in admission order (R2, R4). It has no row in `admissions`, because nothing was transported. No public entry point can create one: `AdmitInput` always sets the kind `input`.

## 4. Program semantics

- **Instruction.** `receive` gets three optional fields: the duration operand (`Within`), the position to continue at after a firing (`Otherwise`, which exists for `branch`), and the field match (`Where`). `Sleep` is a `receive` that accepts only its own firing. `Token` is one new opcode. Existing programs have none of these, so their bytes and identities do not change.
- **Version.** Programs that use any of these compile to a new semantics string: the rules of `alan/1j/v1` plus this section, with supervision optional. Older readers refuse it as an unsupported version.
- **Reaching a wait.** After any step, if the next instruction is a timed receive, the reducer evaluates the duration on the new state and returns it with the result, as it returns intents. It stays a pure function. `Commit` adds the reading. Evaluating it here means that a bad duration is found when the runner probes the run, as a fault of that run only.
- **No program starts at a timed wait.** Only programs built with `author` may contain one. `validateProgram` refuses one at instruction 0, and the compiler puts a `jump` in front when needed. They always start at 0. So creating a store, a `Retry` and a spawn never arm a timer, and `Commit` is the only place that does (R1). The clock of a program that begins with `Sleep` starts at its first step, not when the store is created.
- **Eligibility.** At a timed receive, the firing of this wait is eligible and leads to `Otherwise`. A message is eligible by today's rules plus `Where`. A firing is eligible nowhere else.

Selection, the order check in `Commit` and the order check in Replay all decide eligibility by calling the reducer (`probeReadyRun`, `passedOver`, `selectionOrder.consume`), so they apply to firings as they are.

## 5. Running

### 5.1 The cutoff (R5)

`insertObservation` is the only function that adds an observation. It has nine callers outside tests: inputs, messages and terminal notices through `admit`, adapter and external results, lifecycle decisions, releases, adoptions, template admissions and invocations. For a new observation whose run is waiting on time, it does this in the caller's transaction:

1. Read the clock once.
2. If the reading is at or past the deadline, the run is open and the wait is undecided, insert the firing.
3. Insert the observation. It retains the reading if no firing was added. After a firing the wait is over, and the firing's own reading is the evidence.

Both get log positions, the firing first. A late reply is therefore still accepted and retained, and loses. There is no window between the check and the admission, and no caller can skip it.

A wait is **undecided** if no pending observation of the run could be consumed by it, by the test the order check already uses (`passedOver`). That includes a message that was pending before the run reached the wait: it decides the wait at once, and no firing follows (R11).

The clock is read after the transaction has begun. "Admitted before the deadline" means that this reading was below it. The transaction may finish slightly later.

### 5.2 Firing

At the start of each turn, `Run` fires every wait that is due, undecided, and belongs to the open run of a subject's current generation. When it stops, it reports the earliest deadline still open.

- **Quiescence.** A store that waits only for a deadline is quiescent. `Run` returns; it does not sleep.
- **While calls are in flight,** `Run` also wakes for the next deadline, so a slow model call does not delay another run's timer. It re-reads the clock when it wakes, because the clock may have been changed.
- **Budgets.** A firing counts against neither `MaxSteps` nor `MaxDispatch`. Consuming it is a step. A turn adds at most one firing per run.

### 5.3 The clock (R10)

Readings are wall-clock time and are used as read, never clamped to an earlier maximum. The store takes them from one function that only tests can replace; there is no public setting (§9).

### 5.4 Cancellation, retry, supervision

- A run that was cancelled, abandoned or retired never fires.
- A retried generation starts from the beginning and arms its own waits. A deadline that should span retries has to be carried as data by the supervisor.
- Terminal notices and lifecycle decisions for a waiting supervisor are observations like any others and go through §5.1. A deadline on `AwaitTerminal` or `AwaitLifecycle` is not part of stage 1.

## 6. Replay and recovery

A crash needs no special handling: deadlines, readings and firings are committed rows, and an open recomputes nothing.

Replay reads no clock. Beyond what it checks today:

| Check | Rule |
| --- | --- |
| A commit has a `wait` record directly after it exactly when its successor is at a timed receive | R1 |
| `deadline` is `reading` plus the duration the reducer returns | R1 |
| A firing belongs to an existing wait, and its fields are the derived ones | R2, R3 |
| A firing's reading is at or past the deadline | R2 |
| When the firing was admitted, no earlier pending observation could have been consumed by the wait | R11 |
| An observation that decided a wait after it was reached has a reading below the deadline | R5 |
| A reading is present exactly for a firing and for an admission to a waiting run | R5 |
| The wait consumed the earliest eligible observation (existing check) | R4 |

`validateMessaging` treats an observation that no admission or settlement explains as corrupt. It has to accept a firing as explained by its wait.

**What Replay cannot show.**

- That a reading was right. Shifting every reading and deadline by the same amount is consistent, as `TestReplayTrustsReadings` shows in the model. Whoever can rewrite the whole log can do that, as they can today with anything else in it.
- Exactly when a run was cancelled relative to its admissions, because lifecycle decisions are not in the admission log. So a firing added to an already cancelled run is not detected. It has no effect, since a closed run consumes nothing. For the same reason the R5 check applies to the observation that decided the wait and not to every admission: a cancelled run still receives results of old calls, at readings past its deadline, and that is correct.

## 7. For whoever runs the host

- `RunReport` and `RunProgress` get `NextDeadline`, a `time.Time` that is zero when there is none.
- The `host` package's `run` prints it: `run: steps=3 dispatched=1 open=1 next deadline 2026-12-24 09:00 UTC`. A cron job or a supervising process uses it to decide when to run again. A simple periodic run also works, and then the period is how late a timer can be.
- `status` prints `waiting for input approval until 2026-12-24 09:00 UTC`, or `waiting until …` for a sleep, and says so when the deadline has passed and fires at the next run.
- `ReceiveWait` gets the deadline. A new pending kind, `waiting_timer`, marks a sleep. Observations show their reading.
- `BlockedRuns` treats a timed receive as one that can always end. Otherwise it would report a sleeping run as stuck.
- A new observer event reports each firing.

**What the documentation must say.**

1. A timer fires at the first run after its deadline, not at the deadline.
2. Time is the host's clock. If it jumps ahead, timers fire early. If a wait begins while the clock is wrong, its deadline stays wrong. There is no command to change a deadline; the way out is to cancel or retry the run.
3. A timeout does not mean that nobody answered (§2.2).
4. An input admitted too late is still reported as accepted. The store kept it, but it no longer decides the wait.

## 8. Formats and compatibility

- **A new number is needed.** The new tables, log records and record tag change what a reader must check, and an older reader must not continue such a store.
- **Which lines.** The ordinary line only: the timed forms of 136 and 142 (unscoped and asset-scoped) and of their receipt-conflict promotions 139 and 143. That is four numbers. Composition, reconciliation drain, release and peer settlement stores have no timed form in stage 1 (decision P1).
- **Assignment.** 162–165, taken from both registries when the implementation started: 162 and its promotion 163 unscoped, 164 and 165 asset-scoped. 158–161 are reserved for the protocol stores of ALN-139.
- **Chosen by the programs.** `Create` makes a timed store exactly when a provisioned program has the new semantics. Programs are fixed at creation on this line. There is no option to set and no change for any other store. A timed program together with composition, reconciliation, release, peer settlement, `WithoutAdmissionLog` or `WithoutListSegments` is refused with `ErrVersion`.
- **No migration** into or out of these numbers. An existing store cannot gain timers, because its programs cannot change.
- **Public API.** Additions only: the author steps of §2, `NextDeadline`, the inspection fields and the event. They will show in the two API golden files.
- **Program upgrades (Phase 5A).** Not implemented. When they are, a wait that is still open is an obligation the upgrade must carry with its deadline unchanged. The wait's identity contains a history position, so past firings also have to be matched when the new program is re-executed over the past. The Phase 5A design needs a rule for both. Until it has one, it should refuse to upgrade a run that has used a timed wait.
- **alan-protocol.** Version 0.1 has no notion of time. A timed store is outside its profile, as composition is. An extension would need clauses and vectors for §3 to §6, written from the specification and not from this runtime. The ruling on admission order is kept: position in the log decides, and the clock only decides whether a firing may be added (OP-RUN-3, REPLAY-10).

**Cost.** One extra row and log record per timed wait, one reading per admission to a waiting run, and one query per turn of `Run` for open waits. The query should use an index limited to them. None of this has been measured.

## 9. Testing

**For users.** `alantest` gets a clock. When an agent has nothing left to do but wait, the test moves the clock to the next deadline and runs again, so a 48-hour approval is tested in milliseconds. `CheckRestarts` does the same with a restart after every step. A test can also give an input a time at which it arrives.

**For the implementation.** Each rule needs a test that fails when the rule is removed:

| Rule | Test |
| --- | --- |
| R1 | Kill the process before and after the commit that reaches the wait. The deadline is absent or final, and reopening never changes it |
| R2, R10 | Kill it after the firing and before it is consumed. Set the clock back and forward between any two commits |
| R3 | A loop of timed waits, where each firing ends only its own wait |
| R4, R11 | A reply admitted before the deadline and consumed after it still wins, and no firing is added |
| R5 | Down past the deadline, then reopened with a reply waiting: the timeout wins for each source of an observation in §5.1 that this line has |
| R6 | A late answer to the first question does not end the second wait. The compiler refuses the unmatched form |
| Replay | Each check of §6 rejects a store edited to break it with its log digests recomputed, so that the check itself is tested and not only the log |

**Against the model.** The 1,302 scenarios of the Phase 5B family contain effects, which stage 1 does not cover. Its programs with only messages and sleeps should be run through the runtime with the test clock and compared with the model's outcomes. *As built (I146):* the two are separate modules, so alan's test instead compares 150 seeded schedules with a small reference written from the rules in the test itself (`TestTimersAgainstReference`). It has the model's moves for messages, sleeps, clock changes and restarts, but it was written by the implementation's author, so it is a weaker check than a run against the model. The model is independent of the executor, and it now covers the two differences of §10 and loops ([`stage1.go`](../../../research/durabletimers/stage1.go)).

The repository's full check list, including `-race`, applies as for any change.

## 10. How the rules are met

| Rule | Mechanism |
| --- | --- |
| R1 arm in the commit | `wait` row and record in the transaction of `Commit` (§3.1, §4) |
| R2 recorded firing | `timer` observation with a reading and a log record (§3.3) |
| R3 identity | Run, generation and position; one possible consumer (§3.1) |
| R4 log order decides | The admission-order rule of formats 136 and later, unchanged (§4) |
| R5 due first | `insertObservation` adds the firing before the observation (§5.1) |
| R6 correlation | `Matching`, required by the compiler where it matters (§2.3) |
| R10 raw clock | Readings used as read (§5.3) |
| R11 disarm | Undecided test before every firing (§5.1) |

R7 to R9 concern effects. Stage 1 never puts a deadline on an effect, so a firing here touches no call.

**Two differences from the model.**

1. **Fewer readings.** Theorem 5B.1 assumes a reading on every commit made while a timed wait is undecided. This design retains one only for admissions to the waiting run. The proof of part 3 uses the reading of the firing and that of the observation that decided the wait, and both are retained. In stage 1 nothing else can decide a wait. Stage 2 also needs readings on dispatches.
2. **One transaction for two entries.** The model commits a due firing and the late reply separately. Here they share a transaction and keep the same order in the log. A crash between them is no longer possible, so the histories are a subset of the model's.

**Bounded check.** Every program of up to five messages and sleeps with at least one deadline (358 programs, 1,074 scenarios, 1,548,288 states), with the clock faults, crash and downtime of the original family, under this design: no violation. Without R6, 636 scenarios take a reply to another question. A replay written separately, which sees only the readings this design retains, accepted all 726,150 valid logs and rejected every forgery tried (about 9.5 million: moved deadlines, early or deleted firings, added or dropped readings, a late reply moved ahead of its firing). An instruction is one commit in this model, so an unrolled loop is an ordinary member of the family; matching by instruction instead of position fails (`TestLoopNeedsPositions`). To reproduce, from `research/durabletimers` (about 6 s): `DURTIMER_STAGE1_MAXLEN=5 go test -run 'Stage1|Loop' -v .`

One forgery is accepted by design: moving a late reply that does *not* answer the wait ahead of the firing. It cannot decide the wait, so the outcome is the same (§6).

The check is bounded, with one run and one crash. The theorem itself is a prose proof and has not been independently reviewed.

## 11. Limits

- Late or unmatched messages stay pending until the run ends. They cost space, and every receive looks at them again. Nothing removes them today either.
- A deadline applies to one wait. A deadline for a whole task has to be computed as data, and there is no expression for the current time, because reading it would need the same treatment as a firing.
- `ToolLoop` approvals get no timeout from this design. They already name their turn and tool, so they fit it well, and an option for it is the natural next step after stage 1.
- An agent that uses sub-agents runs in a composition store and cannot use timed waits in stage 1.

## 12. Decisions

**Taken by the maintainer on 2026-12-22 at 18:29 UTC: P1(a) and P2(a) as recommended, and P3(b): build now, without waiting for the tag.** The maintainer had said that the release is not urgent. The options are kept as they were put.

**P1. Which stores get timers first?**
- *(a) The ordinary line only (recommended).* Four format numbers. It covers single agents and fixed groups of agents, which is where approvals and reminders are. Sub-agents, release and peer settlement follow when someone needs them.
- *(b) Every line that has admission order.* Twenty-two numbers. Composition also needs new rules for a timer in a scope that is closing, and Phase 5B did not study those.

**P2. May the compiler refuse a timed receive that could take the wrong answer?**
- *(a) Yes (recommended).* It is a compile error with an explanation (§2.3), and R6 then holds by construction as far as the program's side goes.
- *(b) No, only document it.* Simpler for authors, and the known failure stays possible.

**P3. When is it built?**
- *(a) After the v0.5.0 tag (recommended).* The formats are new and opt-in, so nothing in v0.5.0 has to change to make room for them.
- *(b) Before the tag.* It would add a feature with new store formats to a release that is nearly ready.

## 13. Disposition

**COMPLETE** for the design requested on 2026-12-22. The build is I146. The stage 2 design is [03-call-deadlines-design.md](03-call-deadlines-design.md). **AWAITING_AUTHORIZATION** for building stage 2, a protocol extension and the manuscript paragraph.
