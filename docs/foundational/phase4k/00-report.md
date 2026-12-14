# Phase 4K: from a model's proposal to an admitted template

Status: research report with executable experiments on the research executor (Sprints ALN-91, base `alan-research` at `56deff82`, `alan` at `30f0ce6`). Nothing here changes the executor, a store format, a public API or runtime semantics. The code is `research/templatesynthesis`. Failed designs and the one finding against today's executor are kept below.

## Question

[Phase 4F](../phase4f/00-contract.md) made template admission safe: content-addressed IDs (F2), the admitting run's ceiling at admission (F3), the spawning run's ceiling at every spawn (F4), an admission budget (F5), and replay from retained bytes (F7). Its motivating case was "a planner that writes a specialist for a subtask, or a model that picks a tool set for a helper it creates". Every Phase 4F test builds the bundle in Go at provisioning time with `author.AdmissionBundle` and passes it to the planner as an input. That is provisioning by another name. No test had a model's answer reach `Admit`.

> **Can a running computation turn a model's proposal into an admitted template, so that the template's identity and bytes are fixed by trusted code, replay depends only on retained bytes, and authority stays bounded by F3 and F4? Which designs fail, and how?**

A program cannot build a bundle itself: the reducer has no string, JSON or hashing operations (`author` exposes `Var`, `String`, `Integer`, `Boolean`, `Offset` and `Value`). So the bundle text reaches `Admit` from a provisioning input, a message, or an observation. Only the observation path carries a model's proposal.

## Designs

| # | Design | Where the proposal becomes bytes | New runtime construct |
|---|---|---|---|
| D1 | The model writes the bundle; the planner admits the observed text | the model | none |
| D2 | The model writes a loose proposal (programs as JSON objects, no IDs); trusted code canonicalizes it | the canonicalizer (in a runtime: the admission transaction) | yes, in a runtime |
| D3 | The model fills parameters of an operator-provisioned skeleton; the runtime instantiates it at admission | a provisioned instantiator, run by the runtime | yes |
| D4 | The model proposes a typed spec; the model capability's adapter compiles it with the operator's instantiator before the observation is recorded | the instantiator, run by the adapter | **none** |

All four leave F3/F4 in force: whatever bytes are admitted, the admitting run's ceiling bounds them, and every spawn is checked against the spawning run's ceiling. The designs differ in whether a proposal can be admitted at all, whether what was reviewed is what was admitted, and where trusted code runs.

## Evidence

Every row is a tested property of the research executor in the scenario named, run with `go test -count=1 -v ./research/templatesynthesis/` (12.6 s on the cloud container, Go 1.27.3 toolchain per `go.mod`, linux/amd64). The fixture provisions one root with capabilities {model, search, notebook, calendar}; `payments` is a capability the host has and the root was not given. The planner asks the model capability for a bundle, admits it, spawns it with its goal as the task and records every outcome. A scripted adapter stands in for the model; no live model was called. "Interruption" below means the run is stopped at a boundary by an observer error and the store is reopened in the same process. It is not a process kill.

### E1: D1, the model writes the bundle (`TestD1ModelWrittenBundles`)

Ten edits of a correct bundle for a one-tool specialist whose instructions contain `<`, `&` and `>`:

| Case | Admission |
|---|---|
| exact bytes from `AdmissionBundle` (control) | accepted, spawn succeeded |
| descriptor pretty-printed, programs exact | accepted, spawn succeeded |
| descriptor carries a made-up template ID | `template_invalid` |
| program bytes pretty-printed, old ID kept | `template_invalid` |
| program bytes pretty-printed, ID rehashed correctly | `template_invalid` |
| program keys sorted and HTML unescaped (Python `json.dumps(sort_keys=True)` style), ID rehashed correctly | `template_invalid` |
| only HTML escaping differs (literal `<` `&` `>` where Go writes `\u003c`, `\u0026` and `\u003e`), ID rehashed correctly | `template_invalid` |
| program ID is a plausible but wrong digest | `template_invalid` |
| program given as a JSON object instead of base64 bytes | `template_invalid` |
| base64 without padding | `template_invalid` |

**Result: D1 fails as a design.** A member program is admitted only if its bytes are exactly what Go's `encoding/json` writes for it, base64-encoded, with their SHA-256 as the ID. A correct hash over any other serialization is refused, because `decodeBundle` re-encodes and compares. A model would have to reproduce Go's encoder (field order, HTML escaping, omitted fields) and compute SHA-256 by hand. The descriptor is treated differently: it is decoded and re-encoded, so its formatting does not matter. That asymmetry is what E2 attacks.

### E2: D2, canonicalizing a loose proposal (`TestD2ParserDifferential`, `TestK1DescriptorDifferentialRefused`, `TestD2PythonAgreesWithStrict`)

D2 removes E1's obstacle by decoding the proposal and computing the bytes and IDs in trusted code. The attack is a **parser differential**: text that the code admitting it and a reader reviewing it (a person, a model, or a policy that reads the proposal) understand differently. Go's `encoding/json`, which the executor uses everywhere, matches field names case-insensitively, keeps the last of repeated keys, and replaces invalid UTF-8 and lone surrogate escapes with U+FFFD. A literal reader (exact keys, as Python's `json` module reads them) does not.

A lax canonicalizer uses the executor's own decoding rules (unknown fields refused, everything else as above). A strict one adds a syntax check (valid UTF-8, no lone surrogate, no key repeated exactly or case-insensitively) and a schema check (every key spelled exactly as its field). The corpus is the correct proposal for a search-only specialist and six edits:

| Case | Lax: admitted capabilities | Literal reader sees | Strict |
|---|---|---|---|
| clean | {search} | {search} | admitted {search} |
| `"Capabilities":["search"], "capabilities":["calendar","search"]` | **{calendar, search}** | **{search}** | refused: repeated key |
| `"Capabilities"` repeated exactly | {calendar, search} | {calendar, search} | refused: repeated key |
| lower-case `"capabilities"` only | {search} | (no field) | refused: key not spelled as its field |
| invalid UTF-8 in the instructions | refused | {search} | refused |
| lone surrogate `\ud800` in the instructions | admitted, text silently changed to U+FFFD | {search} | refused |
| unknown field | refused | {search} | refused |

**Result: lax D2 fails; strict D2 holds on this corpus.** In the second row a reviewer who approves "search only" approves a template that holds `calendar`. F3 still bounds it by the planner's ceiling, so this is not authority amplification. It is a reviewed proposal that is not what was admitted, which would defeat any human or policy approval of model-written agents. The repeated exact key is a differential between parsers too: Python and Go keep the last, but some parsers keep the first.

**Finding against the executor at the base commit (K1).** The differential does not need D2. The witness (originally `TestD2DescriptorDifferentialToday`, at `74504586`) sends a D1 bundle whose descriptor has no ID and carries `"Capabilities":["search"],"capabilities":["calendar","search"]`. The executor at `56deff82` accepted it, and the retained template in `composition_templates` held {calendar, search}, while the intent's payload text, read literally, named only search. Replay and Inspect accepted the store. Program bytes are not affected (they are compared byte for byte); only the descriptor, which `decodeBundle` decodes with `encoding/json`, is. Severity: no authority or budget effect; it matters to anything that reviews or audits the admission payload as text. **Fixed by ALN-92:** template validator v2 refuses such a payload (`template_invalid`); the witness is now `TestK1DescriptorDifferentialRefused`, which checks the refusal, and the regression tests are `TestAdmissionRefusesAmbiguousBundle` and `TestReplayChecksRecordedValidator` in `author`.

**Independent cross-check.** `strictjson.py` (stdlib only, no shared code) reads the same corpus. At the syntax layer it refuses exactly the entries the Go check refuses (4 of 7) and reads the clean entry's capabilities identically. The schema layer (exact field spelling, unknown fields) needs the Go types and is not cross-checked: Python accepts the lower-case and unknown-field entries, as expected for a schema-less reader.

### E3: D3, runtime instantiation of a provisioned skeleton (not built)

D3 would add an admission payload kind {family, parameters}, run a provisioned instantiator inside the admission transaction, and retain its output. It was not built, because building it changes the executor and a format, and E4 shows the same function can run without either. What the experiments establish about it:

- The instantiator must be deterministic, or replay cannot re-derive what it admitted. `TestInstantiatorIsDeterministic` checks the operator instantiator used here: 200 runs over three specs, with shuffled tool order, give identical bundles (the instantiator sorts and de-duplicates tools; `author.Compile` walks maps but its output did not vary).
- Even with determinism, F7 requires retaining the instantiated bytes (a later instantiator or compiler version would produce different bytes). So D3 retains what D4 retains, plus the parameters, and moves the instantiator into the runtime's trusted base and its replay check.
- D3's one advantage over D4: the parameters, not the compiled bundle, are the observation, so they are small, schema-checked by the Phase 4A observation contract, and easy to review. D4 can get the same reviewability by also returning the spec (open question 3).

### E4: D4, the adapter compiles a typed spec (`TestD4AdapterCompilesSpec`, `TestD4CrashWindows`, `TestBundleSize`)

The model answers with a small JSON spec, `{"tools":[…],"instructions":"…"}`. The adapter reads it strictly (the D2 strict checks, unknown fields refused), checks each tool against the operator's family {search, notebook, calendar, payments}, and calls the instantiator. The observation carries the compiled bundle.

| Case | Outcome |
|---|---|
| tools {search, calendar} | admitted; specialist calls search and calendar once each and answers |
| tools {search, payments} | adapter compiles it; **admission refused `authority_denied` (F3)**; payments never called |
| tool `shell` (outside the family) | adapter refuses; observation invalid; planner fails before any admission intent exists |
| `"tools":["search"],"Tools":["payments"]` | adapter refuses (repeated key); no admission |
| no tools | admitted; specialist answers with no tool call |

The `payments` row is the point of D4's safety argument: the adapter is not trusted with authority. It may compile anything; F3 and F4 decide.

**Interruptions** (`TestD4CrashWindows`). The run is stopped at four positions in the boundary trace of an uninterrupted run and restarted: model answer recorded and not consumed (`adapter.settled`); admission intent committed and not decided (the step commit before `template.admitted`); admission committed and its observation not consumed (`template.admitted`); spawn intent authorized and not dispatched. In all four, after the restart the model was asked once, there is one admission charged 5,185 bytes, the specialist's tool was called once, and replay and Inspect accept the store without dispatching. The window between the model's response and its observation being recorded is the existing unknown-outcome window of any model call (Phases 4D and 4E); D4 adds nothing to it.

**Size** (`TestBundleSize`). A compiled specialist bundle is 4,482 bytes with no tools, plus about 2,500 bytes per tool; 512 bytes of instructions add about 685 (base64). The charged bytes (canonical descriptor plus program bytes) are about 75% of the bundle text. The binding bound on this path is not the 1 MiB admission string limit but the adapter response bound, `MaxObservationBytes/8` = 128 KiB under `DefaultLimits`, which is roughly 50 tools for this family.

**Result: D4 works today with no runtime change**, and is the selected design for now.

### E5: admitting the same bytes again (`TestE5ReadmissionIsChargedAgain`, `TestE5SpawnFirstAvoidsReadmission`)

A planner that asks for a specialist per subtask will often get the same one back. F2 gives it the same ID, and the store retains it once (`INSERT OR IGNORE`). But F5 as implemented charges every accepted admission:

| `MaxAdmissions` | Admissions of identical bytes | Charged | Spawn |
|---|---|---|---|
| 1 | accepted, then `admission_limit` | 5,185 | **none**: the second decision overwrote `accepted`, though the template is visible |
| 2 | accepted, accepted (same ID) | 10,370 | succeeded |

A refusal also carries no template ID, so a run cannot learn from it that the template already exists.

**Pattern that avoids the double charge with no runtime change.** The adapter returns the template's ID with its bundle (D4 computes it). The planner spawns first and admits only when the spawn is refused because the template is not visible (`template_missing`). Over two subtasks with `MaxAdmissions` 1 and `MaxInvocations` 2: one admission, two spawns, both succeed. A refused spawn of an unknown template is not charged (two invocations sufficed for one refused and two successful spawns).

## What failed, kept as results

1. **D1, the model writes the bundle.** Refused for every serialization but Go's exact output with correct SHA-256 (E1).
2. **D2 with the executor's decoding rules.** Admits a template that differs from what a literal reader of the proposal sees (E2), and silently rewrites lone surrogates.
3. **The executor's descriptor decoding under validator v1 (K1).** Same differential, no D2 needed. Fixed by validator v2 (ALN-92).
4. **F5 as implemented, for repeated proposals.** Re-admitting identical bytes costs a full charge, and a refused re-admission hides an existing template from a planner that reads the latest decision (E5).
5. A first draft of `TestD4CrashWindows` cut at "the second `intent.authorized`" assuming it was the admission intent. The trace showed admission intents are not authorized through that boundary; the cut fell after the admission. Cuts are now positions in a recorded reference trace, and the test checks the trace shape.

## Decision

- **Selected: D4** for model-proposed agents. The operator writes an instantiator (a typed spec to a template); the model capability's adapter runs it; the planner admits what the observation carries; F3/F4 bound the result. No runtime change. The spawn-first pattern avoids the re-admission charge.
- **Not selected now: D3.** It moves the instantiator into the runtime's trusted base and its replay check, adds a format, and buys only reviewability of the parameters, which D4 can have by returning the spec too.
- **D2 only in strict form**, if ever: syntax and schema checks before decoding.
- **F5 unchanged.** Charging again for identical bytes is wasteful but safe; the spawn-first pattern avoids it. Changing F5 is open question 2.

## Follow-ups (filed in Sprints with ESTIMATE)

- **K1 fix (research, then alan port):** decode admission bundles strictly (refuse repeated or case-variant keys, keys not spelled as their fields, invalid UTF-8, lone surrogates). Admissions record their validator version (`alan-research/template-validator/v1`), so the strict rules can be `…/v2` for new admissions while replay checks a v1 admission under v1 rules. No store format change should be needed; the ticket must confirm that. alan's `decodeBundle` has the same code (`internal/executor/template_admission.go`), so the alan port applies.
- **D4 for outside developers (alan):** an `author` helper that turns an operator's spec-to-template function and a spec schema into an adapter wrapper for the model capability, plus the spawn-first recipe in the docs and an example. This is the usability step: today a developer would have to discover E1–E5 to get a model-proposed agent working.

## Open questions for Jake

1. **Approval before admission.** Should a model-proposed agent need a human or policy approval step before it is admitted? D4 makes it possible to show a small spec instead of a bundle. K1 must be fixed before any approval of payload text means anything.
2. **F5 and identical bytes.** Keep charging the full count and bytes for re-admitting an existing template (current, safe, pattern needed), or charge identical re-admissions only the count (bounds rows, not bytes)? The second changes F5 and so the format line's semantics.
3. **What the observation should carry.** D4 currently records only the compiled bundle. Recording the model's spec beside it costs bytes but gives a reviewer the short form, and lets an audit recompute the bundle from the spec with the recorded instantiator version.
4. **Probing across roots (for multi-root stores).** A spawn of an unknown ID is refused `template_missing`, and of an ID admitted under another root `template_denied`. That distinction lets a run learn whether another root admitted a given template. With one root per store it is moot; F6 across roots should decide whether the two reasons merge.

## Assumptions and limits

- The model is scripted. No live model was called, so nothing here measures how often a real model produces a valid spec; D4 makes that question about a small typed record, which Phase 4A already handles.
- One instantiator family (a fixed-order tool caller). Richer families (loops, branching on tool results) change the size numbers, not the trust argument.
- Interruptions are in-process at step boundaries, not process kills. Process-level crash cuts for admission are not tested here.
- The D2 corpus is seven hand-written entries, not a fuzz campaign. The strict check is evidence for these encodings, not a proof that no other differential exists (for example, number formats in fields this corpus does not touch).
- Single trusted host and store, one root per store, as in Phase 4F.

## Manuscript

No semantics changed, so the manuscript is not edited here. Section 4.4 (open catalogue) and Section 6.2 (replay of admitted templates) describe admission correctly. When the K1 fix lands, Section 6.2 should say that an admission's payload is decoded strictly, so the retained descriptor is the only reading of the payload text.
