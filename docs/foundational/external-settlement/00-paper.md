# Settling an unknown call with evidence from outside ALAN

Status: research and design. Nothing here changes `alan`, a store format, a registry, the protocol or the manuscript, and nothing here is authorized to be built. Base: `alan` main `200ed33` and the open call-deadlines branch (alan PR 130, `8799942`), `alan-research` `7c402666`, `alan-protocol` `14fd24b`. This is section 1 of the maintainer's external-consumer investigation, phase 2 (2026-12-23).

Each statement below is marked **observed** (a test in this change shows it), **read** (from source or a provider's page), **inferred**, or **proposed**.

## 1. Answer

A call was sent, its answer was lost, and the provider is not an ALAN store. Can the application settle it with what the provider says?

1. **If the program was written for it: yes, today, with no new primitive.** The program asks the provider with an ordinary read effect under the original call's key and branches on the answer. This already works in v0.4.0, the version the consumer used, after an operator's release. With call deadlines (PR 130) it needs no operator and no restart. (observed)
2. **If the program was not written for it: no.** An operator can only say "unknown". The seat is booked, a person can see it, and the run still fails. This also covers `ToolLoop` agents and every deployed run. (observed for a program like the seatbooker's; inferred for `ToolLoop`)
3. **The missing piece is a generalization of peer adoption, not a new primitive.** `AdoptStatement` already has the right commit, conflict, crash and replay behavior. What does not fit is what it takes as evidence: it assumes that the issuer is an ALAN store. (observed)
4. **No design can make "not found" mean "did not happen".** That needs a provider that can refuse the key from then on, or a time bound nobody can measure from inside the store. (observed, model-checked)

**Recommendation.** Document the program pattern now. Build the generalization later, on top of keyed retries (I156), because both need the same answer classes and evidence tables. §8 has the decisions.

## 2. What exists

| Capability | What it does for this problem | Where it stops |
| --- | --- | --- |
| `ReleaseUnknown` | The run goes on, with `valid=false` and `released_unknown` | Never supplies a result. Only a later owner may use it, so a live host must close and reopen |
| `AwaitWithin` (PR 130, open) | The program goes on by itself and learns whether the call was sent | Says nothing about the outcome |
| An ordinary read effect | Durable, authorized, retained, replayed without contact | The author has to write it. The original call stays unknown for ever |
| `AdmitInput` with `ReceiveWithin` and `Matching` | Takes a pushed receipt, once per event ID | Same. A contradicting receipt is not flagged |
| `AdoptStatement` / `AdoptPeerAnswer` | Supplies the call's real result to any program | Only for another ALAN store, by contract. Refused in timed, upgrade and composition stores |
| `adapters/receiptquery` with `Provision.Reconciliation` | A retained query, at most two attempts, and adoption of the receipt | A test fixture: one capability (`phase2c.counter`), one wire format, loopback addresses, trusted only as its concrete Go types, composition stores only |
| Keyed retries (Phase 5C, approved, I156 not built) | Gets the original answer by sending again under the key | Needs a provider with idempotency keys and an open window. Excludes composition, peer settlement, protocol and upgrade stores |

**Overlap with keyed retries.** A keyed resend *is* a reconciliation, and a good one: the provider answers about the original call. It leaves four cases: no idempotency keys, a closed window, a stored error or key mismatch, and evidence that arrives by itself. In those, a lookup or a receipt is the only source. Phase 5C's answer classes (`applied`, `failed`, `stored_error`, `in_progress`, `key_mismatch`) and its retained contradictions are what a lookup needs too.

**Overlap with peer settlement.** Phase 4I found the central rule: settle only on answers that nothing later can falsify. A peer store guarantees that with a fence. An outside provider usually cannot.

## 3. What a provider's answer is worth

| The evidence says | It means | May settle as |
| --- | --- | --- |
| Applied, under this key, with this content | It happened. Stays true if it is later refunded or cancelled | Applied |
| Failed for good, under this key | It did not happen and will not | Not applied |
| Voided: the provider now refuses this key | Same | Not applied |
| Processing | Nothing yet | Nothing |
| Not found | Nothing under the key *that this read could see, at that moment* | Nothing |
| Applied, with other content | The key is used for something else | Nothing. A person has to look |
| About another call or account | Nothing | Nothing |
| No answer | Nothing | Nothing |

**Confirmed nonexecution is rare.** It needs a fence at the provider. Two real examples show how easily one is imagined:

- **Square** offers a cancel [by idempotency key](https://developer.squareup.com/reference/square/payments-api/cancel-payment-by-idempotency-key), made for a payment "when the status … is unknown". If no payment is found, "no action is taken" and the endpoint "returns successfully". Nothing on that page says that a payment arriving later is refused. Success is therefore not a fence (rule E3 in §5). (read; what Square does in that case was not tested)
- **Reads lag.** Stripe says [not to use search](https://docs.stripe.com/search) right after a write: data is normally searchable "in under 1 minute", later in an outage, and its list APIs do not have this delay. Amazon EC2 says that a resource just created [may be reported as not existing](https://docs.aws.amazon.com/ec2/latest/devguide/eventual-consistency.html). (read)

Pushed receipts have the same limits. Stripe [retries for up to three days](https://docs.stripe.com/webhooks/process-undelivered-events), may deliver an event more than once, may create two events for one fact, and returns only the last 30 days of events. Silence proves nothing. (read)

## 4. Experiments

[`research/externalsettlement/consumer`](../../../research/externalsettlement/consumer) is a separate module that uses only `alan`'s public API, pinned to `8799942`. The provider is an HTTP server that does not deduplicate, and its own ledger is the oracle. The seatbooker fixture was read, not changed. Run it with `go test -v ./...` in that directory; it is not part of CI. C1 and C2 were also run on v0.4.0, with the tests that need deadlines or statements cut out.

| Test | Situation | Observed |
| --- | --- | --- |
| C1 | Booked, reply lost, program like the seatbooker's, operator releases | Run fails, **1 booking, no confirmation** |
| C2 | Same, program looks it up after the release. One read fails and one is stale first | Succeeds: 1 booking, 1 booking request, 1 email. **Also passes on v0.4.0** |
| C3 | Same with `AwaitWithin`, also with a reopen after every step | Same result, no operator |
| C4 | Request delayed, lookup says "not found", program books again | **2 bookings** |
| C4 | Same with a provider that can void the key | 1 booking |
| C4b | Request delayed, key voided | Fails as "confirmed not booked", 0 bookings |
| C5 | Lookup keeps saying "not found" | Ends "still unknown". No confirmation |
| C6 | The key holds another person's booking | Detected, because the lookup compares the content. No confirmation |
| C7 | The original answer arrives after the deadline, while the process lives | A second wait reads it |
| W1 | Pushed receipts: duplicate, wrong call, contradiction | Duplicate ignored, other call not matched, same event ID with other content is `ErrConflict`. **A contradiction under a new event ID is accepted and not flagged** |
| W2 | The adapter itself asks before it answers | Settles a cut connection inside the one dispatch. "Not found" stays unknown. No help after a kill |
| A1 | `AdoptStatement` with a made-up peer that stands for the provider | The unprepared program of C1 succeeds with its real booking |
| A2 | Same, with a receipt typed by hand and no booking | **Accepted.** A confirmation is sent for nothing, and `Replay` finds no fault |
| A3 | Wrong key, wrong basis, contradiction after adoption | Refused, refused, retained as contested |
| A4 | 16 reconcilers at once, two different answers; a second process | One answer wins, all others are told of the conflict. The second process gets `ErrLocked` |
| A5 | The reconciler killed at 60 random moments | 38 before the commit and 22 after in the last recorded run. Always 0 or 1 settlement, `Replay` valid, and the next owner finishes: 1 booking, 1 request, 1 email |

In every test that replays, `Replay` made no contact with the provider.

**A1 is not a recommendation.** It writes false facts into the store: a peer store that does not exist, and an attempt number that the provider never stated. A2 shows what that costs.

## 5. Rules

The model in [`research/externalsettlement`](../../../research/externalsettlement) has one call, one provider, a network that delays or loses the request, lagging reads, keys that are forgotten, up to three questions, and crashes that lose an answer. The program does the thing again after "not applied", so that a wrong "no" does harm. With all rules it has no violation in 4,912 states, and in 6,572 when the key may already hold another request. Each dropped rule or assumption gives a counterexample:

| Dropped | What goes wrong |
| --- | --- |
| **E1** the evidence is about this call: key, provider, account | False "applied" |
| **E2** its content is this call's content | False "applied" |
| **E3** a cancel counts as a fence only if the provider then refuses the key | Applied twice |
| **E4** "not found" and "processing" never settle | Applied twice |
| **E5** the first settlement stands | The result changes under a program that has used it |
| **E6** a contradiction is retained and visible | It disappears |
| **T1** the provider tells the truth | False "applied" |
| **T2** a request arrives within a known time, or never (only where E4 is relaxed) | Applied twice |
| **T3** the provider is never restored from an older state | Applied twice |

**E4 has one sound relaxation, and it should not be built.** "Not found" is a no if the read cannot lag, the request's lifetime is over, and the provider still keeps the key. The model needs all three conditions. The store cannot check any of them, and the second depends on the host's clock, which Phase 5C showed can be wrong without a trace. An application may decide this for itself in its program. The runtime should not.

**T1 to T3 cannot be checked.** E5 and E6 make a failure *visible* if a second answer ever arrives. In the model a contradiction appears only when an assumption failed. The opposite does not hold.

This is a bounded result about these rules, not a proof, and not about an implementation. Several calls, clocks that step, composition and the program's own timing are not in the model.

## 6. Proposed design

### 6.1 Now: the program pattern

No runtime change, so no new risk to replay, formats or the protocol.

- **A guide and an example**: `AwaitWithin`, then a lookup, then branch on applied, failed, voided or unknown. C2 is the form for v0.4.0.
- **Rules for the lookup adapter**: compare the content, return "not found" as an ordinary answer and never as a failure of the original, and return a failed *read* as `Known`, which claims only that no answer was obtained.
- **One small helper**: the external key of an earlier call from its operation ID. Today the test has to take `Request.Key` apart as JSON, and a protocol store uses another form.
- **Ask inside the adapter first** (W2) where the provider allows it. It is the cheapest way to have fewer unknown calls.

It has three limits. The original call stays listed as unknown. A contradiction is not flagged. And it must be there before the run starts, or be brought in by an [upgrade](https://github.com/Bourne-Intelligence-Group/alan/blob/main/docs/agent-upgrades.md); upgrade stores exclude release and deadlines, so today such a run cannot use it.

### 6.2 Later: external settlement in the runtime

Adoption, generalized from "a statement by a peer store" to "evidence from a declared source". Names are placeholders.

```go
p.ExternalSettlement = map[string]runtime.ExternalSource{
	"booking": {Provider: "seats.example", Account: "acct_1", Voids: true, Contract: contract},
}

// The adapter of the capability also implements this. It may ask or void. It never repeats the call.
Reconcile(ctx context.Context, p effects.Prepared) effects.Evidence

// The host, or a new host command:
report, err := store.Reconcile(ctx, basis, options)
```

- **Evidence comes from the registered adapter, not from an argument.** This is the main difference from `AdoptStatement`. A person cannot type in a result, as A2 does. A dishonest adapter still can lie, as it can today when it executes.
- **Evidence names** its class (§3), the key, the provider and account, the call's content as the provider holds it, the provider's own ID for the effect, how it was obtained, and the raw response within a limit.
- **The store checks** E1 and E2 against the retained request and the declaration, and the payload against the output schema. If a provider does not return the content, the evidence says "content not confirmed", and the declaration has to allow that.
- **Settling classes** are applied, failed and voided. "Applied" becomes the validated result. The other two become `valid=false` with a new reserved disposition such as `external_not_applied`. `InspectExecution` shows a new origin, so that nobody mistakes it for the call's own answer.
- **All other classes are retained as evidence** and settle nothing. The call stays unknown and can be asked about again.
- **First settlement wins.** A later different answer is retained and makes the call contested, as for peers. A release and a settlement exclude each other. An answer after a release is retained and changes nothing.
- **One commit** holds the evidence, the settlement, the observation and the log record. A crash before it loses only an answer, and asking again is harmless: a lookup changes nothing, and a void must be repeatable.
- **`Replay`** recomputes the class check, the bindings, the order and the observation from retained rows. It contacts nobody, and it cannot show that the provider told the truth.
- **Concurrency** needs nothing new: one owner process, one writer transaction.
- **When.** Release needs a later owner, because the sender may still be sending. Evidence of "applied" or "voided" does not depend on the sender (Phase 4I, finding 4), so the same owner could settle once its own `Execute` has returned. That would spare a live host the reopen. It is inferred from Phase 4I's model and needs its own check before it is built.

### 6.3 Alternatives

| Option | Verdict |
| --- | --- |
| Program pattern only | Sound, and enough for new deterministic programs. Leaves unprepared runs stuck |
| **Generalize adoption** | **Recommended for the runtime.** Reuses rules that are modeled and tested |
| Let `PeerRoutes` name a provider | Rejected. It works (A1) and retains untrue facts |
| Generalize `receiptquery` | Rejected. It is tied to composition, one wire format and concrete types. Its good idea, a retained and bounded query, is kept |
| `ResolveUnknown(result)` by an operator | Rejected as a default. It turns a person's word into `valid=true` and breaks "never invent a receipt". A person can still release with a reason, and give a prepared program the facts as an input that says where they come from |
| A second ALAN store in front of the provider | Rejected. It moves the unknown call into the second store |

## 7. Consequences

| Area | Program pattern | External settlement |
| --- | --- | --- |
| Safety | Unchanged. A wrong branch in the program can still act twice (C4) | Adds trust in the adapter and the provider for one more kind of answer. Never causes a second send |
| Replay | Unchanged | A new check. No contact |
| Durability | Unchanged | New tables and log records, so **new format numbers** through both registries |
| Protocol | None | `alan-protocol` 0.1 INV-6 allows `valid=true` only from the call's own answer or a peer adoption. Protocol stores must refuse the feature until an extension is decided |
| Combinations | As for deadlines and release | At first the release and deadline line only. Composition, upgrades and protocol excluded |
| Standing rules | None | "Never invent a receipt" holds, because a receipt is obtained and never made up. The wording should say so |

## 8. Priority, effort and decisions

| Item | Priority | Effort | Class (§12.3) |
| --- | --- | --- | --- |
| Guide and example for the program pattern, rules for lookup adapters | High, after PR 130 merges | Small: documentation, one tested example | P3 |
| Helper for an earlier call's external key | Medium | Small: one additive public function | P3 |
| External settlement | Medium, after I156 | Large, about that of peer settlement: formats, registry, tables, `Replay`, public API, `host` command, fault tests, independent review | P3 |
| Protocol extension | Low | Medium, with vectors and blind review | Deferred |

No blocking finding: `alan` does what it documents. A2 falls under a documented assumption, that the caller vouches for the statement.

**Decisions for the maintainer**

- **D1.** Add the guide, example and key helper to `alan`? Recommended: yes.
- **D2.** Design external settlement in full, to be built after keyed retries on the same store line? Recommended: yes, design first.
- **D3.** May a person's word ever become a valid result? Recommended: no.

## 9. Limits of this work

- One host, loopback HTTP, a simulated provider. No real provider was contacted, and only the pages linked here were read.
- `ToolLoop` was not tested. That it cannot recover the lost result is inferred from its use of the same await.
- The kills in A5 hit the reconciler. Kills around the original call are covered by the seatbooker fixture and `alan`'s own tests. A kill during a provider's void was argued, not tested.
- The rules were not independently reviewed.
- The design in §6.2 was compared with the code and is not executable.
- No manuscript change: no semantics changed. If §6.2 is built, the settlement section has to cover evidence from outside.

**Disposition: AWAITING_AUTHORIZATION** for D1 to D3. The research itself is complete.
