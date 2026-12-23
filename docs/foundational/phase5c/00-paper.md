# Phase 5C: retrying an unknown outcome under the provider's idempotency key

Status: research result with an independent bounded model and executable witnesses (Sprints I149, base `alan-research` `a40dc914`, `alan` `651b7b62`). Nothing here changes the executor, a store format, a registry, a public API, the manuscript or runtime behavior. The model is [`research/keyedretry`](../../../research/keyedretry). The proposed design and the open decisions are in [01-decision.md](01-decision.md). §1 was committed before the model was written and has not been changed since.

## Abstract

When a call is sent and the answer is lost, ALAN stops and waits for a person. Many providers accept an idempotency key: send the same request again with the same key, and they will not act on it twice. This phase asks when a store may use that to retry by itself.

It may, under nine rules, but having a key is not enough. Providers forget keys, often after 24 hours, so a resend must *arrive* before the key can have been forgotten, counted from the *first* send. The answer to a resend also needs care. "Unauthorized", "rate limited" or "already in progress" says that the resend was not executed. It says nothing about the first send, which may have been. A store that reads it as "the call failed" invents an outcome.

In a bounded model of one effect, the full rule set had no violation, and dropping any one of the nine rules gave a counterexample. So did dropping any one of seven assumptions about the provider, the network and the clock. The log can show that the rules were followed. It cannot show that the assumptions held.

One assumption is different in kind from anything ALAN relies on today: a host clock that is set back while the host is down can turn a retry into a duplicate. No rule over the store can prevent that. If the provider accepted a deadline inside the request, the problem would disappear, but none of the providers read for this study documents one.

## 1. Research design

### 1.1 Questions

- **Q1.** An effect was sent and its outcome is unknown. The provider deduplicates by key. Under which assumptions about the provider, the network and the clock may the store send it again without a person, and still never cause it to be applied twice?
- **Q2.** What may the store conclude from the answer to such a resend?
- **Q3.** What must the log retain so that Replay can check that every resend was allowed?
- **Q4.** How does a resend interact with an operator's release (Phase 4E), a crash, a second send in flight, and a clock that is wrong?

### 1.2 Hypotheses

- **H0a (the key is enough).** If the provider deduplicates by key, any resend with the same key is safe.
- **H0b (a window check is enough).** It is safe to resend while the time since the last send is less than the provider's retention period W.
- **H0c (an answer is an answer).** Whatever the provider answers to a resend is the outcome of the effect.
- **H1.** A resend is sound under rules K1 to K9, given assumptions A1 to A7.

| Rule | Statement |
| --- | --- |
| K1 record first | Every send, the first included, is committed with its number, clock reading and owner epoch before any byte leaves |
| K2 same key | Every send of an effect carries the key of its first send |
| K3 same bytes | Every send carries the wire bytes of the first send |
| K4 window | A resend is committed only if its reading plus L is before the reading of the *first* send plus W |
| K5 a refusal is about one send | An answer that says "this request was not executed" settles the effect as not applied only if that send is the only one |
| K6 a stored error is not an outcome | A stored answer that does not say whether the effect was applied leaves it unknown |
| K7 no send after an end | Nothing is sent after the effect is settled or released |
| K8 release by the last send | An operator may release only when the *latest* send belongs to an ended owner epoch |
| K9 same scope | Every send goes to the endpoint, account and region of the first one |

| Assumption | Statement |
| --- | --- |
| A1 atomic | The provider records the key and applies the effect in one atomic step |
| A2 retention | The provider keeps a key for at least W after it first recorded it |
| A3 lifetime | A send reaches the provider within L of its commit, or never |
| A4 clock | The host clock runs true from the first send to the last |
| A5 truthful | A stored answer describes what happened under that key |
| A6 exclusive | A second request under a key that is still executing is not executed |
| A7 one arrival | One recorded send reaches the provider at most once |

### 1.3 What counts as a result

- H1 is falsified by one violation under all rules and all assumptions.
- Each rule and each assumption is dropped on its own. It is called needed only if dropping it gives a violation within the bounds. Otherwise it is reported as not shown to be needed.
- The full set must resend, settle an effect as applied after a resend, settle one as not applied, and release one. Otherwise zero violations is vacuous.
- A counterexample must name an invariant and a path that reaches it.
- Bounded results are reported as bounded.

### 1.4 Method

- What providers document about their keys, read from their own pages.
- An independent bounded model (`research/keyedretry`) of one effect: a store, a network, a provider and a clock. It imports nothing from the executor.
- A log check written separately from the explorer, which sees only the log, tested on valid and forged logs.
- Witnesses of what the research executor and Go's HTTP client do today.
- A prose argument for what the rules guarantee, and for what no rule can.

## 2. What providers document

Read on 2026-12-23 from the providers' own pages, some through copies stored earlier (Resend's from October, Amazon SQS's from November). No request was made to any of them.

| Provider | Keeps a key for | Different request, same key | Same key while the first still runs | Worth noting |
| --- | --- | --- | --- | --- |
| [Stripe, API v1](https://docs.stripe.com/api/idempotent_requests) | at least 24 hours | error | `409`, retry later | Stores and repeats `500` answers too, and calls their outcome [indeterminate](https://docs.stripe.com/error-low-level). Says to retry only within 24 hours of the *original* request, and after that with neither the old key nor a new one |
| [Resend](https://resend.com/docs/dashboard/emails/idempotency-keys) | 24 hours | `409` | `409`, another code | |
| [Adyen](https://docs.adyen.com/development-resources/api-idempotency) | 7 to 14 days | not read | not read | Keys belong to the company account |
| [PayPal](https://developer.paypal.com/api/rest/reference/idempotency/) | varies by API | not read | the second may fail | A repeat returns the *current* status, not the first answer. Not every API supports it |
| [Amazon SQS FIFO](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/using-messagededuplicationid-property.html) | 5 minutes | not read | not read | A repeat is acknowledged and not delivered |
| [Amazon EC2](https://docs.aws.amazon.com/ec2/latest/devguide/ec2-api-idempotency.html) | not stated on that page | error | not read | Per Region, or per Availability Zone |

The [IETF draft](https://www.ietf.org/archive/id/draft-ietf-httpapi-idempotency-key-header-09.html) for the `Idempotency-Key` header (version 09, still a draft) leaves expiry to the provider and says that it should be published. It suggests `409` for a request that is still being processed and `422` for a key reused with another payload.

[Amazon's own guidance](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/) to API builders says that recording the key and making the change must be atomic, which is A1.

Three observations:

- Expiry varies by a factor of thousands, from 5 minutes to 14 days. A window has to be declared per capability. There is no safe default.
- Stripe's advice contains K2, K3, K4 and K6 in prose.
- None of these pages says how late a request may arrive (A3).

## 3. What exists today

Witnesses are in [`executor_test.go`](../../../research/keyedretry/executor_test.go).

- **Adapters never resend.** That is today's rule, and in the model it is the row "never resend": no violation, and an answer lost in a crash never settles.
- **The raw external profile does resend, without a window.** An unknown request with the `idempotent` profile is sent again, with its original key, on every later `Run`. Against an endpoint that forgets keys, three runs apply it three times. The store holds one attempt row in every case, so the resends leave no trace (`TestRawProfileTrustsTheKeyForEver`). The profile accepts only literal loopback addresses and serves test fixtures whose keys never expire, so nothing in use is wrong. It is H0a in code, and it must not be the pattern for real providers.
- **Go's HTTP client resends by itself.** If a `POST` carries an `Idempotency-Key` header and a kept-alive connection dies before the first byte of the answer, `net/http` sends it again without telling the caller. In `TestGoClientRepeatsAKeyedRequest` one call makes two requests, the first is applied, and the caller sees only the second's `409`. An adapter that reports that as "failed" has invented an outcome, *today*, with no resend by ALAN. The adapters in both repositories that send a `POST` are safe: they set no such header and leave the client no way to rewind the body. The third case tests Phase 4D's rule, a fresh transport per call without a rewindable body, and it holds with the header too. An author's own adapter may not be. This is assumption A7, and it is why adding the header alone is not harmless.

## 4. The model

**Store.** One effect, up to three sends. Each record holds a number, a clock reading, an owner epoch, the key, the bytes and the scope. The first answer that may settle the effect does so. An operator may release it.

**Hosts.** Up to three owners, one after another. A crash loses the sends that have not left and the answers that have not been recorded. It does not recall what is on the network. A live owner may resend while an earlier send is still in flight.

**Network.** A send reaches the provider at any time within its lifetime, or never. An answer reaches the owner that sent the request at any time while it lives, or never.

**Provider.** A request under an unknown key is refused before execution or starts to execute, which records the key. Execution ends in one of four ways: applied; failed for good; and two that store an error without saying whether the effect was applied. A known key gives the stored answer. After W, the provider may or may not have forgotten it.

**Bounds.** Four pairs of window and lifetime, (2,0), (3,1), (4,1) and (4,2), in ticks. Real time runs two ticks past W + L. With A4 dropped the clock may start wrong by two ticks and step by two once.

| Violation | Invariant it breaks |
| --- | --- |
| `applied_twice` | The effect is applied at most once |
| `invented_outcome` | "Applied" is recorded only if it was, and "not applied" only if it was not and never will be |
| `sent_after_release` | No send leaves the host after the program was told that the outcome is unknown and went on |
| `applied_other_request` | Only the request that the program committed is applied |
| `send_without_record` | Every send that leaves has a record |

**What the model does not cover.** Several effects, the program's own control flow, composition, wait deadlines, restores from backup, more than three sends or owners, and clocks that drift. It is not the executor.

## 5. Results

21,256,973 states for the rows of this table. Report: [`family.json`](family.json). To reproduce, in about 70 s: `KEYEDRETRY_FULL=1 KEYEDRETRY_OUT=/tmp/family.json go test -v ./research/keyedretry`. "Log" says whether the log check rejects the violating histories.

| Dropped | Bounds with a violation | What goes wrong | Log |
| --- | ---: | --- | --- |
| **Nothing** | **0 of 4** | | |
| K1: a resend is not recorded | 4 | sent after a release | cannot show it |
| K2: a new key | 4 | applied twice | rejects all |
| K3: rebuilt, different bytes | 4 | another request is applied | rejects all |
| K4: no window (H0a) | 4 | applied twice | rejects all |
| K4: counted from the latest send (H0b) | 4 | applied twice | rejects all |
| K4: lifetime ignored | 3 | applied twice | rejects all |
| K4: one tick later | 4 | applied twice | rejects all |
| K5: any refusal settles | 4 | invented outcome | rejects all |
| K6: a stored error settles | 4 | invented outcome | rejects all |
| K7: resend after a release | 4 | sent after a release | rejects all |
| K7: resend after a settlement | 4 | invented outcome | rejects all |
| K8: release judged by the first send | 4 | sent after a release | rejects all |
| K9: another region or account | 4 | applied twice | rejects all |
| A1: key and effect not atomic | 4 | applied twice | cannot show it |
| A2: key forgotten early | 4 | applied twice | cannot show it |
| A3: no bound on lateness | 4 | applied twice | cannot show it |
| A4: the clock steps | 4 | applied twice | cannot show it |
| A5: a stored answer is untrue | 4 | invented outcome | cannot show it |
| A6: a concurrent request executes | 4 | applied twice | cannot show it |
| A7: one send arrives twice | 4 | invented outcome | cannot show it |

The case without a violation for "lifetime ignored" is the one with lifetime 0, where the rule says nothing.

**The full rule set is not vacuous.** It reaches states that resent, settled as applied and as failed through a resend, settled through a refusal, and released after a resend. Where the effect was applied and its answer died with the owner, today's rule never settles. The full rule set can, as long as the window is open and an owner is left.

**Readings.**

1. **H0a, H0b and H0c are false.** H0a: applied, wait past the window, resend. H0b: three sends, each soon after the one before, and the third arrives after the provider has forgotten the first. H0c: send twice, the *first* is refused, record "failed", and then the second is applied.
2. **The window is exact.** One tick more fails. It has to include the time that a request may still spend on its way, the pause of a host between its commit and its send included.
3. **A refusal changes meaning after the first send.** On a first and only send, "unauthorized" means that nothing happened. On a resend it means that nothing happened *this time*. Phase 4D's `connect_failed` is in the same class. An adapter sees one call and cannot tell the two cases apart, so the store has to.
4. **Release has to look at the latest send.** With resends, the epoch rule of Phase 4E, applied to the first dispatch gate, lets an owner release an effect that it is itself about to send again.
5. **An owner need not wait for the first send to end.** A6 covers overlap, as the peer's fence did in Phase 4I.
6. **A check for a clock that runs backwards is not enough.** Refusing a resend whose reading is below an earlier one still fails when the clock steps back by less than the time that passed (`TestBackwardCheckIsNotEnough`).

**The log check** is written from the rules and shares no code with the explorer. It accepted all 600 distinct logs of the full rule set and rejected all 6,365 forged ones, of nine kinds. It cannot detect a last send that left no record, nor a log cut off at the end. The admission log's hash chain covers edits, with the limits that it already has.

## 6. What the rules guarantee

Setting: one store with one trusted writer, whose owner epoch ends only after its transports end (Phase 4E, R1).

**Theorem 5C.1.** *Under K1 to K9 and A1 to A7, for one effect:*

1. *It is applied at most once, and only with the bytes the program committed.*
2. *If the store settles it as applied, it was applied. If the store settles it as not applied, it was not and never will be.*
3. *After a release no send of it leaves the host.*
4. *Replay can check K2 to K9 from the log, without a clock and without sending.*

*Proof.* Let r₀ be the reading at the commit of the first send and t₀ the real time then. (1) By K4 every resend is committed at a reading r with r + L < r₀ + W, so by A4 at a real time t with t + L < t₀ + W. L is less than W, or no resend is allowed. By A3 every send arrives before t₀ + W. Suppose some arrival starts an execution, and let the earliest one do so at a ≥ t₀. By A1 the key is recorded in that step, and by A2 it is kept until at least a + W ≥ t₀ + W. By K2 and K9 every later arrival looks up the same key in the same place, and it comes before t₀ + W, so it finds the key. It is not executed, by A6 if the first is still executing and by A1 otherwise. So there is at most one execution, and by K3 it is of the committed bytes. (2) An answer "applied" is true by A5. An answer "failed" means that the one execution applied nothing, and by (1) there is no other. A refusal settles only if there is one send. By A7 its only arrival was not executed, and by K7 no other send follows. Nothing else settles, by K5 and K6. (3) By K1 the latest recorded send is the latest send. By K8 its owner's epoch has ended, so its transports have, and by K7 there is no later send. (4) Key, bytes, scope, number, reading and epoch are in the send records, and the settling answer is retained with its class and its send. Each rule compares these. ∎

**Corollary (clock error).** *If the clock's error changes by at most ε between any two sends of the effect, K4 with r + L + ε < r₀ + W gives the same result.* The proof of (1) needs only that a resend at real time t satisfies t + L < t₀ + W.

The theorem is argued in prose. It has not been independently reviewed or machine-checked. The model shares its rules, so it tests that they do their job within the bounds, not that they are the right rules. Settling is not guaranteed: if no answer comes within the window, the effect stays unknown.

## 7. What no rule can do

**Proposition 5C.2 (lateness).** *Let the provider keep keys for a finite time and let requests arrive arbitrarily late. Then no store that ever resends is safe, whatever its rule.*

*Proof.* Take a run in which the store resends. Hold the first send on the network. The resend arrives, is applied, and its key is later forgotten. Then the first send arrives and is applied. Until the resend, the store saw the same as in the run without this delay, so its rule allowed the resend. ∎

**Proposition 5C.3 (clock).** *Let a rule be any function of the store's contents and the host's clock readings. If it ever resends after the host was down, there are two executions with the same contents and readings, one in which the key is still kept and one in which it has been forgotten.*

*Proof.* As for Proposition 5B.2. In both, the host goes down after the first send and reopens at the same reading. In the second, more than W has passed and the clock was set back. ∎

For a timer (Phase 5B) the same fact only means that it fires early or late. Here it can mean a second payment. A4 is therefore an assumption about *safety*, and an operator has to know that.

**Neither limit applies if the provider enforces the window.** Suppose every send of an effect carries the same absolute deadline, and the provider refuses to execute after it and keeps the key until then, both by its own clock.

**Proposition 5C.4 (deadline in the request).** *Then part 1 of Theorem 5C.1 holds without K4, A3 and A4.*

*Proof.* A second execution would need an arrival before the deadline that does not find the key. The first execution started before the deadline, and its key is kept until the deadline. Both comparisons use the provider's clock, so the host's clock and the time of arrival play no part. ∎

The model agrees: no violation with A3 and A4 both dropped, in 10,961,917 states. A host clock that is wrong can then only make requests expire early. The IETF draft allows keys that carry a time, but none of the pages in §2 documents this design.

**The log cannot vouch for the provider.** Every history that violated an assumption has a log that Replay accepts. So Replay can show that a resend was *allowed*, never that it was harmless.

## 8. What the log must retain

| Record | Contents | Needed for |
| --- | --- | --- |
| Contract, with the first send | Window, lifetime and scope as declared then, and the key | K2, K4, K9. A later change of configuration must not widen the window of an effect that was already sent |
| First send | The exact wire bytes, not only their digest | K3. An upgraded adapter or library may build the same request differently |
| Every send, committed before it leaves | Number, reading, owner epoch, digest, scope | K1, K4, K8 |
| The answer that settles | Its class (applied, failed) and which send it answered. A refusal only with a single send | K5, K6 |
| Answers that do not settle | Class and send, as evidence | None of the rules. A person who decides on a release needs them |

## 9. Limits and open questions

- **Business duplicates are out of reach.** The key names one committed request. A retry of the agent in a new generation, a new request after a release, or another store gets a new key (Theorem 6.7).
- **A restored backup breaks it.** A store rolled back to before a send may assign the same key to a different request. That is hypothesis (W).
- **At most once applied is not "done".** A provider can accept an email once and never deliver it.
- **Effects that are harmless to repeat without a key** were not studied. They are not a special case of this result. A late first copy of "set the price to 5" can overwrite a later "set the price to 7", and a repeated model call is paid for twice.
- **Wait deadlines (Phase 5B stage 2)** are not modeled together with resends here. The [design](02-production-design.md) §10 does that. The two look compatible: a resend is a further attempt of the same call, and K7 extends to a wait that has timed out.
- **Composition stores**, budgets and the cost of a repeated call were not studied.
- **The provider's promise is taken from its documentation.** No provider was tested.

## 10. Paper and earlier documents

- **Manuscript §6.2** gives the idempotent endpoint a map of applied keys and no expiry. Statements about idempotent recovery in §§6.3 to 6.5 are therefore about keys that are kept for ever, and about requests answered by a receipt or not at all. They are not false. They do not cover the providers in §2, and they do not say so. Proposed text is in [01-decision.md](01-decision.md) §4 and held for the maintainer's review.
- **Proposition 6.1** is unaffected. Its hypothesis excludes idempotent endpoints.
- **Phase 4E's R1** speaks of one dispatch gate. With resends it must speak of the latest send (K8).
