# Phase 5A production design: upgrading an open run within one store

Status: **proposed design, revised after review** (Sprints I122; revised under I130, 2026-12-21, and I145, 2026-12-22). It applies the maintainer's decisions of 2026-12-21 13:16 UTC and 2026-12-22 18:23 UTC, summarized in §14. The second decision accepts the weaker guarantee of §4.5 as the design's target and adopts rules D1 to D3 and R1 to R3. The design also applies the results of the bounded checks ([05-proof-checks.md](05-proof-checks.md)) and of the proof attempts ([06-proofs.md](06-proofs.md)). The first version of this design is in the history of research PR #125. It answers the maintainer's approval of 2026-12-21 13:03 UTC: advance Phase 5A to a production design for single-store, protocol-preserving upgrades, design only. Nothing here is implemented, and nothing here assigns a format number, a registry entry, a public API or a command. Base: `alan-research` `cc10badf` (executor facts) and the Phase 5A results in this directory ([paper](00-paper.md), [invariants](01-invariants.md), [decision](02-decision.md), [synthesis](03-synthesis.md)). The draft conformance proposal it refers to is alan PR #109 (`docs/conformance-vectors.md`, unmerged).

**Scope.** Runs of one store, upgraded one at a time, where the upgrade never shows a peer anything that conflicts with the old version. That is condition (R°) of §4.5, not the equality that (R) of Theorem 5A.1 asks for.

**Out of scope, as directed.** Cross-store upgrades, protocol-changing migrations (including atomic group upgrades that change a protocol between runs), implementation, and any change to `alan`.

**How this was checked.** By reading the executor and the Phase 5A records, and by the two bounded checks in [05-proof-checks.md](05-proof-checks.md). Check 1 covers derived transitions in the Phase 5A family at length 5. Check 2 covers the peer-slice check against an oracle for (R) in a branching family at length 6. The checks found three gaps in what a derivation must check, closed by rules in §4.1 and §4.2, and found that derivation does not establish (R) on its own. The two arguments they tested were later found false as first written, on programs the bounded families cannot express. This version states the corrected rules. Their proofs are in [06-proofs.md](06-proofs.md), under hypotheses H1 to H5 (§4.5). Separate AI agents reviewed them. No human expert has, and they are not machine-checked.

## 1. The design in brief

1. **A run's identity does not change.** It stays `(subject, generation)`. The version a run executes becomes part of its *history*: an append-only sequence of transition records. The version in force at any position is determined by that sequence (§3).
2. **The destination state is derived, not written.** There are no developer-written state migrations. The destination state is what the destination program reaches when it is re-executed over the run's own retained past. That past consists of:
   - the same recorded initial projection;
   - the same consumed observations and the same intents, as one sequence in the recorded order;
   - identical inputs and identical IDs for every intent;
   - the same refusals of program-dependent admissions.

   If re-execution cannot reproduce that past, the upgrade is refused, and refusal is an intended outcome. This one mechanism establishes alignment (A), with the order kept, and determinism (Δ). With one more check on open intents (rule D3) it gives the weaker form of carriage, (C°) (§4).
3. **The residual protocol is checked statically, and the check may refuse.** The outcome slices of the two residual programs are compared. The check is sound for (R°) under H1 to H5, and incomplete: when it cannot prove (R°), the upgrade is refused. Incompleteness costs availability, never safety (§5).
4. **One commit.** The guard is evaluated and the transition record written in one owner transaction, fenced by the owner epoch like any other commit (§6).
5. **Replay re-derives every transition.** It re-executes the destination over the retained past and compares the result with the recorded state, so it verifies the transition instead of trusting it. It attributes every step and admission to the version in force at its position (§7).
6. **Every version a history refers to is retained for as long as that history is.** Garbage collection of program versions is not proposed (§9).

## 2. Why a derived transition instead of a migration function

Phase 5A modeled a transition as a retained migration μ from the source state to a destination state, and found that (A), (R) and (C) are each needed. Checking (A) and (C) for an arbitrary μ requires knowing which variables of the source state hold obligations, for example which variable addresses an owed reply. ALAN keeps those as plain data (Phase 5A §2), so no general check can find them. A developer-written μ can silently drop one (witness 6.3).

A derived transition avoids the question. Let e₁ … e_N be x's consumed observations (the `selected_observation` of each history row) and committed intents, merged into one sequence in history order. Start the destination program P′ from ι′, the run's recorded initial projection (§4.1), and step it, letting each step that selects an observation or emits an intent take the next event in the sequence. The derivation succeeds, giving σ′, if P′:

- produces exactly e₁ … e_N, in that order (rule D2, §4.2);
- finds each observation eligible under its own match and receive schema;
- emits each intent equal to the recorded one in every field, ID included, when the step is evaluated at the recorded sequence (rule D1, §4.2), and under the same declaration;
- would refuse every program-dependent admission the record shows refused (§4.1);
- is still open, and its next step would need an observation or emit an intent beyond e_N. σ′ is the state at the first such point.

Otherwise the upgrade is refused with the first point of disagreement.

σ′ is then, by construction, a state that P′ reaches from its own initial state with the run's own past. That is alignment with the identity permutation. Up to the spelling of its intent IDs, it is the state a fresh P′ run would be in if it had received exactly the same messages and effect results (06, Proposition 1). Every obligation that σ′ names, such as an owed reply, an open intent awaited by a later receive, or an open `ForEach` cursor, is one P′ created for itself, in P′'s own variables and instruction indices. No remapping is needed. P′ may also have discarded a name, which rule D3 checks (§4.3). Deriving the state disposes of two open items from Phase 5A §9: cursors keyed by instruction index, and reply addressing kept in data.

**What it gives up.** A derived transition cannot align a past that P′ would only reproduce in a different order. Phase 5A's (A) allows a permutation of the completed prefix. Those upgrades are refused (§4.4). It also cannot invent data that P′ needs and the past never supplied. The derivation starts from the run's recorded initial projection itself (§4.1). A P′ that needs an input the run was never started with cannot be reached from the recorded start, and the upgrade is refused. In the Phase 5A family, the derived rule refused no upgrade point that the permutation-tolerant guard admitted (check 1). Branching programs were not measured for this.

## 3. Version history as part of execution history

### 3.1 Identity stays `(subject, generation)`

Messages, intents, observations, admissions, permissions, adapter attempts, dispatch gates, releases, adoptions and peer settlements all refer to a run by `(subject, generation)`. Making the program version part of the run's identity would make each upgrade a new identity. Every one of those references would then point at a run that no longer executes. That is witness 5.7b in another form, and it would also break Phase 4I's rule that "admitted" stays true. So the version is not identity. It is history: the pair (run, position) determines the version.

### 3.2 `runs.program_id` stays the first version and is never updated

The admission log's `run` record digests `runs.program_id` and `runs.initial` (`admission.go`, `admissionDigest`, case `run`). An `UPDATE` of `program_id` would make Replay report the run record as tampered. So `program_id` keeps the run's first version, P₀. The current version is derived from the transition records. `runs.projection` and `runs.sequence` are already a mutable cache that Replay recomputes. They keep that role.

### 3.3 The transition record

A new append-only record, one row per transition. In outline, not as a format:

| Field | Meaning |
| --- | --- |
| run | `(subject, generation)` |
| after | The history sequence n it follows. It applies to the state after row n and before row n+1 |
| ordinal | 0, 1, … for several transitions at the same n (v1 → v2 → v3 with no step between, witness 8.8) |
| from, to | Content-addressed program identities. `from` must equal the version in force at (n, ordinal) |
| carried | The observation IDs admitted to x and unconsumed at the transition |
| guard | The guard's profile version and its verdicts (§4, §5), so Replay can rerun the same guard |
| successor | σ′ |
| epoch | The owner epoch of the commit |

The record is written in the same transaction as the update to the `runs.projection` cache. When the store keeps an admission log, the record must be covered by it, which needs a new record kind. That is format work and is left to implementation (§11).

### 3.4 Attribution of steps and admissions (INV-V1)

- **History row at sequence s.** The version in force is the `to` of the last transition with `after < s`, or P₀ if there is none. The total order of a run's commits makes this unambiguous.
- **Accepted admission of an observation o to x.** o was validated against the version in force when it was admitted. The executor keeps no time order between an admission and a history row, and the admission log keeps one only when it is enabled. The `carried` set supplies the order without either. Take the first transition t of x, in order, such that o was consumed at or before t's `after`, or o is in t's `carried`. Then o was admitted before t and after the transition preceding t, so it belongs to the version in force just before t. If no transition qualifies, o was admitted after the last transition and belongs to the current version. Each accepted admission therefore has exactly one version, and Replay rechecks it against that version (INV-R3).
- **Refused admissions** are not rechecked against a program today (`messages.go` checks only that the refusal reason is a known one), so they need no attribution.

## 4. The guard, part 1: alignment, carriage and determinism by derivation

### 4.1 Preconditions (all mechanical; each refusal is a named reason)

- The caller holds the owner epoch, and x is open.
- Source and destination both carry author metadata. Without it no receive schema or effect declaration exists to compare.
- The destination is retained and content-addressed in the store. A program admitted with Phase 4F template admission qualifies. The destination's semantics is supported by the store's binding.
- ι′ is x's recorded initial projection, `runs.initial`, unchanged, and it validates under P′ (`validateAuthorInitial`, `validateProjection`). A host-supplied or edited start would give reachability from a start the record does not contain, which is only compatibility ([05-proof-checks.md](05-proof-checks.md) §2, gap 1).
- Every refused admission to x of the current generation whose reason depends on the program (today `schema_invalid`) is also refused under P′: `authorAdmissionValid(P′, d)` is false. Otherwise P′'s history would hold an admission that the record does not (gap 2).
- x is not a composition member and has no open invocation. Composition binding is computed per program (`boundCompositionProgram`), and remapping it is outside this scope.
- The destination declares the same resource envelope, ceilings and lifecycle permissions as the source. Raising or lowering an envelope across a transition is unstudied (Phase 5A §9).
- σ′ fits the store's limits.

### 4.2 Derivation (establishes A and Δ)

Run P′ as in §2. Matching rules:

- **Recorded sequence (rule D1).** An `emit` step is evaluated at the recorded sequence of the intent it must match, and the resulting intent must equal the recorded one in every field, ID included. An intent's ID contains the sequence of the step that committed it. If P′ numbered its own steps, one extra local step before a request would give another ID, and P′ would wait forever for a result the store already has. The reducer uses the sequence only to label the intent, so it is unchanged.
- **One merged order (rule D2).** Observations and intents are matched as the single sequence e₁ … e_N, event by event, not as two lists. Two lists would let P′ consume an answer before it asked the question.
- **Observations** are matched exactly, by ID and order. Each must be eligible under P′'s match operands and must validate against P′'s receive schema at that position. This is the check the executor already applies at every receive.
- **Effect intents** (adapters, invocations) are matched on identity, on the effect's declaration and on payload. The destination's declaration under that effect name must be byte-identical to the source's: capability, input schema and output schema. This gives INV-E3 for every open intent mechanically. The payload the destination computes must equal the recorded one under the protocol's value equality, which is the byte equality of the canonical encoding. A recorded result was produced for the recorded input. It is not a result for another input, so a derivation with a different input would not be a path of P′ (gap 3; decision 2).
- **Messages to peers** (sends and replies) are matched on identity and payload, for the same reason: a peer has already acted on what the source sent.
- **Eligibility is judged as of each step.** A consumed observation was eligible when it was consumed. The derivation does not refuse it because of a release recorded later (`supersededByRelease` reads current release records, so the derivation must read them as of the step).

Determinism (Δ) holds because the derivation is the existing reducer applied to retained inputs: the run's observations, its intents, ι′ and P′.

### 4.3 Carriage: what the derivation gives, and rule D3

**Record part.** The admitted and unconsumed observations, the requests consumed and not answered, and the intents with no consumed result are functions of retained rows. A transition writes none of those rows, and by D2 the derived path leaves exactly the same ones open (06, Proposition 2).

**Data part.** The derivation does not show that σ′ still *names* what is open. P′ can request an effect and then overwrite the variable that holds the intent's ID. The intent stays open in the store, and P′ can never consume its result. So one more check is needed.

**Rule D3.** An open intent is *live* at a program and state if some variable the program may still read holds its ID. Every open intent live at (P, σ) must be live at (P′, σ′). Otherwise the upgrade is refused. This is ordinary live-variable analysis.

Replies need no such rule. A reply is a message, so the slice check covers it: P′ sends every reply P would still send, to the same address, unless one of the two stops first (§5).

**The condition obtained, (C°).** The record part, and D3. It is weaker than (C) of Theorem 5A.1, which also asks P′ to carry obligations that P itself had already abandoned.

**Bounded check 1.** Across 754,912 scenarios of the length-5 family, the derived guard admitted 15,140. In none of them did the recomputed obligations differ from the run's actual obligations, and no invariant was violated ([05-proof-checks.md](05-proof-checks.md) §1). The family is straight-line, has no local steps, and stores a reply obligation as a record and not as a variable, so it could not show the need for D1 or D3.

### 4.4 Production admission and Theorem 5A.1

Theorem 5A.1 (Theorem 6.10 in the manuscript) states sufficient conditions. It is not the admission rule. On the past, production is stricter than the theorem. On the future, it relies on conditions weaker than (R) and (C), so what it guarantees is §4.5 and not the theorem's part (5). The places where it is stricter:

| Theorem allows | Production requires | Why |
| --- | --- | --- |
| Alignment up to a permutation of the completed prefix | The recorded order exactly | Exact re-execution is mechanical. A permutation needs a supplied ordering, which is external evidence |
| Any retained, deterministic migration μ that carries obligations | No migration: the state is derived | Carriage cannot be checked for an arbitrary μ, because obligations live in plain data (decision 1) |
| Past intents equal in effect site and declaration; their inputs may differ | Inputs equal too | A result obtained for one input is not a result for another. Recording a difference establishes provenance, not equivalence (decision 2) |
| Any reachable initial state of P′ | The run's recorded start, unchanged | Reachability from a chosen start is only compatibility (gap 1) |
| Peer behavior as a semantic condition | The outcome-slice check, which is incomplete | Whether peer behavior is kept is not decidable by inspection in general. The check refuses what it cannot prove (§5) |
| No condition on past refusals | Program-dependent refusals re-checked | Otherwise P′'s history would differ from the record (gap 2) |

**Permissive divergence, a separate research question.** Could an effect's past input differ between versions and the recorded result still count? A capability-specific equivalence relation could justify it, for example when two prompts are declared equivalent for a given model. So could an explicit effect contract that says which input differences preserve the meaning of a result. This is recorded as an open question. It is not part of the production scope, and nothing here investigates it.

### 4.5 The guarantee

This is the design's target, accepted by the maintainer on 2026-12-22 (§14). For every upgrade the guard admits, under H1 to H5:

- **Parts (1) to (4) of Theorem 5A.1 hold.** History, effects and unknown outcomes are untouched, Replay reconstructs every row, and the run's trace is one the new version could have produced. In (A), a path's steps may carry any increasing sequence numbers (D1).
- **(C°)** The record of obligations is unchanged, and every open intent the old version could still await is still named by the new one (§4.3).
- **(R°)** Under the same responses, the two versions' peer-visible events, all peers taken together, are the same if neither version stops on an effect or a fault of its own. Otherwise those of one are a prefix of those of the other. While both runs are open, their ports give the same verdict on every message a peer sends (06, Corollary 4).

**What a peer can notice.** It never sees a message from the new version that conflicts with what the old one would have sent. It may see less, or wait longer. If the new version adds a model call before a reply and that call's outcome stays unknown, the reply waits until an operator acts. It can also be the old version that would have stopped first.

**Why not exact equality.** (R) as equality would put every future effect of the run in the slice. The guard would then refuse any upgrade that adds, removes or changes a later model or tool call, which is almost every useful agent upgrade.

**Hypotheses.** The full statements are in [06-proofs.md](06-proofs.md) §1.

| | Hypothesis | Status in this design |
| --- | --- | --- |
| H1 | Control goes forward, the only loops are `ForEach`, and every path ends in `end` | Enforced by the executor and the compiler for compiled author programs |
| H2 | An intent's ID is used only to await its result: never compared, sent, output or checked against a schema | **Assumed.** Neither the compiler nor the guard enforces it. A dataflow check could, and is not part of the adopted rules |
| H3 | Responses and peer messages do not depend on effects outside the slice | **Assumed.** The store cannot check it |
| H4 | Responses do not depend on how intent IDs are spelled | **Assumed.** The shipped runner offers observations in sorted ID order, so two runs may be offered the same messages in different orders. Both orders are legal for both versions |
| H5 | No store size limit is reached in either run | **Assumed** for the future. An oversized receive is skipped, not failed, so it can change which message is consumed |

## 5. The guard, part 2: the outcome slice

(R°) is a property of the future, so re-execution cannot check it. It is checked by comparing slices of the two residual programs, from σ's PC in P and from σ′'s PC in P′.

**The outcome slice** S of a residual is the least set of reachable instructions such that:

- **(S1)** S contains every message `emit`, every message or input `receive`, and every `end`;
- **(S2)** if an instruction in S is control dependent on b, then b is in S;
- **(S3)** if an instruction in S reads a variable and a definition of it reaches that read, then the definition is in S. Writes are taken per exit: a loop's `next` writes its row variables only when it takes a row;
- **(S4)** if a receive of effect e is in S, so is every reachable receive of effect e.

For an instruction n, obs(n) is the first instruction of S met on a path from n, n included. It is unique (06, Lemma 1).

The upgrade is refused unless all three rules hold:

- **Rule R1 (slices).** There are a bijection φ from S to S′ and an injective renaming β of variables, with φ(obs(entry)) = obs(entry′). For every n in S, φ(n) is the same instruction as n under β, with byte-equal declarations and schemas, and the same outcome if it is an `end`. For each way of leaving n, φ maps the obs of that successor to the obs of the same successor of φ(n).
- **Rule R2 (data).** σ(v) = σ′(β(v)) for every variable or cursor v that S may read before writing it.
- **Rule R3 (ports).** P and P′ declare the same receiving ports: the same (local, peer, obligation) keys, each with the same receive schema ID, under semantics with the same generation and list rules.

**Soundness.** Under H1 to H5, D1 and R1 to R3, (R°) holds (06, Theorem 3 and Corollary 4). Instructions outside the slice can change freely. They cannot change what a peer is shown, but they can stop the run, which is why the guarantee is (R°) and not (R).

**What the first version of this check missed.** Its slice left out instructions that can stop a run without feeding a peer-visible one, the terminal outcome, a second await that takes the only result, and the schemas of ports used only in the past. Declared outputs are deliberately left out of the slice too. A terminal notice carries only the outcome, and including outputs would refuse every upgrade that changes an answer. A failed output validation therefore counts as a stop.

**Incompleteness and its cost.** The check refuses upgrades that keep the protocol in ways it cannot see. It also refuses any upgrade that changes an effect whose result decides what a peer is sent. An agent whose model call decides which run to message is an example: changing that call's prompt changes the slice. That is a real limit on which agent upgrades the first scope accepts. It is also exactly the case where the peer's protocol could change. How many real upgrades the guard refuses is not measured.

**Straight-line comparison.** The Phase 5A model compares the two sequences of peer-visible instructions in order. **That comparison must not be used where programs branch.** In check 2 it accepted 501,988 residual pairs whose peer protocol differs.

**Bounded evidence.** In a branching family where effects may stay unanswered (2,436,218 residual pairs at length up to 5), the first version's slice accepted 261,822 pairs whose peer-visible events diverge. The outcome slice accepted 505,625 pairs, and none diverged (06 §5). That family does not test R2, R3, loops, or (S3) beyond effect results. Check 2 tested the first version's slice with every effect answered, and refused 37.8% of the pairs that keep the protocol ([05-proof-checks.md](05-proof-checks.md) §3). That figure does not carry over to the outcome slice.

**Derivation does not give (R°).** In check 1, the derived guard without a check on the future admitted 31,154 scenarios, and 11,198 of them violated an invariant. Derivation establishes the past only.

## 6. Atomic retention and application (At)

The upgrade is one owner transaction:

1. Check the owner epoch. The executor already fails a stale owner with `ErrStale`.
2. Read x's history, observations and intents, and the destination program.
3. Run the preconditions, the derivation (D1, D2), the liveness check (D3) and the slice check (R1 to R3).
4. Insert the transition record and update `runs.projection` and `runs.sequence`. Add the admission-log record if the store keeps one.
5. Commit.

**Crash points.** There are two: before the commit, when nothing happened, and after it, when the transition is complete. No partial state exists for a restart to find, so 5.5 and 5.6b cannot occur. Two-phase "request now, apply later" is not offered. A request to upgrade is not durable state. An operator who wants an upgrade to happen later retries the operation, and each attempt evaluates the guard on the state it commits against, so 5.4 cannot occur.

**Races.** A message admission, an adapter result, a release, an adoption and the run's own next step are each separate commits under the single writer, so each is ordered entirely before or entirely after the transition. The guard reads the state of its own transaction. A message admitted after the transition is validated against P′. A message admitted before it is in `carried` and was validated against the source. The derivation covers the messages P consumed, and rules R1 and R3 keep the same receives and receive schemas for those still waiting.

**Retained artifacts.** P′ is content-addressed and retained before the transaction. Template admission, or the program table on store creation, already does this. ι′ is the run's own recorded start. No developer code runs, so there is no host-language migration to retain.

## 7. Replay and recovery across successive upgrades

**Replay.** For each run, walk history rows and transition records in `(after, ordinal)` order, keeping the version in force:

- an ordinary row at s is recomputed with δ of the version in force (Theorem 6.6 Part I's step, under (V));
- a transition record is checked by:
  - checking that `from` equals the version in force;
  - re-running the derivation of §2 from the run's recorded start over the history up to `after`;
  - comparing the result with `successor`;
  - comparing the observation set it leaves unconsumed with `carried`;
  - re-checking the run's program-dependent refusals against `to`;
  - re-running the liveness check (D3) and the slice check (R1 to R3);
- each accepted admission is rechecked against the version §3.4 attributes to it.

Replay dispatches nothing and writes nothing, as now. Both re-executing and comparing are needed (Phase 5A §8.4). Here re-execution is the existing reducer, so the comparison is like the one Replay already makes for every history row.

**Successive upgrades.** v1 → v2 at n, then v2 → v3 at m: the second derivation re-executes v3 over the whole past 1 … m, which includes the steps v2 ran. Alignment is then relative to the whole accumulated past, which is what Theorem 5A.1(4)'s induction needs. Several transitions at the same n are ordered by `ordinal`, and each one's `from` is the previous one's `to`.

**Cost.** Each derivation re-executes the run's history. A run with T transitions and H rows costs Replay O(T·H) reducer steps, against O(H) today. For long-lived runs that are upgraded often, this is the main cost of the design. A checkpoint that let Replay skip re-deriving early transitions would weaken what Replay verifies, and it is not proposed.

**Recovery.** There is no in-progress transition to recover (§6). A restarted owner reads the version in force from the records and continues. Theorem 6.6 Parts II and III are unchanged: a transition writes no effect record, and no recovery path reads a version from anywhere but the records.

**Retry on the current version (INV-V2).** Today a retry starts generation g+1 from the root program and the root's initial projection (`lifecycle.go`). A retry of an upgraded subject would start from the version in force at the end of g, with the root's recorded initial projection, which must validate under that version, or the retry is refused. That version is recorded in the retry's `run_origins` descriptor, so g+1's `runs.program_id` names the version that actually runs. Retrying on the root program, as today, would need to be an explicit choice recorded in the retry decision.

## 8. Peer conversations, outstanding obligations and in-flight effects

| Kind | Where it lives today | How it survives a transition |
| --- | --- | --- |
| Message admitted, unconsumed | `observations` with no `consumed_sequence` | Stays a row; listed in `carried`; must be eligible and schema-valid where P′ receives it (derivation for the past, slice check for the future) |
| Reply owed to a request | The request was consumed, and data holds its source | P′ consumed the same request, and the reply and the data that addresses it are in the outcome slice (§5, R2) |
| Request sent to a peer, reply awaited | An intent, and a later receive | Same intent ID (D1); the awaiting receive is in the outcome slice |
| Adapter intent committed, authorized, in flight | `intents`, `adapter_attempts`, `dispatch_gates` | No record touched; P′ emitted the same intent with the same declaration, and still names it if the source could await it (D3); dispatch continues independently of the transition |
| Unknown outcome | gate without result | Unchanged; if P′ awaits it, P′ blocks as the source would (witness 7.3); release and adoption apply as before |
| Known result, unconsumed | `adapter_results` and an observation | An observation like any other: carried, and received under the same declaration (7.2) |
| Released unknown, late result | `unknown_releases`, `late_results` | Records unchanged; the release observation is received under the same declaration |
| Peer adoption (Phase 4I) | `peer_adoptions` and an observation | As a released unknown: the adopted answer is an observation for an intent whose declaration P′ keeps |
| Terminal-notice await (supervisor) | Observation of a terminal outcome | Compiled author programs contain no such receive, so there is none to carry. A program form that had one would need it in the slice, and the proofs do not cover it |
| Open `ForEach` cursor | `Projection.Cursors`, keyed by instruction index | P′'s own cursor, rebuilt by the derivation (§2) |

## 9. Historical reachability, evidence, retention and availability

### 9.1 What establishes historical reachability

Under a derived transition, reachability is not argued but *constructed*. The derivation is a path of P′ from ι′ that reproduces the run's retained past, and the transition record contains everything needed to build that path again. The evidence is the run's own retained history and P′. Nothing is taken on the developer's word: the start, the observations, the intents with their inputs and the refusals are all the record's own. [05-proof-checks.md](05-proof-checks.md) §2 gives the argument that this is reachability and not only compatibility. It names three gaps in the first version of this design, now closed. It also covers what reachability still rests on: the store's commit rule accepts any eligible observation, and eligibility is judged as of each step.

### 9.2 What can realistically be verified

| Property | Verified by | When |
| --- | --- | --- |
| P′ reaches σ′ with the run's past (A, exact order) | Re-execution | At commit, and again on every Replay |
| Every open intent keeps its declaration (A) | Byte comparison of declarations | Same |
| Obligations carried (C°) | Retained rows, and the liveness check D3 (§4.3) | Same |
| σ′ is a function of retained data (Δ) | Re-execution and comparison | Replay |
| Peers never see conflicting behavior (R°) | Rules R1 to R3 (§5), under H1 to H5 | At commit and on Replay |
| Hypotheses H2 to H5 (§4.5) | Nothing in this design | Not verified |
| The transition was atomic (At) | Not directly verifiable after the fact. Replay checks that no state disagrees with the records (INV-C2) | Replay |
| Each step and admission belongs to one version (V) | Attribution rule (§3.4) | Replay |
| Programs and records not altered | Content addresses; the admission-log chain where present | Replay |
| The world reacted to v2's effects as v2 expected | Nothing | Never: outside the store |

### 9.3 Retention and garbage collection

The store is append-only today. No executor code deletes from any table, and no program is ever removed. This design keeps that. Every version a transition names as `from` or `to`, and P₀, must remain retained for as long as any history that refers to it is retained, because Replay recomputes every row and every transition with the version in force. Versions are content-addressed, so many runs on the same version share one row, and the cost is one copy per distinct version.

**Requirement (decision 3).** Every program version needed to verify, replay, recover or audit retained execution history must stay available, immutable and content-addressed. That includes:

- P₀ of each run;
- every `from` and `to` of a transition;
- the version a retry decision names;
- the version against which each retained admission was validated.

**Policy for the initial implementation: no garbage collection of program versions.** This is a conservative policy, not a protocol invariant. The specification must not promise permanent retention. It must promise availability for as long as something depends on the version.

**When a version could be reclaimed.** A later design may reclaim a version only when it can show that nothing depends on it:

1. No retained history row, transition, admission or retry decision is attributed to it. Otherwise Replay could not recompute that row.
2. No open run has it in force, and no retry could start on it. Otherwise recovery or retry would need it.
3. No carried or future admission is validated against it.
4. No audit guarantee is stated in terms of recomputing that history.

**Reconciliation with Phase 4J (decision D3).** Phase 4J separated fence reclamation from history compaction: history preserves evidence of execution, fences restrict future execution, and compaction never authorizes reclamation by itself. Program versions fall on both sides of that line:

- *As evidence*, a version is needed for as long as history attributed to it is kept and verified by recomputation (condition 1). If a later design compacts history, the same rule applies as for fences. Compaction may be the moment to evaluate reclamation, but it does not authorize it. A version can go only when the history it explains is gone, or is verified another way.
- *As a restriction on future execution*, a version is needed for as long as a run, a retry or an admission can still depend on it (conditions 2 and 3). Like a fence, that need is independent of compaction.

Verifying a compacted prefix "another way", for example against a retained digest or an `admission_anchors` anchor instead of by recomputation, would weaken what Theorem 6.6 Part I promises for that prefix. That needs its own decision. None of this is proposed now.

**Availability.** A missing or altered version makes Replay fail closed, as `loadProgram` does now: an altered program fails its hash check, and a missing one fails the read. (A missing row may surface as a read error rather than `ErrCorrupt`, the same deferred finding the conformance proposal records for a deleted intent row.) A run whose versions are all present stays fully replayable whether or not any transition happened.

## 10. Compatibility with existing guarantees

| Guarantee | Effect of the design |
| --- | --- |
| Durability, Theorem 6.6 Part I | Extended: Replay's induction gains the transition case (§7), as Theorem 5A.1(2) |
| Theorem 6.6 Parts II and III, effects stay honest | Unchanged: a transition writes no intent, attempt, gate, result, receipt, release, adoption or settlement; nothing is re-sent; no unknown changes (Theorem 5A.1(3)) |
| Single trusted writer (W) and epoch fencing | The transition is an owner commit, fenced like any other; a stale owner gets `ErrStale` |
| Input fence (`alan/input-fence`) | Unaffected: it is an admission to a reserved subject, independent of any run's program |
| Peer fence (refused admission in the unique slot, Phase 4I) | Unaffected: refusals are not program-relative in Replay (§3.4) |
| Phase 4I "admitted stays true" | Kept: no admitted observation is removed (Theorem 5A.1(1)); R1 and R3 keep the receives and schemas for it (witness 8.5) |
| Adoption and release (Phases 4E, 4I) | Unchanged records; the adopted or released observation is received under the same declaration (§8) |
| Admission-log chain | Needs a transition record kind, or Replay's coverage check cannot see the transition. Format work, deferred to implementation |
| List segments (ALN-119 default) | Unaffected: they store history rows; the derivation reads rows through the same read path, so the completeness check on chained reads applies |
| Template admission (Phase 4F) | Reused to admit P′. A template still binds only new runs; a transition is a separate operation |
| Lifecycle (retry, cancel, retire) | Retry changes as in §7. Cancel and retire are unchanged |
| Composition and invocation | Excluded by precondition (§4.1) |
| Store formats | A new record and a new admission-log kind are needed, so a format change. No number is assigned here |

## 11. Theorem 5A.1's assumptions: mechanical, evidence, or assumed

| Assumption | Classification in this design | How |
| --- | --- | --- |
| (A) alignment, exact order, as historical reachability | **Mechanical** | Derivation from the recorded start, with identical inputs and re-checked refusals (§4.1, §4.2). Reachability, not compatibility, rests on the selection argument in [05](05-proof-checks.md) §2 |
| (A) alignment up to a permutation | **External evidence, mechanically checkable** | A developer-supplied ordering, checked by re-execution. Not in scope |
| (A) declaration clause | **Mechanical** | Byte equality of effect declarations |
| (R) residual protocol | **Not supplied.** The design supplies the weaker (R°), mechanically and incompletely | Rules R1 to R3 (§5), proved under H1 to H5. What the check cannot prove is refused. Derivation does not supply it (check 1) |
| "The same environmental responses" | **Assumption** (H3, H4) | A new effect outside the slice can change the world that a later call reads. The store cannot see that |
| (C) carriage | **Not supplied.** The design supplies the weaker (C°), mechanically | Retained rows and rule D3 (§4.3). With a developer-written migration it would need external evidence, which is why those are excluded (decision 1) |
| Intent IDs are opaque to programs (H2) | **Assumption**, statically checkable, no check adopted | §4.5 |
| No size limit is reached (H5) | **Assumption** for the future | §4.5 |
| (Δ) determinism | **Mechanical** | The reducer over retained inputs |
| (At) atomicity | **Mechanical** at commit; after the fact only consistency is checkable (§9.2) | One owner transaction |
| (V) version-indexed record | **Mechanical** | Transition records and the attribution rule (§3) |
| The start state | **Mechanical** | ι′ is the recorded start, unchanged (§4.1) |
| Single trusted writer (W) | **Assumption**, as for Theorem 6.6 | |
| Fixed semantics binding; reducer determinism | **Assumption**, tested, as for Theorem 6.6 | |
| Content addresses are collision resistant | **Assumption** (SHA-256), as for every program identity | |
| Theorem 6.6 Parts II and III obligations | **Remain open**, untouched by a transition | |
| The arguments for (C°) and (R°) | **Proved in prose** under H1 to H5, reviewed by AI agents only, not machine-checked | [06-proofs.md](06-proofs.md) |

## 12. Bounded checks (done)

Both checks this section proposed were authorized and run. Results are in [05-proof-checks.md](05-proof-checks.md):

1. **Derived transitions in the length-5 family.** No violation and no obligation mismatch in 15,140 admitted scenarios. They admitted exactly the upgrade points the Phase 5A minimal guard admits. Without (R), there were 11,198 violations.
2. **The peer-slice check in a branching family at length 6.** No unsound acceptance in 6,814,024 residual pairs. 37.8% of the pairs that keep the protocol were refused. The Phase 5A straight-line comparison is unsound once programs branch.

A third bounded check, of the outcome slice in a family where effects may stay unanswered, is in [06-proofs.md](06-proofs.md) §5. It found no divergence in 505,625 accepted pairs.

Still untested before any implementation: branches on message content, loops, data-carried variables in the slice, and `ForEach` cursors in the derivation.

## 13. Implications for the conformance specification

The draft proposal (alan PR #109) leaves lifecycle and messaging out of its first version. Upgrades depend on both, so they belong in a later chapter, not in v0.1. When that chapter is written:

- **State model.** A run's version is a function of (run, position). The specification must say that identity is `(subject, generation)` and that the version sequence is history.
- **Operations.** "Upgrade run" with its named refusal reasons from §4.1, §4.2, §4.3 and §5. The refusal reasons are part of the protocol, so two implementations refuse the same upgrades.
- **Crash points.** Exactly two for an upgrade, before and after its commit.
- **Replay.** Version attribution (§3.4), re-derivation (§7), and the slice check rerun. A Python implementation needs no new semantics for the derivation, only the reducer it already implements. It does need the slice construction specified exactly, since a different slice gives a different verdict.
- **Encoding.** The comparison of σ′ with the recorded `successor` is a byte comparison, so it depends on the canonical encoding the proposal's question 2 has not settled yet.
- **Vectors.** Phase 5A's catalogue (`research/programevolution/catalogue_test.go`) gives scenarios for upgrade vectors. Under the proposal's review rule, their expected outcomes must be derived from the specification's clauses, not copied from the model. The model can serve as a second, independent derivation during review. It shares its definitions with Theorem 5A.1, so it cannot validate those definitions.

## 14. Decisions taken by the maintainer

**2026-12-21 13:16 UTC:**

1. **Re-derived upgrades only.** No developer-written migration functions. Refusal is an acceptable, intended outcome. Admission is not weakened to accept more upgrades. Applied in §2, §4.1 and §4.4.
2. **No historical effect-input divergence.** Inputs and identities must match. The permissive approach is kept as a separate research question, out of scope. Applied in §4.2 and §4.4.
3. **Retention.** Every version needed to verify, replay, recover or audit must stay available. There is no GC initially, but permanent retention is not a protocol invariant. Applied in §9.3, reconciled with Phase 4J D3.
4. **Both bounded checks authorized.** Done (§12, [05-proof-checks.md](05-proof-checks.md)).

**2026-12-22 18:23 UTC:**

5. **The weaker guarantee is the design's target.** Peers never see conflicting behavior, but may wait if a version stalls on its own effect. The alternative, exact equality, was not chosen. Rules D1 to D3 and R1 to R3 are part of the design. Applied in §4.2, §4.3, §4.5 and §5. This does not authorize an implementation.

The design also adopts one rule that the first set of decisions implies but does not state: the recorded start is used unchanged (§4.1). Allowing host-supplied start fields would be a weakening, and it is left out.

## 15. Remaining obligations

- The proofs in [06-proofs.md](06-proofs.md) have had an AI-agent review only. A human or machine-checked proof is still open.
- H2 to H5 are assumed. A static check for H2 is possible and has not been adopted.
- The slice construction and the liveness check are not built, and the share of real upgrades they refuse is not measured.
- The reachability argument for the executor ([05](05-proof-checks.md) §2) is an argument from the code. It is not model-checked, and no model covers gap 2.
- Permuted alignment, developer-written migrations, effect-input divergence, envelope changes, composition members and protocol-changing upgrades are out of scope.
- The admission-log record kind and the transition record need format numbers in both repositories' registries before any code uses them.
- Replay cost O(T·H) per run is not measured.
