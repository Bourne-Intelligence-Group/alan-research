# Phase 4F: spawning agents whose template did not exist at provisioning

Status: contract and attack note with a bounded model. Nothing is implemented. Base `alan-research` at `2ddbf3a4`, `alan` at `283ade1`. Tracked as Sprints ALN-61.

## Question

Today an agent can start sub-agents only from a closed catalogue:
- The operator provisions every template with the store (`compositionProvision.Templates`). Each root lists the templates it may start (`root.Templates`), and each template lists the templates its instances may start (`Templates`).
- Each emit site is bound to one declared template (`Author.Invocations[obligation].TemplateID`). The count can depend on data, through collections and bounded loops.
- `AdmitInvocation` (`internal/executor/invocation.go`) checks the allow-lists, the depth limit, the input schema, the root envelope (invocations and created runs; effect reservations are charged separately), and that the template's capabilities are within the **root's** capabilities.

No running computation can add a new kind of agent. Developers want exactly that: a planner that writes a specialist for a subtask, or a model that picks a tool set for a helper it creates.

Can a running computation admit a new template (programs it did not have at provisioning, possibly written by a model) and start instances of it, without:
- **authority amplification:** any run, or anything it starts, using a capability that the operator did not approve for it;
- **budget amplification:** work outside the root envelope;
- **identity reinterpretation:** one template ID meaning two different things;
- **replay that depends on anything but retained bytes?**

## What needs no new construct

**Choosing among provisioned templates is macro-expressible.** A program can branch on a validated model observation (Phase 4A) and reach one emit site per declared template. Admissions, charges and authority are the same as those of a direct emit. The cost is program size linear in the number of choices. `TestCatalogueSelectionIsMacroExpressible` records that the provisioned root in the model reaches only provisioned edges.

**Admitting a template is not.** A provisioned "interpreter" agent could simulate a model-written program as data, within its bounds. But then the simulated agent has no subject identity, generation, failure isolation or capability of its own: it is part of the interpreter. That is the [decisions](../05-decisions.md) record's position on dynamic creation ("independent failure/isolation and external identities do not follow from that simulation"). So a template admission is a new transition.

## Decision

**Content-addressed template admission, checked against the admitting run's authority at admission and against the spawning run's authority at every spawn, and charged to the root envelope.**

A run that holds the admission allowance can submit a template: its member programs, entry, ports, capabilities and child templates. If the admission commits, the template has an ID that is the digest of its canonical bytes, and every run under the same root can name it in a spawn. Spawning it is an ordinary invocation with the guards below in place of today's capability rule.

### Definitions

- **Provisioned edge:** a spawn from a run whose template was provisioned, of a provisioned template, that the provisioned catalogue allows. Today every spawn is one.
- **eff(T):** T's capabilities together with those of every template T lists as a child, transitively. Content addressing makes this graph acyclic, so eff is well defined.
- **Ceiling of a run:**
  - For the root run and for a run started over a provisioned edge: eff of its template computed over the provisioned catalogue. This is what the operator approved.
  - For any other run: the ceiling of the run that started it. Dynamic edges never widen authority.

### Rules

1. **F1. Admission is an allowance, not a default.** A run may admit only if its template (or, for a root run, its root) declares an admission allowance. The allowance is an ordinary declared obligation, like an emit site, so an operator who never declares one sees no change.
2. **F2. Content addresses.** A template's ID is the digest of its canonical bytes, including the digests of its member programs (already content-addressed by `programHash`) and the IDs of its children. Submitting identical bytes again names the same template. No ID ever names two byte strings. A child must already exist when the template is admitted, so the graph is acyclic by construction (`TestContentAddressesAreAcyclic`).
3. **F3. Authority at admission.** The admission commits only if eff(T) is within the admitting run's ceiling. Every member program's effects must be within T's declared capabilities, as provisioning already checks. The full static validator runs, under the semantic version recorded in the admission.
4. **F4. Authority at every spawn.** Over any edge that is not provisioned, a spawn commits only if eff(T) is within the spawning run's ceiling. The check runs in the same transaction as `AdmitInvocation`. The new run's ceiling is the spawning run's. Provisioned edges keep today's rule.
5. **F5. Budget.** The root envelope gains a dimension: admitted templates, and the bytes they retain. An admission is charged when it commits, whether or not anything ever spawns the template. A refused admission charges nothing. Spawns of admitted templates are charged as invocations and created runs, as today. Depth limits apply unchanged.
6. **F6. Scope.** An admitted template is visible to the runs under the root whose envelope paid for it, and to no other root. A template admitted twice under two roots is charged to each.
7. **F7. Retained bytes and replay.** The admission is an ordered fact that retains the template's canonical bytes and every member program's bytes. It does not point at a model observation, which may be retained under different limits. An independent check recomputes the digest, reruns the validator under the recorded version, and rechecks F3 against the admitting run's ceiling. For every spawn it rechecks F4. Replay dispatches nothing.

### Why F4 rechecks at spawn

The admitting run passed F3. Why check again? Because another run can spawn the template (F6), and its ceiling may be smaller. In M3 below, the root (ceiling {a,b}) admits a template holding `a`. A payer it started (ceiling {b}) then spawns that template and gains `a`. A design that keeps admitted templates private to the admitter (M7) is safe with the admission check alone. F4 is what makes sharing under the root safe. It also keeps the rule correct if authority can ever shrink, for example after a revocation, which today's runtime does not have.

## Evidence

All model rows are a bounded, model-checked property of the specification in `research/dynamicspawn/model_test.go`, not of any implementation. The model:
- shares no code with the executor;
- provisions a root template S0 holding `a` that may start a worker S1 (`a`) and a payer S2 (`b`), so the root may cause `b` to be used but a worker may not;
- lets every live run adversarially admit any template (any capabilities, any children among S2 and the templates already admitted) and spawn anything its design lets it name;
- explores every interleaving of up to 3 admissions and 3 spawns, under an envelope of 2 admissions and 3 spawns.

Each rejected design must reach a named violation. The selected designs must reach none, and must still let a dynamic agent start a provisioned one.

| # | Design | Result | Shortest counterexample |
|---|---|---|---|
| M1 | Author-named IDs; a second admission under a name replaces the first (F3/F4 guards) | reinterpretation | r0 admits `{}` as `N`, r0 spawns `N`, r0 admits `{children: S2}` as `N` |
| M2 | Content IDs; today's invocation rule (capabilities within the root) | amplification | r0 admits `{a}`, r0 spawns payer S2 (r1, ceiling {b}), r1 spawns `{a}` |
| M3 | Content IDs; F3 at admission only; shared under the root | amplification | as M2 |
| M4 | Content IDs; only the template's own capabilities checked, not its children | amplification | r0 admits `{children: S2}`, r0 spawns worker S1 (r1, ceiling {a}), r1 spawns it (r2), r2 spawns payer S2 |
| M5 | Selected guards without the admission charge | unbudgeted admission | three admissions under an envelope of two |
| M6 | **Selected** (F2–F6) | **no violation** in 59,787 states; a dynamic agent starts a provisioned one | — |
| M7 | Content IDs; F3 at admission only; visible only to the admitter | no violation in 31,199 states | — |

To reproduce:

```sh
go test -count=1 -v ./research/dynamicspawn/
```

## What the attack found

- **Today's capability rule is not enough for dynamic templates (M2).** `AdmitInvocation` compares a template's capabilities with the root's. That is sound only because the operator vetted every provisioned template and edge. Once a run can write templates, the comparison must be with the run's own ceiling.
- **Children carry authority (M4).** A template that holds nothing itself but lists the payer as a child gives any run that can spawn it a path to `b`. The check must use eff, the transitive closure.
- **Sharing needs the spawn-time check (M3 against M7).** Either keep admitted templates private to the admitter, or recheck at spawn. The selected design shares under the root, because a planner that admits a specialist usually wants its workers to start it too, and rechecks.
- **Admission costs budget even with no spawn (M5).** The envelope counts invocations, created runs and effect reservations. A loop that admits templates and never spawns them consumes none of those, so storage grows without a bound. Admissions need their own dimension.
- **Names are the wrong identity (M1).** If a name can be rebound, a run started from one template is later described by different bytes, and replay cannot tell which it ran. Content addressing removes the question. Refusing rebinding would also be safe here; content addressing additionally makes the template graph acyclic, so no admitted template can start itself.

## Format and versioning

An admission is a new ordered fact, the envelope gains a dimension, and `AdmitInvocation` gains a rule. A reader that does not know about admissions would replay a spawn of an admitted template as `template_missing`. So the construct needs new store format numbers in each repository. **This contract assigns none.** The implementation ticket assigns them in both registries before any code uses them (research: [format-registry.md](../../format-registry.md); alan: `docs/releases/format-registry.md`). Provisioned-only stores keep their formats. A store that admits nothing behaves as today.

## Manuscript implications (not edited here)

- **§4.3 (identity algebra).** Admitted template IDs are a new identity domain (content digests). Domain separation must cover them.
- **§4.4 (closed-catalogue template invocations).** The catalogue is no longer closed in formats that admit templates. The text should state the F3/F4 rule and the provisioned-edge exception.
- **Theorem 4.4 (root resource conservation).** Its conservation vector gains the admission dimension, and its argument must cover admission charges.
- **§2 (macro-expressibility).** Selection among provisioned templates is macro-expressible; admission is not, for the reason in "What needs no new construct".
- **§6 (replay).** Replay of a spawn of an admitted template depends on the admission fact's retained bytes, not on the provider observation that proposed them.

These edits belong to the implementation ticket. They are not made here because nothing is implemented yet.

## Assumptions and limits

- Single trusted host and store. The validator and digest are trusted code.
- Authority is immutable after provisioning, as in the runtime today. The model has no revocation. F4 would also cover revocation, but no revocation semantics is claimed.
- The model's bounds are small: two capabilities, three provisioned templates, three admissions, three spawns, one root. It checks safety properties of the specification, not liveness, not the executor and not the runtime.
- The model abstracts a template to its capabilities and children. It does not model ports, members, message authority or effect reservations, which keep their existing checks.
- F1 limits who may admit. It does not judge whether a model-written program is useful or benign within its authority. A dynamic agent can do anything its ceiling permits, as a provisioned one can.

## Follow-up tickets

- **Research implementation (Sprints ALN-62):** the admission fact and its envelope dimension; F2–F7 in `AdmitInvocation` and a new admission step; inspection and replay checks; format numbers; an executable witness for each of M1–M5 on the research executor; the manuscript edits above.
- **alan port (Sprints ALN-63):** after the research implementation, citing its commit; an `author` helper for declaring the admission allowance and spawning an admitted template; docs.
