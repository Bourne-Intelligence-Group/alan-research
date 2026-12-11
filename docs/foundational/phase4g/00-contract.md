# Phase 4G: retried supervisors and reciprocal waits

Status: contract and attack note with two bounded models. Nothing is implemented. Base `alan-research` at `2ddbf3a4`, `alan` at `283ade1`. Tracked as Sprints ALN-64.

## Questions

alan's supervision guide (`docs/supervision.md`, Limits) and the [Phase 4B contract](../phase4b/00-contract.md) (items 7 and 8) leave two limits open.

- **A. Retried supervisors.** An `author` worker admits messages only from generation 1 of its sender (`authorAdmissionValid` in `internal/executor/author_metadata.go`). A supervisor that is itself retried therefore cannot message its workers from its new generation, so `author` supports one level of supervision. Which admission and reply rule lets a retried supervisor talk to its workers, without a reply to an old generation's request being taken as the answer to a new one?
- **B. Reciprocal waits.** Two peers that each send a question and then wait for the answer, without serving the other's question first, both stay open forever. The runtime reports both open and does not detect the cycle (alan `TestReciprocalSerialWaitStaysOpen`). The same shape arises when a supervisor awaits a worker's terminal outcome while the worker waits for a message from the supervisor. Can the retained store decide that a set of open runs can never progress without operator or host input? It must never report a run that could still progress, and its completeness boundary must be stated.

Neither question involves an external effect. Both are about what ordinary programs can still do.

## Facts the design relies on

- A retry is accepted only for a terminal run (`failed`, `abandoned`, or `cancelled` when enabled) and creates generation g+1 from the root program and initial state (`internal/executor/lifecycle.go`). So at most one generation of a subject is open at a time, and only an open run emits.
- A message's source subject and generation are recorded by the runtime from the sending run. A program cannot choose them.
- Admission to a run that is not open is refused (`target_closed`), and the sender sees a known refusal.
- Messages admitted to generation g stay with generation g. A new generation starts with an empty inbox.

## Decision A: admit any generation of the declared peer; reply to the request's source generation

1. **A1. Admission.** An `author` worker admits a message from any generation of a declared peer, not only generation 1. Because only the current generation can send, this is the same as "the peer's current generation at admission". Old messages from an earlier generation that were admitted while it was open stay admitted.
2. **A2. Replies go to the request's source.** A reply is sent to the subject *and generation* recorded on the request it answers. If that generation is no longer open, admission is refused and the worker sees a known refusal. A reply is never redirected to the peer's current generation.
3. **A3. No new store format.** A1 changes an admission predicate and A2 needs the received message's source generation as an operand. Both are program semantics, versioned as a new `author` compiler and program semantics, as Phase 4B was (`alan/1h/v1`). The implementation ticket decides whether a store format number is also needed. This contract assigns none.

### Evidence for A

`research/supervisedwait/retry_test.go` models a supervisor P (generation 1, retried once to generation 2 by its own supervisor; generation 1 may fail at any step), a worker W that serves up to two requests, and every interleaving. Each request carries its source generation and each reply records which request it answers.

| # | Design | Result |
|---|---|---|
| R1 | Admit generation 1 only (today) | safe, but a retried supervisor is never answered (no path to P2 consuming its own answer) |
| R2 | Admit any generation; reply to the supervisor's current generation | **misattributed reply**: P1 sends, fails, is retried; P2 sends; W takes P1's request and replies to P2; P2 consumes the answer to P1's request as its own |
| R3 | **Selected** (A1, A2) | no violation; P2 is answered |

R2 is the tempting fix, and the model shows why it is wrong: author ports correlate by a static obligation, not by a request ID, so a reply to the old generation's request matches the new generation's wait.

**Liveness cost.** Under R3, W can spend effort on a stale request from P1 whose reply is then refused. With a worker budget of one request, that could starve P2. An application that needs to avoid it can check the refusal and serve again, or the implementation can let a worker skip requests whose source generation is closed. This contract does not claim progress beyond the model's budget of two requests.

## Decision B: an inspection-only liveness query

**B1. A read-only quiescence query.** Inspection gains a query that returns the open runs that cannot progress without operator or host input, each with the chain of waits that blocks it. It changes nothing, adds no transition and needs no store format. Programs, positions, inboxes, statuses, permissions and supervision declarations are all retained already.

**B2. The query is a least fixpoint of what may still happen.** A run is reported only if it is not shown live:
- A run with a step enabled now is live. So is a run awaiting an effect result (the world may answer, or the outcome may stay unknown) or a host input on a local port (the host may admit one).
- For every subject that holds a message permission to a run, compute an upper bound on how many messages of each obligation it may still admit to that run's subject. Walk its program from its current position: a later send counts only if every instruction before it can pass. A receive passes if messages already queued plus the bound on its senders exceed what earlier receives consume. An effect passes. A terminal step stops the walk. Branches take the union of both arms.
- A failed subject, or one that may still fail, is revivable if a supervisor that may still act has a retry of it ahead of its position. A revived generation is walked from its start with an empty inbox.
- A supervisor awaiting a terminal outcome is live if its worker may still reach one.
- These predicates grow together to a least fixpoint. Every rule over-approximates what can happen, so a reported run has no path on which it steps. **The query is sound by construction.**

**B3. Completeness boundary.** The query reports every dead run when programs are straight-line, as in the model below. With data-dependent branches the walk takes both arms, so it can miss a run that is dead only because the data rules out the arm that would send. Bounded loops (`Repeat`) unroll finitely. The query never guesses from data.

**B4. Not a timeout and not a remedy.** The query reports; it does not cancel, retry or send anything. Breaking a reported cycle stays an operator action (`CancelRun`, `RetireSubject`) or an application change, so the effect and authority rules are untouched. It answers "can never progress without input", not "is slow".

### Evidence for B

`research/supervisedwait/detect_test.go` enumerates every pair of straight-line scripts of at most two instructions for peers A and B, drawn from send(q), send(a), recv(q), recv(a), effect and fail, with and without a supervisor S whose script is "await B terminal, retry B, await B terminal". That is 3,698 scenarios and 46,662 reachable states. Ground truth comes from search: an open run is dead in a state if no path from it contains a step by that run (effects may be answered on any path; no operator). Each detector sees only the state. 10,056 (state, run) pairs are dead.

| # | Detector | False reports | Misses | Example |
|---|---|---|---|---|
| D1 | None (today) | 0 | 10,056 | B: `send(q) recv(q)` with A: `end` |
| D2 | Two blocked receives waiting on each other | 0 | 8,688 | the same: A ends without sending |
| D3 | Terminal peers never send (ignores supervisors) | **4** | 4,464 | A: `recv(q) recv(q)`; B: `send(q) fail`; S retries B, whose new generation sends A another q. D3 reports A dead while B is failed and not yet retried |
| D4 | Fixpoint where any later send counts | 0 | 660 | A waits for q; B: `fail send(q)` without a supervisor; the send is behind a fail |
| D5 | **Selected** (B2) | **0** | **0** | — |

D3 is the attack that matters for this priority: a supervisor's retry can revive a peer, so "terminal means silent" is false. D4 and the intermediate boolean version of D5 (which missed 20 cases until sends were counted, for example a peer that sends one q to a run that receives two) show that position and count both matter.

To reproduce:

```sh
go test -count=1 -v ./research/supervisedwait/
```

## Assumptions and limits

- Single trusted host and store. The query reads one consistent snapshot of the store.
- "Progress" means a step by the run. A run blocked on an effect whose outcome stays unknown forever is not reported; that is the Phase 4E question.
- Operator and host inputs are outside the fixpoint by definition, so a reported run may still be moved by them. The report says so.
- The detector model has at most two peers and one supervisor with a fixed script, two obligations and scripts of at most two instructions. The retry model has one supervisor chain of depth two and a worker budget of two. Both check the specifications, not the executor or the runtime.
- B3's completeness claim covers straight-line programs only, and is checked, not proved, in the model's family.

## Manuscript implications (not edited here)

- **§6.9 (reciprocal obligations).** The serial-wait limit is currently stated as a limit. With B, it becomes a detectable condition with a sound query and a stated completeness boundary.
- **§4.2 (communication versus lifecycle authority).** A1 makes message admission follow the sender's current generation for declared peers; A2 is a correlation rule. Both should be stated next to the orthogonality argument.

These edits belong to the implementation ticket.

## Follow-up tickets

- **Research implementation (Sprints ALN-65):** A1 and A2 in the research executor's author admission and a reply-to-source operand; the B2 inspection query with its chain explanation; an executable witness for R2 and D3 on the research executor; manuscript edits.
- **alan port (Sprints ALN-66):** after the research implementation, citing its commit; lift the one-level limit in `author`; expose the query in inspection and the CLI; update `docs/supervision.md`.
