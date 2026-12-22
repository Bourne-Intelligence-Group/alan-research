# Phase 5A production design: upgrading an open run within one store

Status: **proposed design, revised after review, for the maintainer's review again** (Sprints I122; revised under I130, 2026-12-21). The revision applies the maintainer's decisions of 2026-12-21 13:16 UTC, summarized in §14. It also applies the results of the bounded checks of the two proof sketches ([05-proof-checks.md](05-proof-checks.md)). The first version of this design is in the history of research PR #125. It answers the maintainer's approval of 2026-12-21 13:03 UTC: advance Phase 5A to a production design for single-store, protocol-preserving upgrades, design only. Nothing here is implemented, and nothing here assigns a format number, a registry entry, a public API or a command. Base: `alan-research` `cc10badf` (executor facts) and the Phase 5A results in this directory ([paper](00-paper.md), [invariants](01-invariants.md), [decision](02-decision.md), [synthesis](03-synthesis.md)). The draft conformance proposal it refers to is alan PR #109 (`docs/conformance-vectors.md`, unmerged).

**Scope.** Runs of one store, upgraded one at a time, where the upgrade keeps every peer's conversation unchanged: condition (R) of Theorem 5A.1 as equality.

**Out of scope, as directed.** Cross-store upgrades, protocol-changing migrations (including atomic group upgrades that change a protocol between runs), implementation, and any change to `alan`.

**How this was checked.** By reading the executor and the Phase 5A records, and by the two bounded checks in [05-proof-checks.md](05-proof-checks.md). Check 1 covers derived transitions in the Phase 5A family at length 5. Check 2 covers the peer-slice check against an oracle for (R) in a branching family at length 6. Both proof sketches remain sketches. The checks found no counterexample to either within their bounds. They did find three gaps in what a derivation must check, now closed by rules in §4. They also found that derivation does not establish (R) on its own.

## 1. The design in brief

1. **A run's identity does not change.** It stays `(subject, generation)`. The version a run executes becomes part of its *history*: an append-only sequence of transition records. The version in force at any position is determined by that sequence (§3).
2. **The destination state is derived, not written.** There are no developer-written state migrations. The destination state is what the destination program reaches when it is re-executed over the run's own retained past. That past consists of:
   - the same recorded initial projection;
   - the same consumed observations, in the same order;
   - the same intents, with identical inputs;
   - the same refusals of program-dependent admissions.

   If re-execution cannot reproduce that past, the upgrade is refused, and refusal is an intended outcome. This one mechanism establishes alignment (A), with the order kept, along with carriage (C) and determinism (Δ) (§4).
3. **The residual protocol is checked statically, and the check may refuse.** (R) is checked by comparing the peer-visible slices of the two residual programs. The check is sound and incomplete: when it cannot prove (R), the upgrade is refused. Incompleteness costs availability, never safety (§5).
4. **One commit.** The guard is evaluated and the transition record written in one owner transaction, fenced by the owner epoch like any other commit (§6).
5. **Replay re-derives every transition.** It re-executes the destination over the retained past and compares the result with the recorded state, so it verifies the transition instead of trusting it. It attributes every step and admission to the version in force at its position (§7).
6. **Every version a history refers to is retained for as long as that history is.** Garbage collection of program versions is not proposed (§9).

## 2. Why a derived transition instead of a migration function

Phase 5A modeled a transition as a retained migration μ from the source state to a destination state, and found that (A), (R) and (C) are each needed. Checking (A) and (C) for an arbitrary μ requires knowing which variables of the source state hold obligations, for example which variable addresses an owed reply. ALAN keeps those as plain data (Phase 5A §2), so no general check can find them. A developer-written μ can silently drop one (witness 6.3).

A derived transition avoids the question. Let x have consumed observations o₁ … oₘ (the `selected_observation` of each history row, in sequence order) and committed intents i₁ … iₖ. Start the destination program P′ from ι′, the run's recorded initial projection (§4.1), and step it, letting each step that selects an observation take the next one in the list. The derivation succeeds, giving σ′, if P′:

- selects exactly o₁ … oₘ, in that order, and each is eligible under P′'s own match and receive schema;
- emits intents that match i₁ … iₖ, in that order, by identity (kind, target, obligation, operation, generation), declaration and payload (§4.2);
- would refuse every program-dependent admission the record shows refused (§4.1);
- is still open, and its next step would need an observation beyond oₘ or emit an intent beyond iₖ. σ′ is the state at the first such point.

Otherwise the upgrade is refused with the first point of disagreement.

σ′ is then, by construction, a state that P′ reaches from its own initial state with the run's own past. That is alignment with the identity permutation. It is the state a fresh P′ run would be in if it had received exactly the same messages and effect results. Every obligation in it, such as an owed reply, an open intent awaited by a later receive, or an open `ForEach` cursor, is one P′ created for itself, in P′'s own variables and instruction indices. No remapping is needed. That disposes of two open items from Phase 5A §9: cursors keyed by instruction index, and reply addressing kept in data.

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

- **Observations** are matched exactly, by ID and order. Each must be eligible under P′'s match operands and must validate against P′'s receive schema at that position. This is the check the executor already applies at every receive.
- **Effect intents** (adapters, invocations) are matched on identity, on the effect's declaration and on payload. The destination's declaration under that effect name must be byte-identical to the source's: capability, input schema and output schema. This gives INV-E3 for every open intent mechanically. The payload the destination computes must equal the recorded one under the protocol's value equality, which is the byte equality of the canonical encoding. A recorded result was produced for the recorded input. It is not a result for another input, so a derivation with a different input would not be a path of P′ (gap 3; decision 2).
- **Messages to peers** (sends and replies) are matched on identity and payload, for the same reason: a peer has already acted on what the source sent.
- **Eligibility is judged as of each step.** A consumed observation was eligible when it was consumed. The derivation does not refuse it because of a release recorded later (`supersededByRelease` reads current release records, so the derivation must read them as of the step).

Determinism (Δ) holds because the derivation is the existing reducer applied to retained inputs: the run's observations, its intents, ι′ and P′.

### 4.3 Carriage follows from the derivation (proof sketch)

> **Correction (I142, 2026-12-22): this argument is false as written.** [06-proofs.md](06-proofs.md) §2 gives counterexamples from compiled programs and a corrected claim with proof. Proposed rules: re-execute each emit at its recorded sequence number (D1), match observations and intents as one merged sequence (D2), and refuse when an open intent the source could still await is no longer named by σ′ (D3).

*Claim.* If the derivation succeeds, every obligation in O(σ) is an obligation of σ′ (Phase 5A §7.1, (C)).

*Sketch.* Take O(σ)'s parts in turn. Unconsumed observations: the set is "admitted to x minus consumed", and the derivation consumes exactly the same observations, so the set is the same. Reply obligations: a request is owed a reply when it was consumed and no reply was sent. The derivation consumed the same requests and sent the same replies, with equal payloads. So the same requests are owed, and the addressing data in σ′ is what P′ itself bound from the same request. Open intents: the same intents were emitted with the same identity, so a later receive in P′ matches the result exactly when it would in a fresh P′ run that emitted them. Terminal and lifecycle awaits are observations and intents, covered above. Open cursors are P′'s own, built from the same observations.

The sketch assumes that O(σ) is determined by the trace and the program's own state. That holds for the obligations Phase 5A enumerates. It is not checked against every executor record kind.

**Bounded check 1.** The model's derived transition recomputes owed replies and data from the recorded past, without reading the run's obligations. Across 754,912 scenarios of the length-5 family, the derived guard admitted 15,140 scenarios. In none of them did the recomputed obligations differ from the run's actual obligations, and no invariant was violated. Those runs covered in-flight, unknown and known effects, a crash, and successive upgrades ([05-proof-checks.md](05-proof-checks.md) §1). This is bounded evidence for straight-line programs. Cursors, lifecycle awaits and composition are not in the model. The claim remains a proof sketch.

### 4.4 Production admission is stricter than Theorem 5A.1

Theorem 5A.1 (Theorem 6.10 in the manuscript) is unchanged. Its conditions are sufficient for its guarantees. The production rule deliberately admits fewer upgrades than the theorem would. Every upgrade it admits satisfies the theorem's hypotheses. Some upgrades the theorem covers are refused. The differences:

| Theorem allows | Production requires | Why |
| --- | --- | --- |
| Alignment up to a permutation of the completed prefix | The recorded order exactly | Exact re-execution is mechanical. A permutation needs a supplied ordering, which is external evidence |
| Any retained, deterministic migration μ that carries obligations | No migration: the state is derived | Carriage cannot be checked for an arbitrary μ, because obligations live in plain data (decision 1) |
| Past intents equal in effect site and declaration; their inputs may differ | Inputs equal too | A result obtained for one input is not a result for another. Recording a difference establishes provenance, not equivalence (decision 2) |
| Any reachable initial state of P′ | The run's recorded start, unchanged | Reachability from a chosen start is only compatibility (gap 1) |
| (R) as a semantic condition | The peer-slice check, which is sound and incomplete | (R) is not decidable by inspection in general. The check refuses what it cannot prove (§5) |
| No condition on past refusals | Program-dependent refusals re-checked | Otherwise P′'s history would differ from the record (gap 2) |

**Permissive divergence, a separate research question.** Could an effect's past input differ between versions and the recorded result still count? A capability-specific equivalence relation could justify it, for example when two prompts are declared equivalent for a given model. So could an explicit effect contract that says which input differences preserve the meaning of a result. This is recorded as an open question. It is not part of the production scope, and nothing here investigates it.

## 5. The guard, part 2: the residual protocol (R)

> **Correction (I142, 2026-12-22): this argument is false as written.** The slice omits instructions that can stop the run, the terminal outcome, competing awaits and the ports' schemas. [06-proofs.md](06-proofs.md) §3 gives counterexamples, a corrected check (R1 to R3) and a proof that it implies a weaker condition (R°). (R) itself is now stated on the joint sequence of peer-visible events, not per peer. Statements elsewhere in this document that every admitted upgrade satisfies the theorem's hypotheses, or that "same environmental responses" is discharged by the slice, should be read with that correction.

(R) requires that each peer's projection of x's continuations is the same under P from σ and under P′ from σ′. This is a property of the future, so re-execution cannot check it.

**Proposed check: peer-slice identity.** Define the peer-visible instructions as those that receive a message from a run or send one to it (`emit` to a run, reply, message receive, terminal and lifecycle awaits). Take the backward slice of the residual program from σ's PC: the peer-visible instructions, every instruction they control-depend on, every instruction whose writes reach one of them, and every effect receive whose result flows into one of them. Compute the same slice for P′ from σ′. The check passes if:

1. the two slices are isomorphic, mapping instruction to instruction with equal operands up to a consistent renaming of variables and instruction indices; and
2. σ and σ′ agree, under that renaming, on every variable the slice reads before writing.

*Sketch of soundness.* The slice contains everything that can influence a peer-visible event, including environmental responses that flow into one. Under the same environmental responses, equal slices started from equal relevant data perform the same peer-visible events in the same order. Instructions outside the slice can change freely: they cannot reach a peer. This is a standard slicing argument (Weiser 1984 gives the classical construction). It is stated here as a proof sketch, not checked.

**Incompleteness and its cost.** The check refuses upgrades that keep the protocol in ways it cannot see. It also refuses any upgrade that changes an effect whose result decides what a peer is sent. An agent whose model call decides which run to message is an example: changing that call's prompt changes the slice. That is a real limit on which agent upgrades the first scope accepts. It is also exactly the case where the peer's protocol could change.

**Straight-line regions.** For a residual with no branch or loop, the check reduces to comparing the two sequences of peer-visible instructions with their operand data. That is the comparison the Phase 5A model performs, so in straight-line regions the bounded evidence of Phase 5A §5 applies to it. **That comparison must not be used where programs branch.** In check 2 it accepted 501,988 residual pairs whose peer protocol differs.

**Bounded check 2.** A branching model with forward branches on effect results ran over 6,814,024 residual pairs: 2,620 programs and their single edits, at every pair of positions. The slice check never accepted a pair where an oracle that enumerates every environmental response found (R) false. It refused 353,360 pairs where (R) holds, 37.8% of them ([05-proof-checks.md](05-proof-checks.md) §3). Branches on message content, loops and data-carried variables are untested. The soundness argument remains a proof sketch.

**Derivation does not give (R).** In check 1, the derived guard without (R) admitted 31,154 scenarios, and 11,198 of them violated an invariant. (R) needs its own check. Derivation establishes the past only.

**What stays an assumption.** "Under the same environmental responses" is part of (R)'s definition. If the world answers v2's different adapter requests differently, and those answers flow into the slice, the slice check has already refused. If they do not flow into the slice, they cannot reach a peer. So this assumption is discharged by the slice construction, not merely assumed. That holds only if the slice correctly captures every flow. The executor's data flows through receive bindings and operand references, both explicit in the program, so the construction is feasible. It is not built.

## 6. Atomic retention and application (At)

The upgrade is one owner transaction:

1. Check the owner epoch. The executor already fails a stale owner with `ErrStale`.
2. Read x's history, observations and intents, and the destination program.
3. Run the preconditions, the derivation and the slice check.
4. Insert the transition record and update `runs.projection` and `runs.sequence`. Add the admission-log record if the store keeps one.
5. Commit.

**Crash points.** There are two: before the commit, when nothing happened, and after it, when the transition is complete. No partial state exists for a restart to find, so 5.5 and 5.6b cannot occur. Two-phase "request now, apply later" is not offered. A request to upgrade is not durable state. An operator who wants an upgrade to happen later retries the operation, and each attempt evaluates the guard on the state it commits against, so 5.4 cannot occur.

**Races.** A message admission, an adapter result, a release, an adoption and the run's own next step are each separate commits under the single writer, so each is ordered entirely before or entirely after the transition. The guard reads the state of its own transaction. A message admitted after the transition is validated against P′. A message admitted before it is in `carried` and was validated against the source. The derivation and the slice check require it to stay receivable.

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
  - re-running the slice check;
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
| Reply owed to a request | The request was consumed, and data holds its source | P′ consumed the same request and bound its own addressing data (§4.3); the reply is in the peer slice |
| Request sent to a peer, reply awaited | An intent, and a later receive | Same intent identity; the awaiting receive is in the peer slice |
| Adapter intent committed, authorized, in flight | `intents`, `adapter_attempts`, `dispatch_gates` | No record touched; P′ emitted the same intent with the same declaration; dispatch continues independently of the transition |
| Unknown outcome | gate without result | Unchanged; P′ blocks exactly as the source did (witness 7.3); release and adoption apply as before |
| Known result, unconsumed | `adapter_results` and an observation | An observation like any other: carried, and received under the same declaration (7.2) |
| Released unknown, late result | `unknown_releases`, `late_results` | Records unchanged; the release observation is received under the same declaration |
| Peer adoption (Phase 4I) | `peer_adoptions` and an observation | As a released unknown: the adopted answer is an observation for an intent whose declaration P′ keeps |
| Terminal-notice await (supervisor) | Observation of a terminal outcome | Peer-visible, so it is in the slice |
| Open `ForEach` cursor | `Projection.Cursors`, keyed by instruction index | P′'s own cursor, rebuilt by the derivation (§2) |

## 9. Historical reachability, evidence, retention and availability

### 9.1 What establishes historical reachability

Under a derived transition, reachability is not argued but *constructed*. The derivation is a path of P′ from ι′ that reproduces the run's retained past, and the transition record contains everything needed to build that path again. The evidence is the run's own retained history and P′. Nothing is taken on the developer's word: the start, the observations, the intents with their inputs and the refusals are all the record's own. [05-proof-checks.md](05-proof-checks.md) §2 gives the argument that this is reachability and not only compatibility. It names three gaps in the first version of this design, now closed. It also covers what reachability still rests on: the store's commit rule accepts any eligible observation, and eligibility is judged as of each step.

### 9.2 What can realistically be verified

| Property | Verified by | When |
| --- | --- | --- |
| P′ reaches σ′ with the run's past (A, exact order) | Re-execution | At commit, and again on every Replay |
| Every open intent keeps its declaration (A) | Byte comparison of declarations | Same |
| Obligations carried (C) | Follows from the derivation (§4.3, proof sketch) | Same |
| σ′ is a function of retained data (Δ) | Re-execution and comparison | Replay |
| Peers see the same protocol (R) | Slice identity (§5, proof sketch) | At commit and on Replay |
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
| Phase 4I "admitted stays true" | Kept: no admitted observation is removed (Theorem 5A.1(1)); the slice check keeps it receivable (witness 8.5) |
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
| (R) residual protocol | **Mechanical, sound and incomplete** | Peer-slice identity (§5). Proof sketch, with bounded evidence from check 2. Outside what the slice check proves, the upgrade is refused, never assumed. Derivation does not supply it (check 1) |
| (R)'s "same environmental responses" | **Discharged** by the slice construction where flows are explicit (§5), otherwise refused | |
| (C) carriage | **Mechanical, as a consequence** of the derivation (§4.3) | Proof sketch, with bounded evidence from check 1. With a developer-written migration it would need external evidence, which is why those are excluded (decision 1) |
| (Δ) determinism | **Mechanical** | The reducer over retained inputs |
| (At) atomicity | **Mechanical** at commit; after the fact only consistency is checkable (§9.2) | One owner transaction |
| (V) version-indexed record | **Mechanical** | Transition records and the attribution rule (§3) |
| The start state | **Mechanical** | ι′ is the recorded start, unchanged (§4.1) |
| Single trusted writer (W) | **Assumption**, as for Theorem 6.6 | |
| Fixed semantics binding; reducer determinism | **Assumption**, tested, as for Theorem 6.6 | |
| Content addresses are collision resistant | **Assumption** (SHA-256), as for every program identity | |
| Theorem 6.6 Parts II and III obligations | **Remain open**, untouched by a transition | |
| The derivation's carriage argument and the slice soundness argument | **Proof sketches**, with bounded evidence only | [05-proof-checks.md](05-proof-checks.md) |

## 12. Bounded checks (done)

Both checks this section proposed were authorized and run. Results are in [05-proof-checks.md](05-proof-checks.md):

1. **Derived transitions in the length-5 family.** No violation and no obligation mismatch in 15,140 admitted scenarios. They admitted exactly the upgrade points the Phase 5A minimal guard admits. Without (R), there were 11,198 violations.
2. **The peer-slice check in a branching family at length 6.** No unsound acceptance in 6,814,024 residual pairs. 37.8% of the pairs that keep the protocol were refused. The Phase 5A straight-line comparison is unsound once programs branch.

Still untested before any implementation: branches on message content, loops, data-carried variables in the slice, `ForEach` cursors and lifecycle awaits in the derivation.

## 13. Implications for the conformance specification

The draft proposal (alan PR #109) leaves lifecycle and messaging out of its first version. Upgrades depend on both, so they belong in a later chapter, not in v0.1. When that chapter is written:

- **State model.** A run's version is a function of (run, position). The specification must say that identity is `(subject, generation)` and that the version sequence is history.
- **Operations.** "Upgrade run" with its named refusal reasons from §4.1, §4.2 and §5. The refusal reasons are part of the protocol, so two implementations refuse the same upgrades.
- **Crash points.** Exactly two for an upgrade, before and after its commit.
- **Replay.** Version attribution (§3.4), re-derivation (§7), and the slice check rerun. A Python implementation needs no new semantics for the derivation, only the reducer it already implements. It does need the slice construction specified exactly, since a different slice gives a different verdict.
- **Encoding.** The comparison of σ′ with the recorded `successor` is a byte comparison, so it depends on the canonical encoding the proposal's question 2 has not settled yet.
- **Vectors.** Phase 5A's catalogue (`research/programevolution/catalogue_test.go`) gives scenarios for upgrade vectors. Under the proposal's review rule, their expected outcomes must be derived from the specification's clauses, not copied from the model. The model can serve as a second, independent derivation during review. It shares its definitions with Theorem 5A.1, so it cannot validate those definitions.

## 14. Decisions taken (maintainer, 2026-12-21 13:16 UTC)

1. **Re-derived upgrades only.** No developer-written migration functions. Refusal is an acceptable, intended outcome. Admission is not weakened to accept more upgrades. Applied in §2, §4.1 and §4.4.
2. **No historical effect-input divergence.** Inputs and identities must match. The permissive approach is kept as a separate research question, out of scope. Applied in §4.2 and §4.4.
3. **Retention.** Every version needed to verify, replay, recover or audit must stay available. There is no GC initially, but permanent retention is not a protocol invariant. Applied in §9.3, reconciled with Phase 4J D3.
4. **Both bounded checks authorized.** Done (§12, [05-proof-checks.md](05-proof-checks.md)).

This revision asks for no new decision. It does adopt one rule that the decisions imply but do not state: the recorded start is used unchanged (§4.1). Allowing host-supplied start fields would be a weakening, and it is left out.

## 15. Remaining obligations

- Proof sketches §4.3 and §5 are false as written. Corrected forms are proved in [06-proofs.md](06-proofs.md), under hypotheses listed there. The maintainer has not yet decided whether to adopt the corrected rules.
- The reachability argument for the executor ([05](05-proof-checks.md) §2) is an argument from the code. It is not model-checked, and no model covers gap 2.
- Permuted alignment, developer-written migrations, effect-input divergence, envelope changes, composition members and protocol-changing upgrades are out of scope.
- The admission-log record kind and the transition record need format numbers in both repositories' registries before any code uses them.
- Replay cost O(T·H) per run is not measured.
