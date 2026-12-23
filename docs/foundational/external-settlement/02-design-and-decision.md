# External settlement: proposed design and decision request

Status: **proposal, not authorized to be built.** It follows [01-formal-study.md](01-formal-study.md) and replaces the sketch in [00-paper.md](00-paper.md) §6.2. It assigns no format number, registry entry or protocol clause. Names are placeholders. Everything in §§1 to 5 is *proposed*; nothing in it has been run.

## 1. Proposed semantics

A call can be settled from outside if its capability was declared so when the store was created. The adapter obtains evidence and says which class it is. The store checks the binding, applies the rule and retains everything.

| State of the call | Evidence class | What the store does |
| --- | --- | --- |
| Unknown | `applied`, result fits | Settles. The program reads the result, `valid=true` |
| Unknown | `applied`, no usable result or content not confirmed | Settles as applied, without a payload. `valid=false`, disposition `external_applied` |
| Unknown | `failed` or `fenced`, declared as final (§3) | Settles as not applied. `valid=false`, disposition `external_not_applied` |
| Unknown | Anything else | Retains it. The call stays unknown and can be asked about again |
| Settled from outside | The same outcome again | Returns the recorded settlement. A new delivery is retained as evidence |
| Settled from outside | The other outcome, or another effect ID | Retains it, marks the call contested, returns a conflict. The settlement stands |
| Released | Anything | Retains it as evidence. Nothing changes for the program |

**What a program may conclude.** `external_not_applied` allows a new call. `external_applied` does not: the thing was done, and only its details are missing. `released_unknown` allows neither conclusion. Programs must branch on the disposition and not on `valid` alone. A checker for programs should warn about that.

**When.** The adapter's own `Execute` for the call must have returned, or its owner must have ended. This is the runtime's condition for not mixing two sources of one result, and not a condition for truth: `applied`, `failed` and `fenced` do not depend on the sender (§5 of the study, Phase 4I). Settling in the same owner, without reopening the store, needs its own model before it is built.

**Never.** No evidence class causes a send. A lookup and a fence never perform the effect. Asking by resending is the job of keyed retries, under their own declaration.

## 2. Comparison with peer settlement

| | Peer settlement (built) | External settlement (proposed) |
| --- | --- | --- |
| Who answers | Another ALAN store | Any declared provider |
| Classes | `admitted`, `refused`, `fenced`: all three settle | Eleven, of which three settle. The provider may not have a fence |
| Who vouches that the answers are final | ALAN's own fence and admission slot | The provider's documentation, retained as a contract |
| Where the statement comes from | An argument to `AdoptStatement` | The registered adapter, never an argument |
| Binding | Issuer, key, subject, obligation, attempt | Provider, account, key, content, and the attempt if the provider returns it |
| Not applied | `peer_not_applied` | `external_not_applied` |
| Applied with an unusable result | Refused as not applicable. The call stays unknown | Settles as applied, without a payload |
| First wins, contested, excludes release, one commit | Yes | The same rules |
| Provider restored from a backup | Breaks `fenced` (Phase 4J) | The same |
| Protocol | EFF-18 to EFF-34 | None yet |

**One mechanism, two sources.** The commit, conflict, exclusion and replay rules should be the same code. The tables should differ, because retaining an outside provider as a "peer store" records something untrue (00-paper.md, A1).

**A second vocabulary is avoided** by reusing `applied`, `failed`, `in_progress`, `key_mismatch` and `stored_error` from keyed retries and `fenced` from peers. New words are only `tentative`, `absent`, `attested`, and `refused_once` where 5C says `refused` (study §4).

## 3. Proposed API

```go
// When the store is created. Retained, never changed, no defaults.
p.External = map[string]runtime.External{
	"booking": {
		Provider: "seats.example", Account: "acct_1",
		Classes:  []string{"applied", "failed", "fenced"}, // what the provider makes final
		Contract: contract,                                // the evidence for that, as in Phase 5C §2.3
	},
}

// The adapter of that capability also implements this.
type Reconciler interface {
	// Reconcile asks about a call, or fences it. It never performs it.
	Reconcile(ctx context.Context, p effects.Prepared) effects.Evidence
}

type Evidence struct {
	Class     string                  // §4 of the study. Empty: nothing was learned
	Key       string                  // as the provider names it
	Account   string
	Content   effects.Confirmation    // same, different, or not stated
	EffectID  string                  // the provider's ID for what it did
	Delivery  string                  // ID of this answer, so that a repeat is known as one
	Method    string                  // lookup, fence, receipt
	Payload   map[string]schema.Value // only with applied
	Raw       []byte                  // the response, within a limit
}

// The host, or a new host command. One question for one unknown call.
report, err := store.Reconcile(ctx, basis, options)
```

- **`Classes` is where trust is declared.** A class that is not listed is retained and settles nothing. `tentative`, `absent`, `in_progress`, `refused_once`, `key_mismatch`, `stored_error` and `attested` cannot be listed.
- **What declaring `fenced` promises.** The provider kept every record of the key until it closed it, and it will keep the closing for as long as a copy can arrive. A provider that forgets keys after a day and then closes them on request must not be declared with `fenced`. If it is, the program can book twice. The contract has to state the retention, and a class whose retention is unknown must be left out. `failed` needs the same if the call may have been sent more than once.
- **No option for "nothing found after a while".** It can be justified (way 4 of Proposition 5), but only if a bound on lateness holds, the clock is true, the read does not lag, and the provider still keeps everything it recorded. The store can check none of these. With a provider that forgets keys, it books twice. This proposal does not recommend it to programs either.
- **Pushed receipts** go through the same check: a host passes the raw receipt to the adapter, which verifies it and returns `Evidence`. The host cannot build `Evidence` by itself.
- **A person's statement** can be retained with `Class: "attested"`, a name and a reason, beside a release. Whether a program should be able to branch on it is D3.
- **Two sources.** Asking for two pieces that agree protects against one false answer. It should wait until somebody needs it. `Delivery` is retained from the start so that it stays possible.

## 4. What the store would retain, and Replay

| Record | Content | Needed for |
| --- | --- | --- |
| Declaration | Provider, account, classes, contract | S2. A later configuration cannot widen it |
| Evidence, one row for each answer | Everything in `Evidence`, the asking owner, the order | S2, S3, C1, C11 |
| Settlement | Call, outcome, the evidence row that decided | S3 |
| Contradiction | Both evidence rows | C7 |

Evidence, settlement and the program's observation are one commit. Evidence rows need a limit for each call, so that a provider that keeps saying "nothing found" cannot fill the store. A row that settles or contradicts must not be refused because of that limit.

**Replay** checks, from these rows alone: the class is declared; key, account and content match the retained request; the first settling row decided; the observation follows from it; every later contradiction has its record; no send follows a settlement; no call is both released and settled. It contacts nobody and says nothing about truth (Proposition 8). A report should call this "justified under the declared trust".

## 5. Protocol, compatibility and migration

| Area | Assessment |
| --- | --- |
| **Protocol 0.1** | INV-6 allows `valid=true` only with settlement `world` or `adopted`. INV-7 lets an unknown call be settled only by `released` or `adopted`. EFF-8 fixes the reserved dispositions. A store on the protocol profile must therefore refuse the declaration |
| **A later protocol version** | Would add a settlement `external`, a statement of its own beside EFF-24, two reserved dispositions, a profile flag, and the clauses for conflict and exclusion. EFF-28's four properties and the split between EFF-31 and EFF-32 (what holds whatever a peer says, what holds only if it is truthful) carry over as they are. Vectors would need blind review |
| **Store formats** | New tables and log records, so new numbers, from both registries first. Existing formats keep their bytes and their rules |
| **Existing stores** | Not migrated. The declaration is part of creation. A call that is unknown today can be released, as now |
| **Running agents** | Agent upgrades exclude release and deadlines, so they cannot bring this to a running agent |
| **Existing programs** | Unchanged source works in a new store. A program that treats every `valid=false` as "not booked" would misread `external_applied`. That risk is new: today such a call stays unknown or is `schema_invalid`. The program checker of Workstream B is the place to catch it |
| **Public API** | Additions only. A new optional interface on adapters |
| **Combinations** | At first on the line that carries release, deadlines and keyed retries. Composition, upgrades and protocol stores excluded, each with a refusal at creation |
| **The rule "never invent a receipt"** | Holds. Evidence is obtained and never made up. The rule's text should say that a settlement from outside is the provider's word and not a check of it |

**Complexity.** About that of peer settlement: a format line, four tables, three log records, one interface, one store method, one host command, Replay and inspection, fault tests. Sharing the code of keyed retries saves the classes, the contract and the contradiction record.

## 6. Held manuscript text

Not inserted. No semantics changed, so §5 of `AGENTS.md` asks only that the implications are checked. Proposed for §6.3, after Proposition 6.1:

> **Remark (lookup channels).** The hypothesis that the endpoint offers no receipt lookup can be weakened. Let the endpoint answer reads, and let a request be delayed without bound. An answer that nothing is held under the key is given both in a history where the request was lost and in one where it is still to arrive and be applied, so no number of such answers justifies recording that the operation was not applied. Non-execution is established only if no copy of the request can still be executed. Sufficient grounds are a terminal record or a fence at an endpoint that retains its records, or knowledge that no copy is still to arrive together with a read that does not lag, at such an endpoint. A positive answer remains justified if the endpoint later loses its records; a fence does not. The argument is a prose proof, with bounded exploration of nine endpoint classes. The executor implements settlement of this kind only between two ALAN stores.

## 7. Decision request

| | Question | Options | Recommendation |
| --- | --- | --- | --- |
| **D1** | Accept the settlement rule and the classes of evidence as the basis for anything built later? | Accept, change, reject | **Accept.** It is sound in every history searched, and what it leaves open needs further assumptions that a store cannot check (study §1, result 2) |
| **D2** | Build external settlement in `alan`? | (a) After keyed retries (I156), on the same store line. (b) Not now. (c) Never | **(b) until keyed retries are built, then (a).** Both need the same classes, contract and tables. Building this first would fix them twice. It is not needed for the announcement |
| **D3** | What may a program do with a person's statement? | (a) Nothing: retained beside a release. (b) Read it as an attested outcome with its own disposition, never `valid=true`. (c) Treat it as a result | **(a) now.** (b) is sound if the program says so openly, and can be added later. (c) causes a second booking in 4 of the 11 fates when the program believes the person |
| **D4** | Start a protocol extension? | Now, after a runtime has it, never | **After.** The specification should describe something that has been tried |
| **D5** | Insert the remark of §6 into the manuscript? | Yes, no | **Yes**, in all three representations, as its own change |

**If D2(a) is chosen later, these conditions should come first:** a model of settling in the same owner; a model of external settlement together with resends, deadlines and release on one call; contract evidence for at least one real provider that can fence or close a key; and an independent review by someone other than the author's model family.

**What works without any decision.** A program written for it can already ask with an ordinary read effect (00-paper.md §6.1). It must follow the same rule: go on after `applied`, book again only after `failed` or `fenced`, and otherwise stop.

## 8. Deferred findings

| Finding | Class (§12.3) | Reconsider when |
| --- | --- | --- |
| Peer settlement leaves a call unknown if the peer admitted it with a payload that does not fit the sender's output schema. That is safe, and the program is not told that the thing was done | P3 | External settlement is built, since the two would share the rule |
| The word `refused` always settles in peer settlement, and in keyed retries only if the call was sent once | P3 | The keyed retry build chooses its public names |
| The effect lattice of the manuscript has no element for a dispatched call that is known not to have happened | P3 | D2(a) |
