# Phase 5C: retrying an unknown outcome under the provider's idempotency key

Status: in progress. §1 was written and committed before the model was written.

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
