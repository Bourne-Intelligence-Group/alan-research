# Phase 5B: durable timers and deadlines

Status: research result with an independent bounded model and executable witnesses (Sprints I143, base `alan-research` `c0be3dac`, `alan` `406ce94`). Nothing here changes the executor, a store format, a registry, a public API or runtime behavior. The model is [`research/durabletimers`](../../../research/durabletimers). The proposed design and the open decisions are in [01-decision.md](01-decision.md). §1 was committed before the model was written and has not been changed since.

## Abstract

No timer survives a restart in ALAN today, and no run can say "if nobody answers within 48 hours, go on without them". This phase asks what a store must retain for such a wait to be sound.

Both obvious designs fail. A timer that is an ordinary effect is lost when the process dies while it runs, because an effect in flight at a crash has an unknown outcome and is never sent again. A deadline checked against the clock when the run steps leaves a history that cannot show the deadline had passed.

What works is to treat time as an observation. The commit that reaches the wait retains an absolute deadline. A timeout is a retained *firing* with its own place in the log, and it competes with replies by log order. The clock decides only whether a firing may be committed now. It never ranks two committed observations, so the ruling that admission order is logical and not a timestamp holds.

A deadline on an effect needs three more rules, because a timeout says nothing about what the world did: it leaves the call's outcome alone, it withdraws a call that was never sent, and it blocks a repeat of one that was.

Over 434 small programs, every interleaving with one crash, downtime and a faulty clock, the full rule set had no violation, and dropping rules gave a counterexample for each of the failures named above. Two rules turned out to back each other up, and one plausible safeguard, never letting the recorded clock go backwards, does harm. No rule can make a timer accurate when the clock is wrong while the host is down.

## 1. Research design

### 1.1 Questions

- **Q1.** What must a store retain so that a wait with a deadline survives a restart and Replay stays deterministic?
- **Q2.** When a message (or an effect result) and a deadline compete for the same wait, what decides the winner, given that admission order is committed logical order and never a timestamp?
- **Q3.** What may a deadline on an effect say about that effect, when the call has not been sent, is in flight, or has an unknown outcome?
- **Q4.** What can be promised about real time, given a host clock that can run backwards or jump, and a host that can be down when a timer is due?

### 1.2 Hypotheses

- **H0a (timer as an effect).** A timer is an ordinary effect. `docs/foundational/03-runtime-boundary.md` proposes this: "Timer requests, random values, environmental reads, and model calls can be typed `Perform` effects."
- **H0b (deadline as a condition).** A deadline is a condition on a wait. The host reads its clock when it steps the run and takes the timeout branch if the deadline has passed.
- **H1.** A deadline is sound if it follows these rules:

| Rule | Statement |
| --- | --- |
| R1 arm in the commit | The commit that brings the run to the wait reads the clock once and retains the reading and the absolute deadline |
| R2 recorded firing | A timeout is a retained observation, a *firing*, with its clock reading and its own position in the log. The reducer never sees a clock |
| R3 identity | A firing can be consumed only by the wait that armed it |
| R4 log order decides | The wait consumes its earliest admitted eligible observation, firing or not |
| R5 due first | At a given clock reading, every due firing is committed before any admission, result or dispatch |
| R6 correlation | A reply can be consumed only by the wait it answers |
| R7 a timeout is not an outcome | A firing never records or changes what is known about a call's outcome |
| R8 withdraw | A firing on a call that has no dispatch record settles it as withdrawn, in the same commit |
| R9 fence | A later request for the same action as a call that was dispatched and then timed out is refused, not sent |
| R10 raw clock | Readings are used as they are, not clamped to the highest earlier reading |
| R11 disarm | No firing is admitted for a wait that already has an eligible observation, was left, or belongs to a closed run |

### 1.3 What counts as a result

Fixed before the family was run:

- A counterexample must name an invariant from §3 and a path that reaches it.
- Each rule is dropped on its own. A rule is called needed only if dropping it gives a violation within the bounds. Otherwise it is reported as not shown to be needed.
- The full rule set must take timeouts, consume messages, withdraw calls and refuse duplicates in the family. If it does not, a result of zero violations is vacuous.
- H1 is falsified by one violation under the full rule set.
- Bounded results are reported as bounded.

### 1.4 Method

- An independent bounded model (`research/durabletimers`) with its own language, effect ledger, clock and replay. It imports nothing from the executor.
- An enumerated family of programs, explored over every interleaving with time, one crash with downtime, and a faulty clock.
- A replay written separately from the explorer, which sees only the log, tested on valid logs and on forged ones.
- A witness on the research executor of what a sleeping adapter does across a crash today.
- An argument, outside the model, for what the rules guarantee and for what no rule can.

## 2. What exists today

Read from the code at the base commits, with witnesses in [`executor_test.go`](../../../research/durabletimers/executor_test.go) on the research executor:

- **A sleeping adapter is lost.** The process is killed while the adapter sleeps. After a restart the call is reported unknown, the adapter is not called again, and the run stays open (`TestSleepAdapterDoesNotSurviveAKill`). This is H0a on the real executor, and the effect rules are right to do it: they cannot know that sleeping has no external result.
- **A host-admitted timeout works.** The host keeps the deadline itself and admits a timeout as an ordinary input, under an identity derived from the wait. It survives a restart, a repeat is harmless, and Replay needs no clock (`TestHostAdmittedTimeout`). It has three gaps: the deadline is not in the store unless the author puts it there, nothing makes the timeout come before a late reply, and it cannot end a wait on an effect, because an `Await` accepts only that effect's result.
- **A late answer ends the next question.** With two questions on one port, an answer to the first that arrives after its timeout is taken as the answer to the second (`TestLateAnswerEndsTheNextQuestion`). A `Receive` matches the port and obligation, not the question. The `ToolLoop` approvals in `alan` already guard against this: a decision names its turn and tool, and one that names another call is recorded as a mismatch.

## 3. The model

**Language.** `recv` waits for the answer to its own question, `sleep` waits for its deadline only, `req` commits an intent, `await` waits for its result, and `retry` commits a new intent for the same action if the last wait timed out. `recv` and `await` may have a deadline (`/D`). Programs are straight-line, and after a timeout the program goes on to the next instruction.

**World.** The peer may answer each question at any time after it was asked, or never. The world may apply a dispatched call at any time, also after the host crashed, or never. A call in flight at a crash becomes unknown.

**Time.** Real time is five instants, 0 to 4, and every deadline is 2. The host clock reads real time plus an offset. It is steady, or may step back by 2 once, or may step forward by 2 and later back. The host may crash once at any point and reopen at any later point. Nothing forces the host to act promptly.

**Invariants.**

| Violation | Invariant it breaks |
| --- | --- |
| `deadline_moved` | A wait's deadline is the reading at the commit that reached it, plus D |
| `fired_before_its_deadline` | No firing at a reading below that deadline |
| `never_fires` | A wait with a deadline can always still be ended by it |
| `late_on_a_good_clock` | If the clock is right when the wait begins and right now, and D has passed, the timer is due |
| `timeout_without_evidence` | The log shows that the deadline had passed |
| `stale_firing_consumed` | A wait is never ended by another wait's timer |
| `log_order_inverted` | A wait consumes the earliest admitted eligible observation |
| `accepted_after_deadline` | An observation that reaches an undecided wait at a reading at or past its deadline does not win |
| `reply_to_another_question` | A wait never consumes the answer to another one |
| `invented_outcome` | The store never records "not applied" for an action the world applies |
| `sent_after_timeout` | Nothing is dispatched for a wait the run was told had timed out |
| `applied_twice` | A timeout never leads to the action being applied twice |

A firing that comes early in real time because the clock jumped ahead is counted separately. It is the clock's error, and §6 shows that no rule removes it.

**What the model does not cover.** Loops, `ForEach`, several runs, lifecycle retries, supervisors, composition, two stores and program upgrades are outside it. So are more than one crash and clock faults of other sizes. It is not the executor.

## 4. Family results

Every well-formed program of up to four instructions with at least one deadline: 434 programs, times three clock modes, 1,302 scenarios for each of 16 rule sets, 66,302,804 states in all. Report: [`family-4.json`](family-4.json). To reproduce, from `research/durabletimers` (about 30 s on four cores): `DURTIMER_MAXLEN=4 DURTIMER_OUT=family-4.json go test -run TestFamily .`

| Rule set | Violating scenarios | What goes wrong |
| --- | ---: | --- |
| **Full (R1 to R11)** | **0** | |
| H0a: the timer is an effect | 1,293 | never fires after a crash; deadline moves |
| H0b: the clock is read at the step | 1,293 | timeout without evidence; replies accepted after the deadline |
| Without R1: armed in a later commit | 1,293 | deadline moves |
| Without R1: recomputed at every open | 1,293 | deadline moves |
| Without R3 | 0 | see below |
| Without R4 | 0 | see below |
| Without R5 | 959 | replies accepted after the deadline |
| Without R6 | 414 | reply to another question |
| Without R7 | 315 | invented outcome |
| Without R8 | 315 | sent after the timeout |
| Without R9 | 42 | applied twice |
| Without R10: clamped clock | 401 | late on a good clock |
| Without R11 | 0 | see below |
| Without R3 and R11 | 593 | stale firing consumed; applied twice |
| Without R4 and R11 | 959 | log order inverted |

**The full rule set is not vacuous.** Runs timed out in 1,293 scenarios, consumed replies or results in 1,259, withdrew unsent calls in 315 and refused duplicates in 42. The other nine scenarios are three programs whose only deadline comes after awaiting the same result twice, so they never reach it.

**Readings.**

1. **H0a and H0b are false.** H0a's shortest counterexample is `[sleep]`: dispatch the timer, crash. H0b's is `[sleep]`: wait, step.
2. **R1, R5, R6, R7, R8, R9 and R10 are each needed within the bounds.** Dropping R5 shows what a "timeout" means without it: the host is down past the deadline, reopens, admits a reply first, and the run never times out.
3. **R3, R4 and R11 are redundant one at a time.** R11 keeps a wait from ever having both a firing and an earlier eligible observation, so R3 and R4 have nothing to decide. Dropped with R11, both fail. The model tested R11 only for waits that are already decided, not for waits the run has left or for closed runs. The recommendation is to keep all three: R3 and R4 are what stays true if R11 has a bug.
4. **A clamped clock does harm (R10).** Clamping each reading to the highest one so far looks like the safe answer to a clock that runs backwards. It turns a brief forward glitch into a lasting one: after the clock is corrected, every new deadline is computed from the glitched value and fires late by the size of the glitch. A clock that once read 2099 would stop all timers. Raw readings are safe without monotonicity, because each deadline check is made against one reading in one commit (§5).
5. **Restarts can starve a volatile timer.** If the deadline is recomputed at each open, a host that restarts more often than D never fires it, however long it runs (`TestRestartStarvation`).

**Replay.** Replay is written separately from the explorer and sees only the program and the log. It accepted all 1,177,107 logs taken from the full rule set at the end of time. It rejected all 8,320,453 forged ones: a deadline moved by one, a firing read before its deadline, a consumed firing deleted, a withdrawal flipped. In its first run it rejected 18 valid histories. The explorer was logging a withdrawal a second time when a program awaited an already withdrawn call. That was a defect in the model's log, not in a rule, and it was fixed.

Replay checks readings against deadlines. It does not check that readings were right: a log with every reading and deadline shifted by the same amount is accepted (`TestReplayTrustsReadings`).

## 5. What the rules guarantee

Setting: one store with one trusted writer, as for Theorem 6.6. Every commit made while a wait with a deadline is undecided retains one clock reading, taken inside the commit. A wait is *decided* once an observation it accepts has been admitted. A wait's identity is the run, its generation and the history position that reached it, so each pass of a loop is a new wait.

**Theorem 5B.1.** *Under R1 to R11:*

1. *Replay reconstructs every row, firings included, from the program and the log, without a clock.*
2. *Each wait with a deadline that ends consumes exactly one observation: the one that decided it. A firing never displaces an observation admitted before it.*
3. *A firing's reading is at or past the wait's deadline. An observation that decides an undecided wait after the run reached it was admitted at a reading below the deadline.*
4. *A firing dispatches nothing and records no outcome. A call it withdraws has no dispatch record and never gets one. A call with a dispatch record keeps its state, unknown included. After a timeout on a dispatched call, no byte-identical request that the same run commits later is dispatched.*
5. *A crash or reopen changes no deadline and loses no firing. If an owner attempts any admission, result, dispatch or firing for an undecided wait at a reading at or past its deadline, the next commit it makes for that wait is the firing.*

*Proof.* (1) By R1 and R2 the deadline and every reading are in the log, and δ sees a firing only as a consumed observation. The induction of Theorem 6.6 Part I then applies, with a firing as one more kind of admission. (2) By R11 no firing is admitted for a decided wait, and by R3 it is eligible nowhere else. By R4 the wait consumes the earliest eligible observation, which is the one that decided it. (3) The first sentence is the firing's admission check. For the second, suppose such an observation were admitted at a reading at or past the deadline while the wait was undecided. Then the firing was due at that reading, and R5 commits the firing first, so the wait was already decided. This compares one reading with one deadline inside one commit, so it needs no relation between the readings of different commits. (4) By R7 a firing writes no result for a call with a dispatch record. By R8 a call without one is settled in the firing's commit, and a settled call is never dispatched. The last sentence is R9. (5) Deadlines and firings are committed data, and by R1 nothing recomputes them. The second sentence is R5. ∎

**Corollary (real time).** *If the clock is within ε of real time at the commit that reaches the wait and at the firing, the firing comes no earlier than D − 2ε after the wait began. If it is within ε at both ends, the timer is due at every moment later than D + 2ε after the wait began.*

This is arithmetic on (3). Gray and Cheriton's leases rest on the same kind of assumption: a server clock that runs too fast lets a lease be broken early.

The theorem is argued in prose. It has not been independently reviewed or machine-checked. The model shares its rules with the theorem, so it tests that they do their job on the family. It does not test that they are the right rules.

**What (5) does not promise.** Nothing fires while no process has the store open. A timer needs something to open the store after the deadline, and how late it fires is up to that.

## 6. What no rule can do

**Proposition 5B.2 (elapsed time is not decidable from the store).** *Let a firing rule be any function of the store's contents and the host's clock readings. There are two executions with the same contents and the same readings, such that D of real time has passed in one and none in the other. So the rule either fires early in one or fails to fire on time in the other.*

*Proof.* In both, the run reaches the wait at reading r, the host goes down, and it reopens at reading r + D. In the first the clock was right and D passed. In the second the clock was moved ahead by D while the host was down. The store and the readings agree, so the rule does the same thing in both. ∎

`TestTwoWorlds` is this pair, with identical logs. A monotonic clock helps only within one boot. So documentation must say what the clock assumption is, and must not promise "at least D".

**A timeout is not an answer from the other side.** If the wait was on a call to another store, that store may have accepted the message already, or may accept it later. Phase 4I showed that the sender can settle this only through the peer's fence. A cross-store expiry is therefore a deadline followed by a fence: the peer then says "admitted", or promises that it never will. This phase adds nothing to that result and has not modeled the combination.

## 7. Related systems

Temporal, Azure Durable Functions and Restate keep timers in a service outside the program's own process, and let a program wait for a timer or something else. Three documented details bear on the rules here:

- [Azure Durable Functions](https://learn.microsoft.com/en-us/azure/azure-functions/durable-functions-timers) requires the due time to be computed from the orchestrator's replay-safe time and not the system clock (compare R1), requires pending timers to be cancelled when the event wins (R11), and says that a timeout does not stop the activity; the orchestrator just ignores the result (compare R7). It leaves R8 and R9 to the author.
- [Restate](https://docs.restate.dev/develop/ts/durable-timers) computes the wake-up time in the SDK and warns that timers fire early or late if the server's clock differs. That is the ε above.
- [Temporal](https://temporal.io/blog/timers-timeouts-and-the-art-of-waiting-in-temporal.md) persists timers on its server and acts on whichever comes first, the timer or the signal.

The lease result is from [Gray and Cheriton, 1989](https://pages.cs.wisc.edu/~remzi/Classes/739/Fall2015/Papers/leases89.pdf). These pages were read for this comparison only. No claim is made about how those systems are implemented.

What differs here is that ALAN has no such service: the timer lives in the same store as the run, and nothing watches it while no process has the store open.

## 8. Limits and open questions

- The model is straight-line with one run and one crash (§3). Loops are covered by the definition of a wait's identity, not by the model.
- R9 covers requests committed after the timeout. An identical request that was already committed is not refused.
- R9 compares requests byte for byte, as Phase 4E's fence does. A program that rephrases the request gets through.
- R9 keeps refusing after a late result says that the call failed. Lifting it in that case may be safe, and was not studied.
- A timer is an obligation in the sense of Phase 5A, so a program upgrade must carry it. Not modeled.
- A retried generation arms its own timers. An overall deadline across retries has to be carried as data. Not modeled.
- No measurement was made of the cost of retaining a reading per commit.

## 9. Paper and earlier documents

The manuscript makes no claim about timers, so nothing in it is falsified. `03-runtime-boundary.md` did propose timers as `Perform` effects. That proposal is superseded by this record. The file itself is archived evidence and is not edited. A manuscript paragraph is proposed in [01-decision.md](01-decision.md) §4 and held for the maintainer's review, as in Phases 4J and 5A.
