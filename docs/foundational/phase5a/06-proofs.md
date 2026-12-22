# Phase 5A: the design's two proof sketches, attempted

Status: **research result** (Sprints I142, 2026-12-22). The maintainer accepted the weaker guarantee and rules D1 to D3 and R1 to R3 for the design on 2026-12-22 (§8). Reviewed by separate AI agents (§7), not by a human expert and not machine-checked.

This record attempts the two arguments the [production design](04-production-design.md) left as sketches: §4.3 (a successful derivation carries every obligation) and §5 (peer-slice identity implies the residual protocol (R)). References to the design here mean its version at `ee01fba7`, before the corrected rules were adopted. **Neither holds as written.** Each fails on concrete programs that the compiler accepts. Each has a corrected form that is proved below, under stated hypotheses. Nothing here changes the executor, a format, an API or runtime behavior, and no upgrade is implemented.

Notation follows [the paper](00-paper.md) §7.1. P is the source version, P′ the destination, σ the run's state at the transition, σ′ the derived state. "Reducer" means `Reduce` in `internal/executor/program.go`, read at `c0be3dac`.

## 1. Setting and hypotheses

The design's preconditions (§4.1) are kept: both versions are compiled author programs, x is open, and x has no invocation and is not a composition member. Compiled author programs emit only messages and effect requests, and receive only messages, local inputs and effect results. (Template admissions are requests to the runtime and are treated as effects.) They contain no terminal or lifecycle receive, so the parts of O(σ) that name those are empty here.

- **(H1) Forward control.** Every branch and jump goes forward, the only loops are `ForEach`, and every path ends in an `end` instruction. The executor enforces the first two for `alan/1g/v1` and its extensions (`validateCollections`), and the compiler enforces the third. So a run takes finitely many local steps between two receives, and from every instruction some `end` is reachable.
- **(H2) Opaque handles.** The ID an intent binds to its request variable (a *handle*) reaches only the `Operation` operand of awaits, possibly through copies. It is never compared, never put in a payload or an output, and never checked against a string schema. The compiler does not enforce this: it lets a handle be used as a string. A dataflow check could, and P or P′ failing it would be refused.
- **(H3) Independent environment.** The response to a request, and the messages peers send, do not depend on effects outside the slice of §3. This is what "under the same environmental responses" in (R) assumes. The store cannot check it. A new version's new tool call can change the world that a later, unchanged call reads.
- **(H4) Responses ignore handle spelling.** Renaming the run's handles renames them in the responses and changes nothing else. The shipped runner is one schedule that does not satisfy this: a message's observation ID contains the sender's intent ID, and the runner offers observations in sorted ID order. So a sender that took eight more local steps can have its two messages consumed in the other order (`TestSelectionOrderDependsOnStepCount`). Both orders are legal for both versions. The theorem compares the versions under the same choices, not under the same runner.
- **(H5) No size limit is reached.** No reduction of either run is refused, or finds an observation ineligible, because of a store limit. This cannot be weakened to "no step fails". A receive whose result would exceed the data limit is *ineligible*, not failed, and the runner tries the next observation. So a large variable that no peer-visible instruction reads can change which message is consumed, and then what is sent (`TestSizeLimitChangesSelection`).

## 2. The derivation (design §2, §4.2, §4.3)

Write the recorded past of x as the sequence e₁ … e_N of its consumed observations and committed intents, in history order. Each intent carries the history sequence q at which it was committed.

### 2.1 Counterexample: the intent's ID contains the step number

The reducer computes an intent's ID as `[subject, generation, sequence, ordinal]`. The design matches intents "by identity" and calls the derivation "the existing reducer applied to retained inputs". It does not say which sequence number a re-executed step gets. If P′ numbers its own steps, one extra local step before a request changes the ID:

- P = `h := request e; await e(h); end`
- P′ = `x := 1; h := request e; await e(h); end`

The source committed intent `["a",1,1,0]`. P′ computes `["a",1,2,0]`. Comparing IDs refuses the upgrade, and with it every upgrade that adds or removes a local step before an effect. Not comparing them is worse: σ′ holds the name of an intent that does not exist, the recorded result is ineligible at the await, and the run waits forever for a result the store already has. (`TestDerivationMustUseRecordedSequence`.) The bounded model could not show this, because its programs have no local steps.

**Rule D1.** An `emit` step of the derivation is evaluated at the recorded sequence of the intent it must match, and the resulting intent must equal the recorded one in every field, ID included. The reducer uses the sequence number only to label the intent, so the reducer is unchanged.

### 2.2 Counterexample: order within each list is not the order of the past

The design's §2 requires P′ to consume o₁ … oₘ in order and to emit i₁ … iₖ in order. It does not require the two lists to interleave as recorded, although §4.4 claims "the recorded order exactly".

- P = `send q; receive q; receive q; end`, upgraded after the first receive
- P′ = `receive q; send q; receive q; end`

P′ consumes the same observation and emits the same intent, so the derivation succeeds. But q answered a question. No execution of P′ could have received the answer before asking. The derived past is a permutation of the real one, so the paper's (A) holds, but the claim that derivation establishes *historical reachability* ([05](05-proof-checks.md) §2) does not. This is a fourth gap of the kind listed there. (`TestDerivationMustKeepInterleaving`.)

**Rule D2.** The derivation matches the single merged sequence e₁ … e_N, event by event.

### 2.3 Counterexample: the destination may forget what it owes

The sketch says the addressing data of an obligation "is what P′ itself bound". P′ need not have bound it, or need not have kept it:

- P = `h := request e; receive q; await e(h); end`, upgraded after the request
- P′ = `h := request e; h := ""; receive q; end`

The derivation succeeds and the peer-visible residuals are equal. The intent is still open in the store, but nothing in σ′ names it, so its result can never be consumed. The data half of (C), "the same intent references", fails. (`TestDerivationDoesNotCarryHandles`.) The same shape drops a reply address: P′ consumes a request and does not bind its source generation.

So **derivation does not imply (C)**. The bounded check did not find this because the model stores a reply obligation as a record of the run, not as a variable a program may discard.

### 2.4 What is proved

A *labelled path* of P′ is a sequence of reducer steps from ι′ in which each step is given a sequence number and the numbers of `emit` steps strictly increase. An ordinary execution is a labelled path numbered 1, 2, 3, …

**Proposition 1 (alignment).** If the derivation under D1 and D2 succeeds with σ′, there is a labelled path of P′ from ι′ to σ′ whose trace is exactly e₁ … e_N, in order, with every intent committed under the recorded declaration. Under (H2) and (H5), an ordinary execution of P′ that receives the same messages, and the same results for its own intents, reaches σ′ up to an injective renaming of handles.

*Proof.* The derivation is the path. Each step is a reducer step of P′. Each receive selected the recorded observation, which the reducer accepted. Each emit produced the recorded intent, field for field, at its recorded sequence. Recorded sequences increase, because a run commits one row per step and at most one intent per row. The declaration clause is the design's byte comparison. For the last sentence, compare the derivation with the same steps numbered 1, 2, 3, …, and let ρ map each recorded handle to the one computed under that numbering. ρ is injective because distinct emits have distinct numbers in both. By induction on steps the two states agree up to ρ. By (H2) a handle is read only by a copy or as the `Operation` operand of an await. Copies commute with ρ. At an await, the ordinary execution receives a result whose operation is the renamed handle, so the match succeeds in one exactly when it does in the other. No branch, payload or schema check reads a handle, so nothing else differs. ∎

The definition of (A) needs this reading of "path". Under the ordinary numbering no path of P′ reaches σ′ when a handle held in σ′ would have had another number, and Theorem 5A.1(4) would apply only to upgrades that change nothing before the last effect. With labelled paths its proof is unchanged: the run continues from σ′ at sequence n + 1, which is larger than every label used so far.

**Proposition 2 (carriage, record part).** The set of admitted, unconsumed observations, the set of consumed requests with no reply, and the set of intents with no consumed result are the same before and after the transition, and P′'s derived path leaves exactly these open.

*Proof.* The three sets are functions of the retained observations, admissions, intents and history rows. A transition writes none of them. By Proposition 1 the path consumes and emits exactly the recorded sequence, so the same functions applied to it give the same sets. ∎

**Data part.** Call an open intent *live* at (P, σ) if some variable that P may still read from σ holds its handle. This is ordinary live-variable analysis, applied to the final state.

**Rule D3.** Every open intent live at (P, σ) is live at (P′, σ′). Otherwise the upgrade is refused.

With D3, every open intent P could still await is one P′ still names. D3 is a check, not a consequence. For replies, no such check is needed: a reply is a message, and Theorem 3 shows that every reply P would still send is sent by P′ to the same address, unless P′ stops first on an effect or fault of its own. What is *not* carried is an obligation that P itself had already abandoned. Phase 5A's (C) asks for those too, so (C) as written is stronger than what the design establishes. Call the weaker condition **(C°)**: Proposition 2's record part and D3. Replies are covered by (R°) of §3. Cursors are P′'s own loop state. They are not obligations to anyone, and (C°) does not mention them.

## 3. The slice check (design §5)

### 3.1 What the sketch claims

"Instructions outside the slice can change freely: they cannot reach a peer." That is Weiser's theorem, and it holds only for executions that terminate. An instruction outside the slice can also *stop* the run. In ALAN stopping is ordinary: an await of an effect whose outcome is unknown blocks until an operator acts.

### 3.2 Counterexamples

In each pair the design's slices are equal, as it defines them, and the peer sees a difference.

| Source residual | Destination residual | What the peer sees | Witness |
| --- | --- | --- | --- |
| `reply` | `fail; reply` | The reply never comes | `TestFailBeforeReplyIsAdmitted`: the model's derived guard admits it, and the reply is dropped |
| `end succeeded` | `end failed` | Another outcome in the terminal notice, and a supervisor may retry | `TestOutcomeIsNotInTheDesignSlice` |
| `reply` | `request e; await e; reply` | The reply waits on e. If e's outcome stays unknown, it never comes | `TestProgressFamily`, kind `design_waits` |
| `await e(h) as r; send r` | `await e(h); await e(h) as r; send r` | The first await consumes the only result. The second blocks forever, and nothing is sent | `TestSecondAwaitIsStarved` |
| (a port used only in the past, schema of 40 bytes) | (the same port, 4 bytes) | A second message on that port was accepted and is now refused, `schema_invalid` | `TestAdmissionDependsOnPastPorts` |

Phase 5A's families missed these because their alphabets have no `fail`, their slice oracle answers every effect, and their explorer deliberately does not charge a run that is blocked on an unknown outcome.

### 3.3 The corrected check

The **outcome slice** S of a residual from its entry instruction is the least set of reachable instructions such that:

- **(S1)** S contains every message `emit`, every message or input `receive`, and every `end`;
- **(S2)** if n ∈ S is control dependent on b, then b ∈ S;
- **(S3)** if n ∈ S reads a variable and a definition of it at d reaches n, then d ∈ S. A receive reads its match operands, an emit reads all its operands, and a `ForEach` cursor is a variable written by `foreach` and `next` and read by `next`. Writes are taken per exit: `next` writes its row variables only when it takes a row, so on the exhausted exit an earlier definition still reaches (`TestExhaustedLoopKeepsOldBinding`);
- **(S4)** if a receive of effect e is in S, so is every reachable receive of effect e.

Control dependence is the usual one (Ferrante, Ottenstein and Warren): n is control dependent on b if n postdominates some successor of b and does not strictly postdominate b, where all `end` instructions lead to one virtual exit.

For an instruction n, obs(n) is the first instruction of S met on a path from n, n included.

**Rule R1 (slices).** There are a bijection φ from S to S′ and an injective renaming β of variables such that φ maps obs(entry) to obs(entry′). For every n ∈ S, φ(n) is the same instruction as n under β, with byte-equal declarations and schemas and the same outcome if it is an `end`. For each way of leaving n (next, branch taken or not, loop row or exhausted), φ maps the obs of that successor of n to the obs of the same successor of φ(n).

**Rule R2 (data).** σ(v) = σ′(β(v)) for every variable or cursor v that S may read before writing it.

**Rule R3 (ports).** P and P′ declare the same receiving ports: the same (local, peer, obligation) keys, each with the same receive schema ID, under semantics with the same generation and list rules.

R1 and R2 are the design's two conditions, made precise and applied to the larger slice. R3 is new.

**Lemma 1.** Under (H1), obs(n) exists and is unique for every reachable n.

*Proof.* It exists because every path is finite up to loops over finite lists, reaches an `end`, and every `end` is in S. For uniqueness it is enough that the obs of the successors of any b ∉ S coincide. Suppose paths from b reach n₁ ≠ n₂ in S with no element of S before them. If both postdominated b, then every path from b to the exit would pass both. On the path that meets n₁ first, n₂ must follow, so n₂ postdominates n₁. By symmetry n₁ postdominates n₂. Two distinct nodes that each reach the exit cannot postdominate each other. So one of them, say n₁, does not postdominate b. Take the path b = u₀, u₁, …, u_r = n₁, and the largest j < r such that n₁ does not postdominate u_j. Then n₁ postdominates the successor u_{j+1} of u_j and does not postdominate u_j, so n₁ is control dependent on u_j. By (S2) u_j ∈ S. But u_j is outside S, being before n₁ on that path. ∎

Let Rel(n) be the variables that some instruction of S reads on a path from n before any redefinition, with writes taken per exit as in (S3).

**Lemma 2.** If n ∉ S, then Rel(m) ⊆ Rel(n) for each successor m, and n writes no variable in Rel(m) on its exit to m. For n ∈ S, β maps Rel(n) onto Rel(φ(n)).

*Proof.* If n wrote v ∈ Rel(m), its definition would reach an instruction of S that reads v, so n ∈ S by (S3). So v is not written at n, and the path from n through m shows v ∈ Rel(n). For the second part, let G be the graph on S whose edges are the obs edges of R1. If v ∈ Rel(n), the path to the reader projects to a path of G with no definition of v. Conversely, a path of G to a reader of v with no definition of v lifts to a path of the program through instructions outside S. None of those defines v with that definition reaching the reader, by (S3). So Rel is determined by G and the operands of S, which φ and β preserve. ∎

### 3.4 Theorem

Fix an environment: a function that, given the events of S so far, either answers the next receive of S or never does. By (H3) and (H4) the same function serves both. Receives outside S may be answered in any way, differently for the two versions.

**Theorem 3 (residual protocol).** Assume (H1) to (H5), D1 and R1 to R3. Run P from σ and P′ from σ′ in the same environment. Let t and t′ be their sequences of events of S.

1. *(Safety) One of t and t′ is a prefix of the other, up to handle renaming.*
2. *(Equality) If neither run stops outside S, then t = t′ up to handle renaming. A run stops outside S if it waits forever at a receive outside S, if a step outside S fails, or if an `end succeeded` fails because the declared outputs do not validate.*

*Proof.* Keep this invariant between positions n of P and n′ of P′: φ(obs(n)) = obs(n′); the states agree on Rel(n) under β, up to a partial injective renaming ρ of handles; and the same events of S have occurred. It holds at the start. The first part is R1. The second is R2, since the variables S may read before writing are Rel(entry). Handles in σ and σ′ are the recorded ones by D1, so ρ starts as the identity.

*A step outside S.* Say P moves from n ∉ S to m. By Lemma 1 obs(m) = obs(n). By Lemma 2, Rel(m) ⊆ Rel(n) and no variable of Rel(m) was written on that exit. The step is not an event of S. So the invariant holds. The same applies to P′.

*A step in S.* By (H1) each run takes finitely many local steps before its next receive, so each run either reaches its next instruction of S or stops outside S. If both reach it, the instructions are n and φ(n). Both read only variables in Rel(n) and Rel(φ(n)), which agree. If the instruction is a receive, the environment gives both the same answer. For an effect result the observation is still unconsumed in both runs: only a receive of the same effect can consume it, and by (S4) all of those are in S, where the two runs have done the same. For a message, the two inboxes agree: by R3 the same messages are admitted, and every message receive is in S. The receive schemas are equal and by (H5) size plays no part, so both accept. If there is no answer, both wait, and t = t′. If the instruction is an emit, the two intents agree except for their IDs, and ρ is extended by that pair. By (H2) no other instruction can tell the difference. If it is an `end`, both runs end with the same outcome, unless the outputs of one do not validate, and then that run has stopped outside S. Otherwise both compute the same values and take the same exit. By R1 the next positions correspond. A variable of Rel after the step was either written by it, with equal values, or was in Rel before and not written by it. Since β is injective, φ(n) does not write β(v) when n does not write v. So the invariant holds.

By induction the two runs produce the same events for as long as neither stops outside S. If one does, its sequence is a prefix of the other's. This is part 1, and part 2 is the case where neither stops. ∎

**Corollary 4 (R°).** *In every environment, the sequences of peer-visible events of P's and P′'s continuations, all peers taken together, are equal if neither version stops outside its slice, and otherwise one is a prefix of the other. While both runs are open, their ports give the same verdict on every message a peer sends.* Call this condition (R°).

The verdict clause stops at the end of either run. A run that has ended refuses every message (`target_closed`), so a version that waits longer before its `end` accepts messages the other refuses (`TestVerdictDependsOnOpenStatus`). An event here is one that x commits. A send that is committed but not yet authorized when the run ends is refused by the store, for either version.

**Why outputs are not in the slice.** `end succeeded` also validates the declared outputs. A terminal notice carries only the outcome, so peers do not see them. Putting them in the slice would refuse every upgrade that changes an answer. Part 2 therefore names failed validation as a stop.

### 3.5 (R°) is weaker than (R), and the difference is a decision

(R) says the event sequences are *equal* under the same responses. Under that reading, `reply` → `request e; await e; reply` is a counterexample whenever e goes unanswered. Phase 5A's guard admits that upgrade, and its paper says a run blocked on an unknown outcome "stays open honestly". So Phase 5A's evidence is for (R°), not for (R).

Making (R) hold literally would mean putting every reachable effect receive in the slice, because an `end` always follows it. Then an upgrade could not add, remove or change any future effect of the run. Almost no agent upgrade survives that.

(R°) promises that the two versions never show peers different things. One can only show less than the other, and only by stopping on an effect or a fault that is its own. That can be either version. If the old version would have waited forever on an effect that the new one dropped, the new one goes further (`TestSourceCanStopFirst`).

## 4. Consequence for Theorem 5A.1

Parts (1) to (4) use only (At), (Δ), (V) and (A). Under D1 and D2 the design supplies (A), read with labelled paths, so under (H1) to (H5) they hold for every upgrade the corrected design would admit. Part (5) uses (C) and (R). The corrected design supplies (C°) and (R°), which give:

> **(5°)** The record of obligations is unchanged. Every open intent the old version could still await is still named by the new one. Under the same responses, the two versions' peer-visible events are the same if neither stops on an effect or a fault of its own, and otherwise those of one are a prefix of those of the other.

So the manuscript's statement that every admitted upgrade satisfies the theorem's hypotheses is not established by the design as written, and with the corrections it holds with (C°), (R°) and (5°) in place of (C), (R) and (5).

## 5. Bounded attack on the corrected check

Objective: falsify Theorem 3 in the branching model with the restrictions of check 2 removed. Effects may stay unanswered, `fail` may appear anywhere, and an effect may be awaited more than once. Budget, fixed before the run: length 5, one pass. `PROGEVO_PROGRESS_MAXLEN=5 PROGEVO_PROGRESS_OUT=progress-5.json go test -run TestProgressFamily ./research/programevolution`. Report: [`progress-5.json`](progress-5.json).

4,077 programs, 2,436,218 residual pairs whose recorded effect past is the same:

| | Design's slice (§5) | Outcome slice (§3.3) |
| --- | ---: | ---: |
| Accepted | 871,214 | 505,625 |
| Peer-visible events diverge | **261,822** | **0** |
| One side falls behind without an await outside the slice | **3,636** | **0** |
| One side falls behind at an await outside the slice (allowed by part 2) | 218,198 | 145,652 |

A pair can be counted in more than one row.

This is bounded evidence, and it does not test (S3) beyond effect results, R2, R3, loops or handles. The model has none of those. The proof does not rely on it.

## 6. What is not covered

- The corrected rules are not implemented anywhere, and the slice construction for real programs is not built.
- (H2) to (H5) are hypotheses. (H2) could be checked statically. (H5) can be checked for the past but not for the future. (H3) and (H4) concern the environment and cannot be checked by the store.
- Composition members, open invocations, changed resource envelopes, protocol changes and several stores stay out of scope, as in the design.
- The rules only ever refuse more upgrades than the design did. How many real upgrades they refuse is not measured.

## 7. Agent review

**Round 1, blind.** A separate AI agent reviewed Theorem 5A.1, Propositions 1 and 2, both lemmas, Theorem 3, Corollary 4 and §4. It was not told what the author suspected, and was asked to try counterexamples against the executor and the compiler. It is the same kind of model as the author, so the two may share blind spots. It confirmed Theorem 5A.1 (1) to (4), Propositions 1 and 2, Lemmas 1 and 2, and every counterexample above. It raised four blocking findings. All were reproduced here and accepted:

| Finding | Counterexample | Repair |
| --- | --- | --- |
| (5°) and §3.5 said only the *new* version can fall behind | `request e; await e; send q` → `send q`, e unanswered (`TestSourceCanStopFirst`) | Both now state the symmetric guarantee that Theorem 3 gives |
| Theorem 3 failed at the data limit: an oversized message is skipped, not failed | `TestSizeLimitChangesSelection` | Hypothesis (H5) |
| Corollary 4 claimed equal verdicts even after one run has ended | `TestVerdictDependsOnOpenStatus` | Limited to the time both runs are open |
| **Theorem 5A.1 (5) is false with two or more peers** when (R) compares each peer's projections separately | `send q2; receive q1` → `receive q1; send q2`, where q2's message is what makes q1 answer. Each peer's projection is unchanged, and all three runs deadlock (`TestPerPeerProjectionsForgetOrder`) | (R) now compares the joint sequence of peer-visible events, in the paper §7.1 and in the manuscript's Definition 6.9 |

The bounded results of Phase 5A are not affected by the last one: that model has one peer. Among the nonblocking points, the review showed that a loop's row binding survives an exhausted exit (now in S3) and that the runner's order of selection depends on step counts (now in H4).

**Verification of the repairs.** A second agent checked only the repaired claims and what depends on them. It found all four fixed and no new error. Its wording points are applied.

**Disposition: COMPLETE.** Both sketches are falsified as written, and corrected forms are proved under (H1) to (H5).

## 8. The maintainer's decision

On 2026-12-22 at 18:23 UTC the maintainer chose (R°) over literal (R) as the design's target (§3.5), with rules D1 to D3 and R1 to R3 added to the [production design](04-production-design.md) (§4.2, §4.3, §4.5 and §5 there; Sprints I145). No implementation is authorized. A static check for (H2) was not part of that decision, so (H2) stays an assumption.
