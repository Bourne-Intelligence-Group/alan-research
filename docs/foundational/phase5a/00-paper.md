# Phase 5A: upgrading a running agent

Status: research result with an independent bounded model and executable witnesses (Sprints I121, base `alan-research` `cc10badf`, `alan` `e54e194`, weekly synthesis 2026-12-20). Nothing here changes the executor, a store format, a registry, a public API or runtime behavior. The model is [`research/programevolution`](../../../research/programevolution). The companion records are the [invariant inventory](01-invariants.md), the [decision record](02-decision.md) and the [synthesis](03-synthesis.md). The manuscript carries Theorem 5A.1 as Theorem 6.10 (§6.21), with Counterexample 6 (§7.6), submitted for review (I122). The proposed production design is [04-production-design.md](04-production-design.md).

## Abstract

ALAN binds every run to one retained, content-addressed program for its whole life. A developer who ships a new version of an agent can start new runs on it, but cannot move a run that is already open. This phase asks under which conditions an open run can move from one retained program version to another and keep the meaning and verifiability of its history.

The hypothesis under test was that a run waiting at a `Receive`, with no pending and no unknown effect, is a safe transition point, given an explicit state transform. The hypothesis is **false**. In an enumerated family of 754,912 single-point upgrades of small programs, the hypothesis admitted 333,998 upgrades, and 291,034 of them violated an invariant. The violations include a stranded admitted message, a dropped reply obligation, a second logical effect from a fresh intent, a result received under a changed schema, and a protocol refusal at the peer. Waiting at a `Receive` is neither sufficient nor necessary. The absence of open effects is not necessary either: an in-flight or unknown effect can cross an upgrade safely.

What does work is a different set of conditions, checked when the transition commits:

1. **Alignment.** The destination state is one the destination program could have reached with the same past.
2. **Residual protocol.** From the transition on, the destination keeps each peer's conversation exactly as the source would have.
3. **Carriage.** Every obligation the state holds as data, such as a reply owed to a request's source or a reference to an open intent, is carried over.
4. **Determinism.** The migration is retained and is a function of retained data only.
5. **Atomicity.** The transition is validated and applied in one commit.
6. **Version-indexed history.** Every step and every admission is attributed to the version in force when it was committed, and a retry starts on the subject's current version.

Under these conditions, a conditional theorem (§7) shows four things. History is not rewritten. Replay stays deterministic. The upgrade adds no effect dispatch and invents no result. The run's whole trace is, up to reordering of its completed prefix, a trace of the destination program, and each peer sees the same protocol as before. Over the same family, the bounded model found no violation under these conditions (24,168 admitted upgrades). Removing alignment, the residual protocol or carriage brought violations back in each case.

Conditions 5 and 6 are not properties of programs. They are properties of what the store records, and today's records cannot represent a transition at all (§6.4). So program evolution is **feasible only with an architectural change**: a version-indexed run record and a retained transition record. It is also feasible only under constraints that exclude any change to the protocol with a peer in a different store, unless that change goes through a compatible intermediate version (§8.3).

## 1. Research design

### 1.1 Questions

- **Q1.** Under what conditions can an open run move between retained program versions while preserving the meaning and verifiability of its execution history?
- **Q2.** What part of a run's state has a meaning that depends on the program version, and what must a transition preserve beyond deserializable data?
- **Q3.** Do the competing events (message admission, upgrade, run resumption, migration, crash) have a well-defined linearization, so that replay can say which version owns each step and which version processes each message?
- **Q4.** What evidence must a transition retain, and must replay re-execute the migration, verify its output, or do both?
- **Q5.** How do pending, settled and unknown effects constrain a transition?
- **Q6.** What compatibility must hold between versions across supervisors, workers, children and stores?

### 1.2 Hypotheses

- **H0 (mandate).** A run waiting at `Receive` with no pending and no unknown effect can be transformed explicitly to a destination state, and the transition can be one durable, replay-verifiable event.
- **H1 (formed during the work).** The safe-point condition is not a property of the source position. It is a relation between the source state, the destination program and the peers: alignment, residual protocol and carriage. It can be checked at any commit boundary.

### 1.3 Expected contributions

1. A falsification of H0, with minimal retained counterexamples.
2. A conditional theorem for H1, with the role of each condition shown by a counterexample when that condition is dropped.
3. An inventory of the invariants that constrain program evolution, with the ones that cannot be kept.
4. A design decision on feasibility, and what the runtime would have to record.

### 1.4 Methodology

- Read the executor to establish what a run's state is and which parts are version-dependent (§2, [invariant inventory](01-invariants.md)).
- Build an independent bounded model with its own language, admission, effect ledger and account of replay (§4).
- Enumerate a family of program pairs and single-point migrations, explore every interleaving including one crash, and evaluate a set of candidate guards on the same exploration (§5).
- Write one witness per mandatory case of the mandate (§6).
- State a theorem whose hypotheses are the guard that survived, give a proof outside the model, and use the ablations as bounded evidence that each hypothesis is needed (§7).

### 1.5 What would make a result meaningful

These were fixed before the family was run:

- A counterexample counts only if both programs are well-formed on their own. Each version, run against its own client with up to one crash and no upgrade, must violate no invariant. So every violation is caused by the upgrade.
- A guard that admits no upgrade is vacuous and proves nothing. Each surviving guard is reported with the number of upgrades it admitted.
- A condition is called needed only if removing it produces a violation within the bounds. A condition whose removal produces none is reported as not shown to be needed. It is not called unnecessary in general.
- Bounded results are reported as bounded. The theorem's proof does not rely on the model.

## 2. What a run is today

The facts below are read from `internal/executor` at `cc10badf`. The [inventory](01-invariants.md) gives the full list with file references.

- A run `(subject, generation)` has one `program_id`, the content address of its program bytes (`runs` and `programs` in `store.go`; `loadProgram` rechecks the hash). Its state is a projection `{PC, Data, Status, Cursors}`, and every history row stores its successor projection.
- An admitted message is validated **against the receiving run's program at admission**: `authorAdmissionValid` checks that a declared port with that peer, obligation and schema exists. `Replay` rechecks every accepted admission against the run's program (`messages.go`, the two call sites of `authorAdmissionValid`).
- A receive's schema is looked up **by program counter**: `p.Author.Receives[s.PC]` (`program.go`, `receive`). `ForEach` cursors are keyed by instruction index (`collections.go`).
- An effect's result is received by matching an adapter observation by obligation and operation operands, which are data, and it is validated against **the current program's** declaration of the effect's output (`program.go`, `receive`, case `adapter`).
- A reply is addressed by data. Under `alan/1i/v1` it goes to the source subject and generation recorded on the request (Phase 4G, A2). A reply obligation is therefore a pair of variables. No program-independent record says that it is owed.
- A retry creates generation g+1 from **the root program** recorded in `run_origins` (`lifecycle.go`, the `INSERT INTO runs` with `root.ProgramID`).
- Phase 4F admits new programs into a store at runtime (`template_admission.go`), but only to bind new runs. No operation rebinds an open run.
- The Phase 1D review lists schema and program migration as out of scope (`docs/foundational/phase1d/03-review.md`).

Three consequences follow directly. The PC, the receive schemas, the cursor keys and the effect-result schemas mean something only relative to one program. Obligations that a migration must keep live partly in plain data, where a structurally valid state can silently lack them. Replay's recheck of admissions and steps assumes one program per run.

## 3. The question in one picture

```
 v1:  recv(req) ── reply ── req(e1) ── await(e1)
                    ▲
           upgrade here? the request was consumed, a reply is owed,
           no effect is open: H0 says yes
 v2:  recv(req) ── reply ── recv(note) ── req(e1) ── await(e1)
```

If the migration maps v1's position before `reply` to v2's position before `reply`, the reply is sent. But v2 then waits for a notice that no peer will send, and effect 1 is never requested. That changes behavior and drops nothing, which is the point of an upgrade. If instead the migration builds v2's state from v2's declared variables and omits the request's source, the reply cannot be addressed. The state is structurally valid, and the obligation is gone. The model's family is built to find every case of this kind within its bounds.

## 4. The model

The model is independent of the executor: it imports nothing from `internal/`. Its parts:

- **Language.** `recv(port,type)` consumes the oldest admitted message on a port. Port 1 carries requests, which create a reply obligation. Port 2 carries one-way notices. Port 0 carries replies. The other instructions are `reply(type)`, `send(port,type)`, `req(e,type)`, which commits a logical effect `e` with result schema `type`, `await(e,type)`, which receives that result once, `fail`, and for supervisors `awaitterm` and `retry`. Programs are straight-line and content-addressed.
- **Admission.** A message is admitted only if the target's current version declares a receive with that port and type, which mirrors `authorAdmissionValid`. Otherwise the sender gets a protocol refusal. A message is tagged with the version that admitted it.
- **Effects.** An effect goes through committed, in flight, then known or unknown. A crash turns every in-flight effect unknown. Nothing ever resends a committed effect. A run blocked on an unknown outcome stays open honestly, and that is not charged as a violation.
- **Upgrade.** A step is a set of targets `(run, from, to, migration)`. A migration is retained and has a source PC, a destination PC, whether it carries owed replies, and a data transform, which is either deterministic or reads a host value. A recording mode says whether the transition is one commit (atomic), a request then an unvalidated apply (two-phase), or a version switch then a state transform (non-atomic). It also says whether replay is version-indexed or uses one program per run, and whether a retry starts on the root or the current version.
- **Search.** Depth-first search over every interleaving of run steps, peer steps, dispatch, settlement, one crash and the upgrade events. States are deduplicated. Each path carries the set of guards under which it is possible, so that one exploration evaluates every candidate guard.

**Invariants checked.** The [invariant inventory](01-invariants.md) defines each one. They are:

- INV-E1, no second logical effect;
- INV-E3, a result is received under its own schema;
- INV-E4, no await of an absent effect;
- INV-M2, a message is consumed under the schema it was admitted under;
- INV-M3, no protocol refusal caused by the upgrade;
- INV-O1, no admitted message stranded;
- INV-O2, no reply obligation dropped;
- INV-O3, no result orphaned;
- INV-C1, no apply on a stale validation;
- INV-C2, no step on an unmigrated state;
- INV-V2, a retry does not revert the version;
- INV-R1, R2 and R3, replay attributes steps and admissions to the right version and can reproduce the transition.

**What the model does not show.** It is not the executor, so it cannot show that the executor would implement these rules correctly. Its replay is an account of what the records retain, not an independent reducer. Its programs are straight-line, with at most two effects, two ports and two runs. Loops, branches, `ForEach`, composition, budgets and dynamic templates are outside it (§9).

## 5. Family results

**Family.** Server programs of length 1–5 over ten instructions, kept only if well-formed with their own client (617 programs). For each program, every well-formed edit gives a destination version: substituting, inserting or deleting one instruction, or inserting or deleting one adjacent effect call (9,461 pairs). For each pair, every single-point migration: each source position, each destination position, with and without carriage (754,912 scenarios). Each scenario was explored with one crash allowed, and the state limit was never reached. This came to 51,925,500 visited (state, guard-set) pairs in 93 s. The report is [`family-5.json`](family-5.json). To reproduce it: `PROGEVO_MAXLEN=5 PROGEVO_OUT=family-5.json go test -run TestFamily ./research/programevolution`.

| Guard | Upgrades admitted (scenarios) | Violating | Violation kinds |
| --- | ---: | ---: | --- |
| naive (any state) | 754,912 | 603,030 | all nine kinds |
| **H0** (at `Receive`, no pending or unknown effect) | 333,998 | **291,034** | stranded message 248,594; dropped reply 226,740; reply without request 97,784; await of an absent effect 41,556; message schema changed 26,424; protocol refusal 21,508; orphaned result 17,044; duplicate logical effect 10,300 |
| sufficient (H0 + every candidate condition) | 15,384 | 0 | |
| **minimal** (alignment + residual protocol + carriage + interface + determinism) | 24,168 | **0** | |
| sufficient without the `Receive` condition | 22,384 | 0 | |
| sufficient without "no pending or unknown effect" | 16,000 | 0 | |
| sufficient without "no unconsumed result" | 16,000 | 0 | |
| sufficient without inbox compatibility | 15,384 | 0 | |
| sufficient without interface compatibility | 15,384 | 0 | |
| sufficient without carriage | 17,520 | 2,136 | dropped reply, reply without request, message schema changed |
| sufficient without alignment | 35,490 | 6,428 | await of an absent effect, dropped reply, duplicate effect, stranded message |
| sufficient without residual protocol | 25,354 | 6,592 | dropped reply, message schema changed, orphaned result, stranded message |
| minimal without interface | 24,168 | 0 | |
| minimal without carriage | 30,280 | 6,112 | dropped reply, reply without request, message schema changed |
| minimal without alignment | 99,272 | 28,964 | await of an absent effect, dropped reply, duplicate effect, orphaned result, stranded message |
| minimal without residual protocol | 44,872 | 11,664 | dropped reply, message schema changed, orphaned result, stranded message |

**Readings.**

1. **H0 is false.** Its shortest counterexamples are in §6 and in the report's `Examples`. One of them has two instructions on each side: v1 `[recv(p1,t1) reply(t1)]`, v2 `[recv(p2,t1) recv(p1,t1) reply(t1)]`, upgraded at PC 0 after the client's request was admitted. v2 waits for a notice that never comes. The request is stranded and the client waits forever.
2. **Alignment, the residual protocol and carriage are each needed** within the family, because dropping any one of them brings violations back.
3. **The `Receive` condition and "no open effect" were not shown to be needed.** Dropping them admits more upgrades (22,384 and 16,000 against 15,384) with no violation. Within these bounds, the safe point is not a position. It is the relation that alignment and the residual protocol describe.
4. **Inbox and interface compatibility were not shown to be needed beyond the residual protocol.** In a straight-line family, the residual protocol already fixes every message type still to be exchanged. In programs that branch, the residual protocol is a set of traces, and the three conditions come apart (§9).

## 6. The mandatory cases

Each case is a test in [`catalogue_test.go`](../../../research/programevolution/catalogue_test.go) with its expected violations per guard. "Minimal" is the guard from §5.

| Case | Witness | Result |
| --- | --- | --- |
| **5.1** Message admitted immediately before the upgrade | v2 changes the request schema | H0: message schema changed, protocol refusal, dropped reply. Minimal: refused, nothing violated. |
| **5.2** Message admitted immediately after the upgrade | same pair, request after the upgrade | H0: the request is refused under v2 (known refusal at the peer), and the reply is never sent. Minimal: refused. |
| **5.3** Admission races the upgrade | compatible v2 (an effect added after the reply) | In every order the commit order fixes which version admitted and which consumed the request. No violation under either guard. |
| **5.4** Upgrade races run resumption | two-phase recording | A request validated at the first `Receive` is applied after v1 has consumed the notice and committed effect 1. v2 commits effect 1 again: **duplicate logical effect**, applied on a stale check, await of an absent effect. Recorded atomically (5.4b): none. |
| **5.5** Crash during migration | non-atomic recording (switch, then transform) | The run steps on the v2 program with v1's state: a step on an unmigrated state, a duplicate effect, an orphaned result, a stranded message. A crash cannot make this better or worse, because both commits are durable. The partial transition is the problem. |
| **5.6** Crash between upgrade admission and the transition | two-phase recording, crash after the request | A crash loses nothing that was committed, so the request survives. What matters is whether the restarted owner applies it without validating again: that is 5.4, and its counterexample. If the request is only an intent and the transition is validated when it commits, this case is the atomic one. |
| **5.6b** Restart after a partially recorded transition | the non-atomic record seen by a recovering owner | The half-switched run is all a restart can find, and the next step misreads it (5.5). With atomic recording there is no partial state to restart from. |
| **5.7/5.7b** Replay with today's record (one program per run) | v2 extends v1; v2 changes a schema | Replay either attributes v1's steps to v2 without noticing (the instructions agree), or rejects a valid admission (the schemas differ). Either way the identity of the program that ran is lost. |
| **6.1/6.2** Nondeterministic migration | data transform reads a host value | Without the value in the record, replay cannot reproduce the transition. With the value retained, it can. |
| **6.3** Migration drops an owed reply | migration rebuilds state without the request's source | H0 admits it, and the reply is dropped. Minimal refuses (carriage). |
| **7.1** Effect pending at the upgrade, handled by v2 | v2 awaits the same effect under the same schema | H0 refuses. Minimal admits, and the result is consumed once, by v2. |
| **7.2** Effect settled just before the upgrade, schema changed | v2 declares effect 1's output differently | H0 admits it (a known result is neither pending nor unknown), and the **result is received under another schema**. Minimal refuses (alignment). |
| **7.3** Unknown outcome across the upgrade | crash while in flight | Minimal admits it. v2 stays blocked exactly as v1 would. No result is invented and nothing is sent again. |
| **7.4** Effect done, destination before its request | migration to v2's start | H0 admits it, and v2 requests effect 1 again: a **second logical effect from an honest new intent**. No existing check refuses it, because the store sees a fresh intent, not a resend. |
| **7.5** Effect settled concurrently with the upgrade | — | Both orders are explored in every family scenario that has an effect open at the source position. In a single-writer store the two are separate commits, and the alignment check reads the state of the commit that applies the upgrade. |
| **8.1/8.2** Worker or supervisor upgrades alone, keeping the protocol | | Allowed under minimal. Mixed versions are safe here. |
| **8.3** Protocol change on both sides, as two separate upgrades | | Every mixed state is reachable. Protocol refusal and dropped reply. |
| **8.4** The same change on both sides in one commit | | No violation. This is possible only inside one store. |
| **8.5** Cross-store message admitted under v1 | receiver upgraded to a version that never reads it | H0: stranded message. The sender's settlement, "admitted", stays true (Phase 4I), and the message is never served. Minimal refuses. |
| **8.6/8.7** Retry after an upgrade | supervisor retries a failed worker | Retry from the root (today) silently reverts to v1. Retry on the current version does not. |
| **8.8** Consecutive upgrades v1 → v2 → v3 | v2 takes no step in between | No violation. Each hop is checked against the state it applies to. |

**Linearization (Q3).** In a single-writer store every one of these events is a commit, and commits are totally ordered. With atomic recording, the transition commit is the linearization point. Every history row and every admission before it belongs to the source version, and every one after it belongs to the destination. That is unambiguous given the store, but only if the record says where the transition is (INV-R1, INV-R3). Host scheduling chooses which order happens. It never makes the recorded order ambiguous. The two non-atomic recordings both break this: two-phase validates against one state and applies to another (5.4), and non-atomic leaves a committed state with no consistent version (5.5).

## 7. Theory

### 7.1 Setting and definitions

Fix a store with one trusted writer and a fixed semantics binding, the setting of Theorem 6.6 including hypothesis (W). A run x has a version sequence P₀, P₁, …, Pₖ. A **transition** τ = (x, n, Pᵢ, Pᵢ₊₁, μ, h) is committed at position n of x's history. μ is a retained, content-addressed migration, and h is the retained host input it reads, possibly empty. The commit of τ writes only the transition record and x's new state. Write σ for x's state at n and σ′ = μ(σ, h) for the state after τ.

- **Trace.** Tr(x) is the sequence of x's committed, externally meaningful events in its current generation: each message consumed (peer, port, schema), each message sent, each effect intent committed (effect site, declaration), and each result consumed. The peer projection Tr_q(x) keeps the events visible to peer q.
- **Obligations.** O(σ) is the set of: admitted, unconsumed observations of x; reply obligations, meaning requests consumed and not yet answered, together with the data that addresses the reply; effect intents of x without a consumed result, whether committed, authorized, attempted, known but unconsumed, or unknown, together with the data that names them for a later receive; terminal-notice and lifecycle awaits; and open collection cursors.
- **(A) Alignment.** There is a path of Pᵢ₊₁ from its initial state, its steps numbered by any increasing sequence, that reaches σ′ and whose trace is a permutation of Tr(x). On that path, every intent of x without a consumed result was committed at a site of Pᵢ₊₁ with the same effect declaration (capability, input schema, output schema).
- **(R) Residual protocol.** In every environment, Pᵢ₊₁ from σ′ and Pᵢ from σ commit the same sequence of peer-visible events, all peers taken together. Peer-visible events are the messages the run consumes and sends and its terminal outcome, compared up to a renaming of intent IDs. An environment answers each message receive, or leaves it unanswered, as a function of the run's earlier peer-visible events, and answers effects alike for both versions. *(Corrected 2026-12-22. The first version compared the set of projections of each peer separately, which forgets the order between peers and does not give Theorem 5A.1(5) with two or more peers: [06-proofs.md](06-proofs.md) §7.)*
- **(C) Carriage.** μ maps every obligation in O(σ) to the same obligation in O(σ′): the same observation identities, the same reply addresses and the same intent references.
- **(Δ) Determinism.** μ is a pure function of σ and h, and h is retained in τ.
- **(At) Atomicity.** The guard (A, R, C, Δ) is evaluated on σ, and τ is written, in one commit.
- **(V) Version-indexed record.** Each history row and each admission records, or can derive from τ records, the version in force at its commit position. A retry starts on the subject's latest version, or on a version recorded in the retry decision.

### 7.2 Theorem 5A.1 (conditional preservation under program evolution)

*Let a reachable store be extended with transitions that satisfy (At), (Δ) and (V). Then:*

1. *(History integrity) No transition modifies or removes a retained history row, observation, admission, intent, attempt, result, gate, release, adoption or settlement. Every step and every admission of x is attributed to exactly one version.*
2. *(Replay determinism) Replay reconstructs every row of every run, transitions included. This is Theorem 6.6 Part I, extended from one program per run to the version sequence.*
3. *(Effect safety) A transition dispatches nothing, records no result, and leaves every unknown outcome unknown. These are Theorem 6.6 Part III's safety properties, which hold unchanged across a transition.*

*If each transition also satisfies (A), (R) and (C), then:*

4. *(Retroactive consistency) For each generation of x, the full trace (source prefix, then destination suffix) is, up to a permutation of the prefix that was complete at each transition, a trace of the last version Pₖ. In particular, x commits no intent for an effect site that its past already committed, unless Pₖ itself would commit that site twice on a path with the same past. Every open intent is received under the declaration it was committed with.*
5. *(Obligation preservation) Every obligation in O(σ) is an obligation of σ′. Each peer q's projection of x's continuation is unchanged, so every obligation between x and q can be discharged exactly as it could without the transition, under the same environmental assumptions.*

### 7.3 Proof

Reviewed 2026-12-22 by a separate AI agent that was not told of any suspected weakness. It is not a human or machine-checked proof. The review found part (5) false under the first definition of (R), which is corrected in §7.1. See [06-proofs.md](06-proofs.md) §7.

**(1)** A transition commit writes only a transition record and the run's new state: x's version pointer, PC and data. It writes no row of the tables listed, which are append-only under the existing protocol. Attribution: by (V), each row's position n′ is compared with the positions of the transition records of its run; the version in force is the one after the last transition before n′. Admissions are ordered against transitions by the same commit order, since a single writer makes the order total. ∎

**(2)** Induction on the history positions of x, as in the proof of Theorem 6.6 Part I. Base: the initial state is read from the immutable `initial` column, as now. Step: an ordinary row at n′ is recomputed with δ applied to the version that (V) attributes to n′. That version is retained and content-addressed, so the recomputation is the one done at commit. A transition row at n is recomputed as μ(σₙ, h). μ is retained and content-addressed, σₙ is the state reconstructed so far, and h is retained (Δ). So the recomputation equals the recorded σ′. Admission rechecks use the version that (V) attributes to the admission's position, which is the version the admission was validated against. ∎

**(3)** Dispatch happens only through intents, attempts and gates. By (1) a transition writes none of them. A result is recorded only by settlement, receipt or adapter-result paths, never by a transition. An unknown outcome changes only through release, adoption, receipt or reconciliation records, and a transition writes none of these. ∎

**(4)** Induction on the transitions of a generation. For the first transition, (A) gives a path π of P₁ from its initial state with a trace that is a permutation of Tr(x) at n, ending in σ′. After n, x runs P₁ from σ′, so x's trace is (Tr(x) at n) followed by a continuation of P₁ from σ′. That is a permutation of the prefix of π's trace, extended by a continuation of π. So it is a trace of P₁ up to a permutation of the prefix. Later transitions compose: (A) for the next transition is stated relative to the trace accumulated so far. The second sentence of (4) follows, because a site committed in the prefix is committed on π, and a second commit of it after σ′ would be a second commit of it on a P₁ path. The third sentence follows from the declaration clause of (A). ∎

**(5)** (C) gives the first sentence directly. For the second, fix the outcomes of effects and a schedule, meaning which message, if any, each receive gets given what x has shown so far. The peers' programs are unchanged, so what they send x depends only on what x has shown them. They and the schedule are therefore an environment in the sense of (R), the same one for both versions. By (R) x commits the same peer-visible events in it, in the same order, so every peer has the same behavior. Every obligation between x and q that is discharged by messages is discharged in one exactly when it is in the other. ∎

### 7.4 What the theorem does not say

- **It is not a behavioral equivalence between "continue v1" and "continue v2".** Upgrades change behavior on purpose: v2 may request different effects after the transition. The theorem says the change is invisible to peers' protocol (R), consistent with v2 having run all along (A), and drops nothing (C).
- **It does not make externally observable effects equal.** The effects after a transition are v2's. A user who reads the world, rather than the protocol, sees the new behavior. That is the intended meaning of an upgrade, and it is why Theorem 4.8 does not apply (§7.6).
- **It is no stronger than Theorem 6.6.** Parts II and III's simulation obligations stay open. A transition neither discharges them nor makes them harder.
- **(A) and (R) are semantic conditions.** For straight-line programs they are decidable by comparing a prefix and a suffix, and that is what the model checks. For programs with branches, loops and data, both are reachability and trace-set equality questions. Phase 4G's fixpoint shows the kind of sound but incomplete analysis that could under-approximate them. Deciding them in general is not claimed (§9).

### 7.5 Necessity

Within the model's family, each of (A), (R) and (C) is needed: removing one, with the others kept, gives violating scenarios (§5). Removing (At) gives the two-phase and non-atomic counterexamples (5.4, 5.5). Removing (V) gives the replay counterexamples (5.7, 5.7b) and the retry reversion (8.6). Removing (Δ) gives 6.1. These are **bounded** necessity results. They show that no proper subset of the hypotheses suffices for these program shapes. They do not show that the hypotheses are the weakest possible. In particular, (R) as equality is stronger than needed. A destination that accepts strictly more message types, and never waits for one the peer will not send, should be safe. That refinement form is stated as a conjecture in §9.

### 7.6 Relation to Theorems 4.8 and 6.6

- **Theorem 6.6** is stated "under a fixed semantic version binding", with one program Pᵥ per run, and its Part I proof recomputes each row with that program. Theorem 5A.1(2) is the same induction with one more case, the transition row, and it needs (V) and (Δ) to go through. Without (V), the induction has no program to apply at a row before the transition (5.7). Without (Δ), it has no input to recompute the transition (6.1). Parts II and III are about recovery, not evolution, and they are unchanged.
- **Theorem 4.8** (conditional congruence, open) would let one substitute ≈^Δ_I-equivalent components in contexts. An upgrade is not such a substitution. v1 and v2 differ in external provenance and root debits, which Definition 4.6 includes, so they are not ≈^Δ_I-equivalent. (R) is a much weaker relation: equality of the events peers can see. Nothing here depends on Theorem 4.8, and nothing here proves it.
- **The single-host assumption.** (At) needs the transition and the state it reads in one atomic commit, which one store provides. It does not reach across stores. Phase 4H shows there is no cut that two stores' replays both agree on. So a protocol change between runs in different stores cannot be made atomic (§8.3).

## 8. Answers to the mandate's questions

### 8.1 Is waiting at `Receive` a safe point?

No. It is not sufficient: §5 and cases 5.1, 6.3, 7.2, 7.4 and 8.5. Within the bounds it is not necessary either: dropping it from the sufficient guard admits more upgrades with no violation. The safe point is "any commit at which (A), (R) and (C) hold". That includes a run between a request and its await (7.1, 7.3).

### 8.2 Effects

- **Pending** (committed, authorized or in flight): safe to carry if v2 awaits the same intent under the same declaration. That is the declaration clause of (A). The theorem's effect safety holds because the transition writes no effect records.
- **Unknown**: carried unchanged. v2 is blocked exactly as v1 was, and the existing release and adoption rules apply.
- **Settled but unconsumed**: the same as pending, and the result must be received under its original declaration (7.2).
- **Settled concurrently**: the two commits are ordered, and the guard reads the state of the transition commit.
- **Initiated by v1, handled by v2**: allowed under (A). This is the case that H0's "no open effect" clause excluded for no demonstrated reason.
- **What must never be allowed**: a destination position before an effect site the past already committed (7.4). The store sees a fresh intent, not a resend, so no existing effect rule refuses it. Only (A) does.

### 8.3 Supervisors, workers, children and stores

- A supervisor or a worker can upgrade alone if (R) holds (8.1, 8.2). Version uniformity is not required. Mixed versions are safe exactly when every pair that can coexist satisfies (R).
- A parent and a child can run different versions under the same condition. A child created after the parent's upgrade is created by the parent's new program, and its own version is whatever that program names (Phase 4F templates are content-addressed).
- A protocol change between two runs **in one store** can be one atomic step over both runs (8.4). In that case (R) applies to the pair's composed residual protocol, not to each side against the other's old version. The model's guard does not check this composed form. The witness uses alignment and carriage only.
- A protocol change between runs **in different stores** cannot be atomic. Every interleaving of the two upgrades is reachable, including a crash that leaves them mixed indefinitely (8.3). The smallest viable alternative is the expand-and-contract sequence. First, v1.5 on the receiving side accepts both the old and the new message. Then the sender moves to the new message. Then the receiver drops the old one. Each step satisfies (R) as refinement. This rests on the refinement conjecture in §9.
- **Cross-store settlement is unaffected.** A message admitted in store B stays admitted after B's upgrade (Theorem 5A.1(1)), so Phase 4I's rule that "admitted" cannot be falsified still holds. (R) is what stops the upgrade from stranding that message (8.5).
- **Retry**: today a retried generation starts from the root program, which silently undoes an upgrade (8.6). (V) requires the subject's current version, or a version that the retry decision records explicitly.

### 8.4 Evidence and determinism (Q4)

A transition must retain:

- the run and position;
- the source and destination program identities;
- the migration's identity;
- any host input the migration reads;
- the resulting state.

Replay must **both** re-execute the migration and compare its output with the retained state. Re-execution alone cannot detect a tampered record whose input was also tampered, and comparison alone cannot detect a wrong migration that produced the recorded state. Comparison with retained state is what the existing history rows already do for δ, and the migration is one more δ. Recording the source and destination hashes alone is not enough. They do not determine σ′ (6.1), they do not order admissions against the transition (5.7b), and they do not say that obligations were carried (6.3). A migration must be retained and content-addressed like a program. If it is written in ALAN's own reducer language, the existing determinism argument covers it. A host-language migration needs its inputs retained, as an admitted observation is.

## 9. Limits and open questions

- **Bounded model.** The family covers straight-line programs of up to five instructions, two effects, two ports, one peer, one crash and single-point migrations. Branches, loops, `ForEach` cursors, composition, invocations, budgets, dynamic templates, lifecycle permissions and more than two runs are outside it. The catalogue covers supervisors, retry, consecutive upgrades and recording modes with hand-written witnesses, not by enumeration.
- **Shared assumptions.** The model's replay is an account of retained data, not an independent reducer. The model and the theorem share their definitions of the conditions. The model tests that the definitions do their job on the family. It does not validate the definitions against the executor.
- **Conjecture C1 (refinement).** (R) can be weakened from equality to refinement. Each message that the peer may still send is admissible and is eventually received by the destination, and each message that the destination may send is one the peer still expects. If this holds, expand-and-contract is sound (§8.3). It is not tested here.
- **Conjecture C2 (decidability).** For ALAN programs without data-dependent loops, (A) and (R) are decidable by a product construction over the two programs' control graphs, and a Phase 4G-style fixpoint gives a sound, incomplete check in general. This is not attempted here.
- **Open: composed residual protocol for group upgrades.** The condition for an atomic step over several runs of one store is stated (§8.3) but not checked by the model's guard.
- **Open: budgets and authority.** A destination with different resource ceilings, permissions or template admissions interacts with Phase 4F's admission envelope and the request-authority rules. Whether a transition may lower or raise a run's envelope is not studied.
- **Open: cursors and composition.** `ForEach` cursors are keyed by instruction index, and composition binding is keyed by program. A migration must remap both. The model has neither.

## 10. Conclusion

Upgrading a running agent without losing its history or repeating its effects is technically defensible, but not on the terms first proposed. Two conditions do not make an upgrade safe: the run's position (waiting at `Receive`) and the absence of open effects. Safety comes from a relation between the run's past, the destination program and the run's peers: alignment, residual protocol and carriage, checked atomically when the transition commits. It also requires the store to record which version owns each step, which today's records cannot do. The strongest defensible guarantee is Theorem 5A.1. History is intact and replayable. The transition adds no effect, invents no result and keeps every unknown outcome unknown. The run then behaves as if it had run the new version all along, and every peer sees the same protocol. Protocol changes across stores are out of reach of a single transition and need a compatible intermediate version.

The [decision record](02-decision.md) recommends advancing to a production design, under the conditions above, scoped to protocol-preserving upgrades within one store.
