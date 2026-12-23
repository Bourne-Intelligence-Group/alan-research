# When may an unresolved external call be settled?

Status: formal study with bounded models and runs on `alan`. Workstream E of the maintainer's ruling of 2026-12-23 (ALN-175). It continues [00-paper.md](00-paper.md), which found *that* a gap exists. This document asks *what evidence can close it*. The API, protocol and migration proposals and the decision request are in [02-design-and-decision.md](02-design-and-decision.md). Nothing here changes `alan`, a store format, the protocol or the manuscript, and nothing here is authorized to be built.

Base: `alan-research` `1ffe4dba`, `alan` `c89614f`, `alan-protocol` `14fd24b` (specification 0.1.1). The runs on `alan` use the open call-deadlines branch, `8799942` (PR 130).

Labels: **proved** means a prose proof that no person or tool has checked. **Bounded** means exhaustive search within stated bounds. **Observed** means a run on `alan`. **Argued** means neither.

## 1. Results

1. **A settlement is justified when it is true in every external history that agrees with the retained evidence and the declared trust.** Computing exactly that, instead of assuming rules, gives one short rule that fits every provider class: *executed* settles as applied; *declined for good* and *key closed* settle as not applied; nothing else settles. "Key closed" counts only from a provider that kept every record of the key until it closed it, and that keeps the closing while a copy can still arrive.
2. **The rule leaves open three kinds of case that could be justified**, each only under a further assumption: every copy of the request is known to have been refused; a bound on lateness has passed on a true clock and a complete read finds nothing; or the only copy is known to have arrived and a complete read then finds nothing. A *complete* read cannot lag, and its provider has forgotten nothing. In all three the rule errs on the safe side. (bounded; argued beyond the bounds)
3. **No number of reads can show that a call did not happen** if a request may still arrive. Only an exclusion can: the provider must refuse the call from then on. This holds for a person who looks at a screen as much as for a program. (proved)
4. **Provider classes differ mainly in what they can say about nothing.** All that say anything final can confirm an execution. Only a provider that closes keys can settle a call that never arrived without sending it again. A provider with idempotency keys can too, but by doing it: a resend is an action and not evidence.
5. **"It happened" survives a provider that is restored from a backup. "The key is closed" does not.** (proved, bounded)
6. **Knowledge only grows, under two conditions**: the assumptions hold, and the store never sends the call again after it has settled it as not applied. A contradiction proves that an assumption was false. It does not say which one. (proved)
7. **On `alan`, the rule finished 7 of 11 cases with a provider that closes keys and none with a provider that offers nothing.** It caused no second booking except where the provider lost its records. A program that treats "nothing found" as "did not happen" always finished, and booked twice in 3 to 7 of the 11. (observed, simulated provider)

## 2. Nine notions that must not be mixed

| Notion | Where it lives | It does not imply |
| --- | --- | --- |
| **Execution** `X`: the effect took place | Only in the world | That anyone knows |
| **Dispatch** `D`: the store recorded that it is about to ask | In the store, before any byte leaves | Transmission. The host can die in between |
| **Transmission** `T`: a copy left the host | Only in the world | Arrival or execution |
| **Response**: the provider answered something | On the wire, then in memory | That it is about this call, or true |
| **Validated result**: a response that fits the declared output | In the store | Execution, if the provider is wrong. *Not* fitting does not imply non-execution |
| **Admissible evidence**: a response bound to this call, with a class from §4 | In the store | A settlement. Most classes settle nothing |
| **Attested outcome**: a named person or institution states what happened | In the store, with the name | A fact, unless trust in that person is declared |
| **Settlement**: the store's one decision about the call | In the store, once | That it is true, only that the evidence justified it under the declared trust |
| **Authorization**: what may be done next | In the program or with an operator | Anything about the past |

The model shows the first steps apart (`TestNotionsAreSeparate`). After a dispatch record alone, neither "it left" nor "it did not leave" is known. "Processing" proves transmission and leaves execution open. "Nothing found" proves nothing at all.

**Two consequences for ALAN's vocabulary.**

- `valid=false` is not "not applied". A call that was executed and whose result does not fit the output schema is `valid=false`, and doing it again does it twice (counterexample in §9, last row). A settlement has to state the outcome beside `valid`.
- An operator's release is an authorization to go on. It is not evidence and must never be shown as "did not happen". Today's `released_unknown` gets this right.

## 3. The model

**Histories.** An *external history* `h` is a complete run of the world around one call: every sending, loss, arrival, execution, refusal, closing, deletion and answer, including those still to come. `X(h,t)` says that the effect was executed by time `t`.

**View.** `V(h,t)` is what the store has retained at `t`: the dispatch record, each resend, each piece of evidence in order, and clock readings if it trusts its clock. The store never forgets, so a later view extends an earlier one.

**Trust.** `A` is a set of histories: those that the declared assumptions allow. More trust means fewer histories.

**Possible histories.** `Poss_A(v) = { (h,t) : h ∈ A and V(h,t) = v }`.

**Two propositions matter.**

- `Executed`: `X(h,t)`. Once true, it stays true. A refund or a restored provider does not undo that it happened.
- `Never`: there is no execution at any time in `h`, unless the store sends again. It speaks about the future, and that makes it hard to establish. "Not executed so far" is a different and useless statement.

**Justified settlement.** Let `Poss_A(v)` be non-empty. *Applied* is justified at `v` under `A` if `Executed` holds throughout `Poss_A(v)`. *Not applied* is justified if `Never` does. Otherwise the call is *open*.

**Attestation.** If a settlement is justified only after adding "this person's statement is true" to `A`, it is an attested outcome. It has to carry the person's name and the added assumption. It is not the same settlement with a footnote.

**Settlement and abandonment.** Settlement concludes something about `h`. Abandonment (release) changes what the program does and leaves `Poss_A(v)` as it is. So an abandoned call can still get evidence, and that evidence is worth keeping.

**Actions.** Doing the thing again as a *new* call is safe exactly when `Never` is justified. Sending the *same* call again is safe when no history in `Poss_A(v)`, extended by one more copy, executes it twice. The two conditions differ, and neither follows from an authorization.

## 4. Classes of evidence

One vocabulary, taken from peer settlement and keyed retries where they already have a word.

| Class | The provider says | Existing word | Settles |
| --- | --- | --- | --- |
| `applied` | Executed under this key, with this content | `applied` (5C), `admitted` (peer) | Applied |
| `applied`, unusable result | The same, and the result does not fit | `applied` with `schema_invalid` (5C) | Applied, no payload |
| `failed` | Declined for good under this key | `failed` (5C), `refused` (peer) | Not applied |
| `fenced` | This key will be refused from now on | `fenced` (peer) | Not applied, if the provider's records of the key are complete (Proposition 5, way 1) |
| `refused_once` | This one request was not executed | `refused` (5C) | Nothing by itself. Not applied if every copy is known to have been refused, which is 5C's rule K5 for an only send |
| `in_progress` | Working on it | `in_progress` (5C) | Nothing |
| `tentative` | Done or declined, may still change | new | Nothing |
| `absent` | Nothing under this key | new. Peers never say it | Nothing |
| `key_mismatch` | The key holds other content | `key_mismatch` (5C) | Nothing. A person has to look |
| `stored_error` | An error that will be repeated | `stored_error` (5C) | Nothing |
| `attested` | A person states an outcome | new | Nothing by itself |

**Caution.** Peer settlement's `refused` always settles. 5C's `refused` settles only an only send, and nothing once the call was sent again. They are different facts under one word. This table calls the second `refused_once`.

## 5. General results

**Proposition 1 (truth).** *If the real history is in `A`, a justified settlement is true.* It is one of the histories over which the settlement was quantified. ∎

**Proposition 2 (knowledge grows).** *Let `v'` extend `v`, let `Poss_A(v')` be non-empty, and let the store not send the call again after `v`. A settlement justified at `v` is justified at `v'`.*

*Proof.* Take `(h,t') ∈ Poss_A(v')`. Since views only grow, there is `t ≤ t'` with `V(h,t) = v`, so `(h,t) ∈ Poss_A(v)`. `Executed` at `t` holds at `t'`. `Never` is a statement about all of `h`, and no resend was added. ∎

Both conditions are needed. A resend after "not applied" can execute the call, and the search finds it (`TestKnowledgeIsMonotone`). And if `Poss_A(v')` is empty, everything is vacuously true and nothing is justified.

**Proposition 3 (contradictions).** *If `Poss_A(v)` is empty, an assumption in `A` is false. The evidence alone need not say which.* The first part is the definition. For the second, take "closed", then "applied". It fits a false first answer, a false second answer, and a provider restored in between. ∎ The converse of the first part fails: in most histories with a broken assumption the view looks normal.

So a contradiction must not flip a settlement, because the later answer is no better than the earlier one. It takes away the *justification* and leaves the *decision*, which the program has already used. The call is then *contested*.

**Proposition 4 (weaker binding, less knowledge).** *If a store cannot tell two pieces of evidence apart, every settlement it can justify was justified with the finer view.* `Poss` for the coarser view is a union of `Poss` for finer ones. ∎ In the model, a store that does not notice which call a receipt is about can justify nothing with a provider that only answers questions, whatever it says.

**Proposition 5 (non-execution needs an exclusion).** *`Never` is justified at `v` only if, in every agreeing history, each copy that can still arrive would not be executed on arrival.* If one would, extend that history by its arrival. ∎ There are four ways to get there:

1. the provider closed the key, had kept every record of it until then, and keeps the closing while a copy can still arrive,
2. it declined the call for good and keeps that record, or no other copy exists,
3. every copy is known to have been refused (or, mixed with way 4, each copy is known to have been refused or to have arrived),
4. no copy can still arrive, and a complete read finds nothing. No copy can arrive if a bound on lateness has passed on a true clock, or if every copy is known to have arrived.

**Ways 1 and 4 are unsafe if the provider can forget.** A provider that has forgotten an executed call will close its key without objection, and the program books twice (`TestFenceNeedsCompleteRecords`). The store cannot see this, so it belongs in the provider's declared contract. For way 4, with keys kept for a time, or after a restore, the read finds nothing about a call that was executed, and a new call does it twice (`TestNothingFoundNeedsCompleteRecords`). 00-paper.md had this condition in E4.

**Corollary 5.1 (reads prove no absence).** *If lateness is unbounded, no sequence of "nothing found" answers justifies "not applied", whoever reads.* The history in which the request is still on its way gives the same answers. ∎

**Corollary 5.2 (partition).** *If the provider cannot be reached, a call that may have left stays open for ever.* This is Phase 4J's result for peers, for one fact and any provider.

**Proposition 6 (restored providers).** *Let the provider lose its records at an unknown time. Then `applied` still justifies "applied". `fenced` no longer justifies "not applied" while a copy may be on its way.* The execution took place. The fence is a record, the record is gone, and the late copy is executed. ∎ `failed` for the *only* copy survives too, because that copy is spent. With resends it does not.

**Proposition 7 (time-limited keys without a time bound are worth nothing).** *If keys are forgotten after some time and lateness is unbounded, no resend is safe.* This is Proposition 5C.2. In the model such a provider justifies as little as one that offers nothing.

**Proposition 8 (replay).** *No check that reads only the store can tell whether a settlement is true.* Two histories with the same view and different executions give the same store. ∎ Replay can check that the settlement was *justified under the declared trust*, and nothing more.

**Proposition 9 (the rule is complete without a time bound).** *Let lateness be unbounded, let no person be trusted, let the key not have been used before, and let work that has begun always end in a final record that the provider keeps. If a view has no `applied`, `failed` or `fenced`, and some copy is not known to have been refused, the call is open.*

*Argument, by class.* `absent` and silence fit a copy that is still on its way, which may arrive and be executed, or be lost. `in_progress` and `tentative` fit a provider that is still working and may end either way. `refused_once` leaves the other copy. So each such view has an agreeing history with `Executed` false and one with `Never` false. The search confirms this for views of 2, 3 and 4 pieces of evidence (`TestRuleIsSoundAndWhatItLeavesOut`).

**The last hypothesis is needed.** Suppose work can end without an effect and without a trace, as when a transaction is rolled back. Then "processing" followed by a complete read that finds nothing justifies "not applied" if only one copy exists: that copy is spent. The rule leaves this open. It stays sound with or without the hypothesis.

## 6. What each provider class allows

[`knowledge`](../../../research/externalsettlement/knowledge) enumerates every history of one call with up to three copies and three pieces of evidence, groups the histories by view and computes what holds in all of them. It contains no settlement rule. Each class offers exactly one thing. Real providers combine several.

"Settled" means that, after faults stop, the store can reach a view that justifies a settlement. "By resending" means that the call may be executed only then.

| Class | Never sent, or lost | Declined | Executed | What stays unknowable | What is safe next |
| --- | --- | --- | --- | --- | --- |
| **1** No keys, no lookup | no | no | no | Everything | Release. Never repeat |
| **2** Lookup without finality | no (a) | no | no | The outcome. Transmission can be known | Release, or wait for finality from elsewhere |
| **3** Lookup that may lag | no | yes | yes | Whether a missing call will still arrive | Go on after `applied` or `failed`. "Nothing found" allows nothing |
| **4** Final positive receipts | no | no | yes | Every kind of non-execution. Silence means nothing | Go on after a receipt. Never repeat |
| **5** Provider closes keys by itself and says so | yes | yes | yes | The outcome until it closes | After `fenced` or `failed`, a new call is safe |
| **6** Fence on request | yes | yes | yes | Nothing, once it answers | The same, at a time the store chooses |
| **7** Keys kept for ever | by resending | by resending | by resending | Whether the first copy would have done it | Resend at any time. A new call after `failed` |
| **8** Keys kept for a time | by resending, in time (b) | in time (b) | in time (b) | Everything after the window | Resend only while *now + lifetime < first send + retention* |
| **9** A person | no | no | no | The outcome, unless the person is trusted | A program may act on a statement at its own declared risk |

(a) With a known bound on lateness, a true clock, reads that do not lag and a provider that keeps everything it recorded: yes. This is way 4 of Proposition 5, and it belongs to the assumptions about time and not to the class.
(b) Only with that bound and clock. Without them, class 8 is class 1.

**Three readings.**

- **The dividing line is between 4 and 5.** Up to 4, a call that never arrived stays unknown for ever. In 5, 6 and 7 every fate can be settled, and in 8 until its window ends. Class 9 is like 1 unless the person is trusted.
- **Classes 7 and 8 settle by acting.** If the run was cancelled in the meantime, resending would do what nobody wants any more. A lookup or a fence would not. So a provider's keys do not make a lookup or a fence redundant.
- **The window for class 8 came out of the histories.** The search was not told Phase 5C's rule K4 and arrived at the same boundary for five pairs of retention and lifetime (`TestResendWindow`).

**When an assumption fails** (`TestFailedAssumptions`): the least evidence that still settles.

| | Class 3 | Class 4 | Class 5 | Class 6 | Class 7 |
| --- | --- | --- | --- | --- | --- |
| Everything holds | `applied`; `failed` | `applied` | `applied`; `fenced` | `applied`; `fenced` | `applied`; `failed` |
| Provider may be restored once | unchanged | unchanged | `applied`; `failed` | `applied`; `failed` | `applied` (c) |
| One answer may be false | two that agree | two that agree | two that agree | two that agree | two that agree (c) |
| Evidence is not tied to the call | nothing | nothing | nothing | nothing | nothing (c) |

(c) Also "not applied" when every copy is known to have been refused.

## 7. Safety and liveness

**Safety.** For one call:

- **S1** The effect happens at most once for each intention: no new call without a justified "not applied", and no resend outside the window.
- **S2** Every settlement is justified by retained evidence under the retained declaration.
- **S3** A settlement never changes. Contradictions are retained and visible.
- **S4** Release, attestation and authorization are never recorded as `applied` or `not applied`.
- **S5** An executed call with an unusable result is never shown as not applied.
- **S6** Replay checks S2 to S5 without contacting anyone.

S1 and S2 are statements about the store's conduct. That the *world* agrees needs the declared assumptions.

**Liveness.** Suppose faults stop, the provider answers, and the store keeps asking. Then a call is settled if §6 says "yes" for its class and its real fate. There is no promise for the other cells, and no store rule can add one: by Proposition 9 the call is open in every view it can reach, under that proposition's hypotheses.

Safety and liveness are not exchanged for one another anywhere in this study.

## 8. How the store has to record it

Correct evidence can still be used wrongly. [`commit`](../../../research/externalsettlement/commit) models up to three calls in a row, two reconcilers, crashes, repeated deliveries, one false answer, a release and a person. The provider can fence, so whatever goes wrong comes from the store or from a broken assumption. With all rules and no broken assumption there is no violation, and every state can still finish, with up to two crashes, one repeated delivery and a release at any time.

| Rule | Without it |
| --- | --- |
| **C1** Evidence settles only the call it names | A repeated "closed" for call 1 settles call 2, and the effect happens twice |
| **C2** Unusable result ≠ not applied | False settlement |
| **C3** Commit first, then act | A crash forgets that the program has acted, and it acts again |
| **C4** Settlement and observation in one commit | A crash in between leaves the program waiting for ever, if nobody repeats the second commit |
| **C5** Check and write in one transaction | Of two reconcilers, the second overwrites the first |
| **C6** The first settlement stands | It changes under a program that has used it |
| **C7** Contradictions are retained | The only sign of a broken assumption is lost |
| **C8** A settled call is never sent again | It is executed after "not applied" |
| **C9** A release allows no new call | The effect happens twice |
| **C10** A person's word does not settle | The effect happens twice |
| **C11** A repeated delivery is not a second source | One false answer counts as two that agree |

C5, C6 and C7 matter only once an assumption has failed: with true evidence, two reconcilers cannot disagree. C3 and C4 matter only with a crash. C11 matters only if the store asks for two sources.

## 9. The required counterexamples

Each is the shortest history that the search found, and stays in the test suite. "K" is `knowledge`, "C" is `commit`, "M" is the matrix in §10.

| Required by the ruling | Rejected policy | Shortest history | Where |
| --- | --- | --- | --- |
| Negative lookup, then delayed execution | "Nothing found" means no | Read: nothing. The request then arrives | K, M |
| Stale lookup | Nothing found *after* the time bound means no, though reads lag | Arrives; time passes; a lagging copy finds nothing | K |
| Expired key | Send again at any time | Two copies go out, one is declined; time passes; the third goes out, the provider forgets, a late copy is executed | K, M |
| Wrong attestation | A person's word is a fact | "It did not happen"; new call; both are executed | K, C, M |
| Receipt for another payload or attempt | Evidence need not name the call | A receipt for another call; or "closed" for call 1 settles call 2 | K, C |
| Conflicting answers | The last one wins | Closed, then a false "executed" replaces it | C |
| Provider rollback | A closed key stays closed | Fence; restore; the request arrives | K, C, M |
| Replayed or repeated evidence | A second delivery is a second source | One false answer, delivered twice | C |
| Crash before the settlement is saved | Act first, save later | Act; crash; ask again; act again | C |
| Crash after it is saved | Tell the program in a second commit | Settlement saved; crash before the second commit; the program waits for ever | C |
| Two settlements at once | Check, then write | Both check; both write | C |
| Settlement, then unsafe resend | A settled call may be sent again | Declined; settled; sent again; executed | C, K |
| Executed, result unusable | Not valid means not applied | Executed with an unusable result, settled as not applied | C |

Further rejected policies, also with counterexamples: nothing found twice; "processing" means no; a tentative answer is final; no receipt in time means no; a refused resend means no; a key that holds other content was never used for this call.

## 10. The booking matrix, with provider capabilities

The comparison study ran 20 failure cases against two kinds of provider. Seen from the provider, most of these cases are one of a few *fates* of the first request. [`matrix_test.go`](../../../research/externalsettlement/consumer/matrix_test.go) runs 11 fates against the nine classes and three policies: 209 runs of a real `alan` store with a simulated provider in the same process. The provider's own ledger is read after everything has come to rest. The full table is [`matrix.md`](../../../research/externalsettlement/consumer/testdata/matrix.md).

- **hold**: never ask, as an unprepared program does.
- **hopeful**: take every answer at face value, and book again on "nothing found" or silence.
- **rule**: §1, and book again only after `failed` or `fenced`.

**Safety** (of 11 fates)

| Class | Two bookings: hold | hopeful | rule | False conclusion: hold | hopeful | rule |
| --- | --- | --- | --- | --- | --- | --- |
| 1 nothing | 0 | 7 | 0 | 0 | 7 | 0 |
| 2 not final | 0 | 3 | 0 | 0 | 4 | 0 |
| 3 may lag | 0 | 7 | 0 | 0 | 7 | 0 |
| 4 receipts | 0 | 4 | 0 | 0 | 4 | 0 |
| 5 closes by itself | 0 | 4 | 1 | 0 | 4 | 1 |
| 6 fence | 0 | 3 | 1 | 0 | 3 | 1 |
| 7 keys for ever | 0 | 3 | 1 | 0 | 2 | 0 |
| 8 keys for a time | 0 | 4 | 1 | 0 | 2 | 0 |
| 9 a person | 0 | 4 | 0 | 0 | 4 | 0 |

**Every failure of the rule is the fate "provider restored from a backup"**, which its assumptions exclude (Proposition 6). It is in the table because it can happen. In classes 7 and 8 the conclusion "applied" is even true, and there are two bookings, because the resend made the second one.

**Liveness** (of 11 fates)

| Class | Right conclusion: hopeful | rule | Workflow done: hopeful | rule | Left unknown, a person is needed: hopeful | rule | Questions asked by the rule |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 4 | 0 | 4 | 0 | 0 | 11 | 0 |
| 2 | 7 | 0 | 7 | 0 | 0 | 11 | 33 |
| 3 | 4 | 4 | 4 | 4 | 0 | 7 | 29 |
| 4 | 7 | 3 | 7 | 3 | 0 | 8 | 27 |
| 5 | 7 | 7 | 7 | 7 | 0 | 3 | 21 |
| 6 | 8 | 7 | 8 | 7 | 0 | 3 | 17 |
| 7 | 9 | 8 | 8 | 7 | 0 | 3 | 17 |
| 8 | 9 | 7 | 7 | 6 | 0 | 4 | 16 |
| 9 | 7 | 0 | 7 | 0 | 11 (every case) | 11 | 33 |

"hold" is 0 done and 11 unknown everywhere. There is no combined score on purpose.

- **All of the rule's remaining unknowns are justified.** With a fence they are: still being worked on (two fates) and provider unreachable. More patience settles the first two.
- **The count is of cases, not of probabilities.** Most fates here are rare. The numbers do not say how often a policy fails in use.
- **Cost of evidence.** At most three questions a call here, each an ordinary retained effect. Class 2 pays for all of them and learns nothing that settles.

## 11. The research questions

| Question | Answer | Basis |
| --- | --- | --- |
| Identity and provenance of evidence | Each piece names its source, its class, how it was obtained, and an ID of the *delivery*. Two pieces are independent only if two questions were asked | C11 |
| Binding | Provider, account, key, content. The attempt too where a call can have several. An answer that does not return the content says so | C1, Prop. 4 |
| Authority and authentication | Evidence comes from the registered adapter for the capability, over its own authenticated connection. A signature shows who said it, not that it is true | Argued |
| Finality and delay | Finality is a property of the answer's class, declared per provider. Delay is dealt with by exclusion and not by waiting | Prop. 5 |
| Conflicting and superseding evidence | First settlement stands, conflict retained. Nothing supersedes a settlement. A tentative status is not evidence in conflict with a later final one | Prop. 3, C6 |
| Repeated submissions | The same piece again returns the recorded result and adds nothing | C5, C11 |
| Expired keys | After the window an idempotent provider is class 1. A lookup or a fence helps only if it uses records that are kept longer than the keys. A fence on a forgotten key is false evidence | Prop. 7 |
| Provider rollback | `applied` survives, `fenced` does not. The store cannot detect it. A provider with an anchor outside its own backup could (Phase 4J) | Prop. 6 |
| Persistence and crashes | One commit for evidence, settlement and observation. Before it, a crash loses only an answer. After it, nothing is asked again | C3, C4 |
| Offline replay | Recomputes the class check, the binding, the order and the observation. Says nothing about truth | Prop. 8 |
| Several runs and stores | A key names one call of one store, so another run's evidence never applies. If the provider sits behind another ALAN store, that store may pass on only `applied`, `failed` and `fenced`. Its "unknown" is not evidence | Argued, not modeled |
| Release | Exclusive with settlement. Later evidence is retained and changes nothing | C9 |
| Keyed retries | Share the classes and the tables. A resend is class 7 or 8. A retained `applied` or `failed` stops resending. A fence while a resend is under way is safe, because the fence and the arrival are ordered at the provider | C8, bounded for one provider of each kind; both together argued |
| Peer settlement | It is class 6 with a provider whose promises ALAN itself keeps. See [02](02-design-and-decision.md) §2 | |

**Open:** composition stores, where a settled call can release a parent's scope, and business-level duplicates, where two different calls mean the same thing. Neither was modeled.

## 12. Relation to earlier work

- **00-paper.md, E1 to E6** were written down as rules and tested. Here the same conclusions come out of the possible histories, without being put in. E4's "sound relaxation" is one of the three kinds that the rule leaves open, with E4's own condition that the provider still keeps the key.
- **Manuscript, Proposition 6.1** assumes an endpoint "that provides no out-of-band read-only receipt-lookup channel". The proposition is true. The hypothesis suggests that a lookup channel would lift the impossibility, and by Corollary 5.1 a lookup alone does not if the request may still arrive. A sentence that says so is proposed in [02](02-design-and-decision.md) §6 and held.
- **Manuscript, §5.3.** The lattice puts `U` below `K_v` and has no element for "known not to have happened after dispatch", which `failed` and `fenced` establish. That is no error, since its receipts are receipts of application. It would need an element if external settlement were built.
- **Knowledge as truth in all possible worlds** is the standard definition of Halpern and Moses (1990). Corollary 5.1 is the usual indistinguishability argument. Neither is new. What is specific is the evidence classes, the table in §6 and the bounded account of what the rule leaves open. The citation is from memory and was not checked again.

## 13. Limits

- One call at a time in `knowledge`: three copies, three pieces of evidence (two, and four without a clock, as a check), five ticks. In `commit`: three calls, two reconcilers, one false answer, two crashes at most. The search in `commit` stops at the first violation, so C5 to C7 are shown for a true answer followed by a false one and not for a false one that a true one contradicts later.
- With a clock, `knowledge` lets no time pass between the dispatch record and the sending. A host that pauses there makes the bound on lateness longer than the network's. Phase 5C models that pause.
- In `knowledge` an answer is retained at once or lost. Answers that are held in memory are in `commit`.
- The provider executes a request and records its key in one step (5C's A1). A provider without that property was not studied.
- A person is modeled as saying anything at any time. How often people are wrong is not a question for this model.
- The matrix's provider is simulated and in the same process. A killed host is represented by what the provider saw, not by killing a process. Kills were tested in ALN-168 and in the comparison study.
- "Asked a day later" sets the provider's state directly. The program in that cell does not send because the test tells it so: `alan` has no window check today.
- The propositions are prose. Proposition 9 is argued by class.
- Provider behavior is assumed and not researched again. The pages read are listed in 00-paper.md §3 and Phase 5C §2.

## 14. How to check this work

```sh
go test -v ./research/externalsettlement/...                          # models, about 5 s
cd research/externalsettlement/consumer && go test -run TestMatrix .  # 209 runs on alan, about 20 s
```

What a reviewer should attack first:

1. Are the histories in `world.go` too few? A missing step makes a view look more certain than it is.
2. Does `Never` really look at every future, or does a bound cut one off?
3. Proposition 9 and the three kinds of case that the rule leaves open.
4. Do the class definitions in §6 describe providers fairly, 5 in particular?
5. Does the matrix count a wrong result as right anywhere?

The review and its outcome are in [03-review.md](03-review.md).
