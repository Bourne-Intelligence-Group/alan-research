# Phase 5B: decision record

Status: proposal. No format, API or runtime change is made or authorized here.

## 1. Conclusion

Waits with a deadline that survive a restart are feasible in one store under rules R1 to R11 of [the paper](00-paper.md). They need a new log entry and a new wait instruction, so they need new store formats. No number is assigned here.

## 2. Proposed design

**For authors.**

| Construct | Meaning |
| --- | --- |
| `Sleep(d)` | Wait until the deadline |
| `ReceiveWithin(port, d, onMessage, onTimeout)` | Wait for a message, or go on without it |
| `AwaitWithin(effect, request, d, onResult, onTimeout)` | Wait for a result, or go on without it. The timeout branch learns whether the call was withdrawn (never sent) or may have happened |

After a timeout, a program may wait on the same call again, and a result that arrives late is still received.

**In the store.**

- Reaching such a wait retains the clock reading and the absolute deadline in the same commit.
- A firing is an observation of a new kind. Its identity is the run, its generation and the history position of the wait. It is covered by the admission log and has a commit position like any other admission.
- Every commit made while a wait with a deadline is undecided retains its reading, so that Replay can check rule R5.
- Withdrawal is a new settlement with a reserved disposition, `withdrawn`.
- The duplicate check of released calls (Phase 4E, R4) also covers calls that were sent and then timed out.

**For whoever runs the host.** `Run` fires what is due before anything else, and its report gives the next deadline, so that a cron job or a supervising process knows when to come back. `status` shows the deadline a run is waiting on. A store that is only waiting for a deadline is quiescent, not stuck.

**What the documentation must say.** A timer fires at the first run after its deadline, by the host's clock. If that clock jumps ahead, timers fire early. A timeout on a call that was sent does not mean that it did not happen.

**In two stages.** Stage 1 is `Sleep` and `ReceiveWithin`: approvals, reminders and escalations. It needs R1 to R6, R10 and R11 and touches no effect rule. Stage 2 is `AwaitWithin`. It needs R7 to R9 and the release machinery, so it belongs on the store lines that have release.

**Until then.** The pattern in `TestHostAdmittedTimeout` works on the current runtime: the host admits a timeout input under an identity derived from the wait, and each question carries its own identity in the payload.

## 3. Decisions for the maintainer

**D1. What does a deadline mean?**
- *(a) A cutoff (recommended).* A reply counts only if it was admitted before the deadline by the store's clock. This is R5.
- *(b) A wake-up.* Whichever is committed first wins, so after downtime a late reply can still win. It is simpler, and admissions need no reading, but the outcome then depends on whether the host happened to admit or to fire first.

Under (a) the clock decides whether a firing is committed before the next admission. It never orders two committed observations, so input order stays committed logical order, as ruled on 2026-12-21 (alan-protocol decision 0002, item 4). Since this puts a clock next to that ruling, it should be confirmed and not assumed.

**D2. What happens to a call that was not sent yet when its wait times out?**
- *(a) Withdraw it (recommended).* The program is told that it timed out, and nothing is sent afterwards.
- *(b) Send it anyway.* The program goes on, and the call happens later without anyone waiting for it.

**D3. Should this go to a production design, and for which stage?** Recommended: stage 1 only, design first. It answers the need outside developers will meet first, and it leaves the effect rules alone.

One consequence is not a choice, because the "effects stay honest" rule already fixes it: after a timeout on a call that was sent, the same request is refused, not sent again.

alan-protocol 0.1 has no notion of time. Admitting a firing would be a protocol extension with its own clauses and vectors, after the design is accepted.

## 4. Proposed manuscript paragraph (held for review)

> **Durable deadlines (Phase 5B).** Time enters a run as an observation. The commit that reaches a wait with a deadline retains one clock reading and an absolute deadline, and a timeout is a retained firing with its own commit position, admitted only at a reading at or past the deadline and only while the wait is undecided. If every due firing is committed before any other admission at the same reading, then a wait is ended either by an observation admitted before its deadline, by the store's clock, or by its firing, and Replay checks which without reading a clock. The clock decides whether a firing may be committed. It never orders committed observations. A firing establishes nothing about an external outcome: a call with no dispatch record is withdrawn, and one with a dispatch record keeps its epistemic state and is not repeated. Two obvious designs are false. A timer realized as an ordinary effect is lost with the process that carries it, and a deadline evaluated at the reduction step leaves no evidence that it had passed. Real-time accuracy is conditional on the clock: two executions with identical stores and readings can differ in elapsed time by the whole duration, so no rule over retained state can promise it. The evidence is a prose argument and bounded exploration of straight-line programs of up to four instructions with one run and one crash. The executor does not implement deadlines.

## 5. Disposition

**COMPLETE** for the research question. A production design, any implementation and the manuscript paragraph wait for the maintainer.
