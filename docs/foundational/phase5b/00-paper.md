# Phase 5B: durable timers and deadlines

Status: research design. Written before the model was run (Sprints I143, base `alan-research` `c0be3dac`, `alan` `406ce94`). Nothing here changes the executor, a store format, a registry, a public API or runtime behavior.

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
