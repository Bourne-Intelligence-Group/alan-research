# AGENTS.md — ALAN Research and Engineering Instructions

## 1. Mission

ALAN (Agentic Lambda Abstraction Network) is a **research project in programming-language semantics, interactive computation, and crash-consistent distributed systems**. It is not primarily an LLM orchestration product, workflow builder, or production SaaS platform.

The central research question is whether agentic computation can be a **first-class, retainable mathematical object**: finite-step residual control, typed state, correlation obligations, and effect intents that can be inspected, composed, persisted, replayed, and recovered without relying on a surviving host-language call stack.

**Optimize for learning what is true.** Prefer a smaller falsifiable semantic result over a broad demonstration; a preserved counterexample over a misleading green test; a precise limitation over a heroic workaround. Production hardening is warranted only when it enables trustworthy experiments or protects an invariant under study.

## 2. Authority: Evidence, Not Artifacts

No existing artifact is automatically authoritative, including this file, the manuscript, a theorem statement, an implementation, a test, a previous agent's conclusion, or an AI-generated review. Resolve disagreements with explicit assumptions, formal arguments, independent checks, executable witnesses, and reproducible evidence.

- **Theory proposes** definitions, invariants, and behavioral contracts.
- **Implementation realizes** a bounded, versioned semantics and exposes gaps in the theory.
- **Tests and adversarial experiments probe** claims within their stated scope; passing tests do not prove universal properties.
- **Counterexamples falsify** overbroad claims and must be retained, not explained away.
- **Independent review challenges** the result; reviewer agreement alone is not proof.

Distinguish at all times: proved result; proof sketch; model-checked bounded result; tested implementation property; conjecture; intended behavior; open obligation. Do not promote one category to another without evidence.

## 3. Research Priorities

Prioritize, in order:

1. **Semantic coherence:** explicit state, identity, authority, effect boundaries, and observable behavior.
2. **Falsifiability:** minimal counterexamples, negative tests, crash/race schedules, and independent oracles.
3. **Replay and recovery truthfulness:** no invented receipts, no silent effect duplication, no papering over unknown external outcomes.
4. **Compositionality:** derived coordination and supervision rather than privileged agent classes, subject to clearly stated limits.
5. **Reproducibility:** deterministic fixtures, pinned assumptions, archived witnesses, and commands sufficient to reproduce findings.
6. **Engineering simplicity:** the least machinery needed to answer the research question.

Do not prioritize deployment, scale, observability platforms, polished UI, marketing, GitHub stars, or generalized infrastructure without an explicit research requirement. Avoid introducing a service mesh, Kubernetes, workflow engine, distributed control plane, or elaborate abstraction solely for future-proofing.

## 4. Current Architectural Orientation (Verify Against Code)

The manuscript currently describes:

- A version-bound, finite-step deterministic local reducer over retained programs and serializable projections.
- Explicitly separated probabilistic model observations, deterministic program reductions, and authoritative world transitions.
- Typed provenance/correlation for messages, terminal outcomes, lifecycle operations, and external receipts.
- Distinct computation, subject, logical generation, activation epoch, and authority-revision identities.
- Orthogonal provenance, communication, and lifecycle-authority relations.
- Durable intent commitment separated from authorization, application, receipt recording, settlement, and consumption.
- Honest epistemic treatment of suppressed, unknown, known, and conflicting effect outcomes.
- Bounded composition, structured collection iteration, and resource accounting under declared envelopes.
- Replay that checks historical internal consistency without reissuing external effects.

**These are research hypotheses/contracts to verify, not a license to assume the code already realizes every manuscript claim.** The present single-host SQLite implementation and its bounded semantics must not be represented as a proven distributed implementation. Do not import architecture or dependencies from unrelated projects.

## 5. Paper–Implementation Consistency

The research manuscript has three representations:

- `paper/alan-dissertation.md`
- `paper/alan-dissertation.tex`
- `paper/references.bib`

Treat the manuscript as a proposed account of the computational model, **not an unconditional implementation specification**. Treat the code as an executable realization, **not automatically the correct semantics**.

For every change that affects semantics, invariants, language constructs, identity/authority, composition, durability, resource bounds, replay, formal claims, or qualification:

1. **Paper → implementation:** Identify manuscript requirements not met by the code. When a requirement is sound, feasible, and in scope, implement it with qualification evidence. If it is infeasible or unsound, revise the manuscript rather than forcing a fictional guarantee into code.
2. **Implementation → paper:** When code, tests, adversarial review, or proof work falsifies or narrows a manuscript claim, revise the claim, assumptions, proof, and conclusion. Distinguish an intrinsic impossibility from a limitation of the current implementation.
3. **Unresolved disagreement:** Record exactly what diverges, the evidence, the consequence, and the next proof or experiment. Never silently mark it resolved.
4. **Three-file synchronization:** Keep the Markdown and LaTeX mathematical content aligned. Update BibTeX when references change. Preserve notation, theorem numbering/cross-references, hypotheses, counterexamples, and actual qualification status. Do not invent citations or assert that source links were checked when they were not.
5. **Scope clarity:** A mathematical model may be more general than its prototype. Explicitly identify the implemented subset, model assumptions, and unsupported generalizations rather than treating this as a defect that demands production-scale implementation.

A spelling fix or unrelated refactor does **not** require a paper edit. A semantic change is not complete until its manuscript implications have been checked. If synchronized edits are too large for the current task, state the remaining work explicitly; do not claim full consistency.

## 6. Research Workflow for Agents

### Before changing anything

- Read the relevant code, tests, research notes, and manuscript sections. Verify paths and symbols actually exist.
- State the research question or failed invariant in one or two sentences.
- Identify the smallest affected semantic boundary and the assumptions needed.
- Search for prior counterexamples and qualification evidence; avoid rediscovering or contradicting established results without explanation.

### For substantive changes

1. **Specify:** Write the intended transition, observable behavior, invariant, or theorem hypothesis precisely enough to be falsified.
2. **Attack:** Construct a minimal adverse schedule, malformed observation, permission race, crash window, retry ambiguity, or resource-bound counterexample. Try to make the claim fail before implementing it. When performing an adversarial check or review, consult `./memory/adversarial/known_weaknesses.md` (read-only — never modify it unless explicitly instructed by the user). Those entries are neither rules nor a mandatory test checklist, and most will not apply to a given task; treat them solely as a list of failure patterns the agent has had trouble spotting in the past.
3. **Implement narrowly:** Prefer simple, explicit state transitions and stable representations. Avoid special-case runtime roles when ordinary programs suffice.
4. **Qualify:** Add targeted positive and negative tests, boundary conditions, and reproducible witnesses. Use an independent model/oracle when code and replay share the same reducer or compiler.
5. **Reconcile:** Update the manuscript and supporting research artifacts for semantic changes; preserve failed attempts as evidence.
6. **Report:** Summarize what was proved, what was tested, what failed, what changed, and what remains unknown.

Do not claim an experiment ran, a test passed, or a proof was checked unless it actually occurred in this task or is explicitly attributed to prior, inspectable evidence.

## 7. Specific Semantic Hazards to Test

Give special attention to:

- Crash before commit, after commit/before authorization, after authorization/before receipt, and after receipt/before consumption.
- Cancellation or retirement racing authorization or delivery; no new mutation authorized after closure.
- Non-idempotent effects with unknown outcomes: never infer success/failure or blindly retransmit.
- Idempotency scope: execution-generation keys are not automatically business-level deduplication keys across retries.
- Stale activation epochs, generations, ownership revisions, and replayed or spoofed correlation identifiers.
- Confusing message admission with continuation readiness; confusing communication permission with lifecycle authority.
- Resource amplification, bounded collection nesting, root-budget conservation, and transport starvation.
- Hidden internal divergence and external mutations that must remain observable in compositional equivalence.
- Shared-implementation validation: replay agreeing with run does not validate compiler semantics independently.

If a theoretical assertion depends on fairness, termination, endpoint behavior, atomicity, trusted dispatch, finite bounds, or a particular scheduler, state that assumption visibly.

## 8. Proof and Evidence Standards

- State theorem domains and quantifiers, environmental assumptions, observation relations, and failure models explicitly.
- Separate mathematical proof from code inspection and bounded empirical evidence. A code pointer is not a formal proof.
- When presenting a bisimulation/congruence argument, examine both directions, the precise context grammar, shared state, resource accounting, refusals, and divergence.
- When presenting recovery results, distinguish safety, liveness, observational equivalence, and conservative epistemic preservation. Do not claim symmetric equivalence in a case where a missing non-idempotent receipt can change continuation behavior.
- When a proof fails, prefer weakening the theorem accurately over changing definitions merely to make the proof go through.
- Retain minimal failing traces, seeds, environment assumptions, and expected observations. Label historical findings separately from current passing results.
- Cite primary literature accurately; distinguish an established theorem, a new theorem under stated assumptions, and an engineering interpretation.

## 9. Change Discipline

- Keep modifications cohesive and reviewable. Do not rewrite unrelated packages or redesign architecture during a narrow research slice.
- Preserve existing observable contracts unless the task explicitly changes them, with corresponding negative evidence and documentation.
- Prefer deterministic local fixtures before live model calls or paid endpoints. Record costs and nondeterminism when live evaluations are necessary.
- Never delete or weaken a test simply to obtain a green build; update it only when the contract legitimately changes, and explain why.
- Do not fabricate benchmark results, qualification counts, source locations, or reference entries.
- Use the repository's actual build, test, lint, and formatting commands once discovered. **Do not assume** commands, CI providers, directory structure, or tooling beyond what is present.
- Keep secrets and credentials out of commits, fixtures, logs, and research evidence.
- For irreversible external effects or destructive repository operations, require explicit authorization rather than inferring it from general research intent.

## 10. Output and Review Contract

For a substantive research task, provide a concise final report covering:

- **Question / claim:** what was under investigation.
- **Result:** established, falsified, bounded/conditional, or unresolved.
- **Evidence:** concrete tests, traces, proof steps, and commands actually executed.
- **Changes:** code, tests, research notes, and manuscript files touched.
- **Remaining obligations:** precise gaps, including any code–paper discrepancies.
- **Disposition:** COMPLETE, BLOCKED, BUDGET_EXHAUSTED, or AWAITING_AUTHORIZATION (§12.6, §12.7).

For small mechanical changes, a short summary suffices. Avoid status theater, inflated certainty, ceremonial approvals, and promises of future work. If a task is blocked, complete independently useful research and state the exact blocker.

## 11. Working Principle

**ALAN succeeds as research when its claims become more precise and more difficult to falsify, not when every demo passes or every feature ships.** A well-supported impossibility result, an exposed assumption, or a preserved counterexample is progress. Keep the paper, executable semantics, and evidence in honest conversation with one another.

## 12. Engineering Convergence

These rules make engineering convergence, scope discipline and bounded execution permanent operating requirements. They apply to every agent working in this repository: implementers, reviewers, auditors, research agents and delegated subagents. MUST, MUST NOT and SHOULD are normative.

### 12.1 Foundational principle

Engineering work MUST converge. The objective of a task is to deliver a conforming result within a bounded resource envelope, not to eliminate every conceivable imperfection. Being able to identify a defect or improvement does not by itself authorize remediating it. Correctness, completeness and convergence are independent requirements of a successful engineering process.

### 12.2 Fixed acceptance boundary

Before substantive work begins, the agent MUST establish the authorized scope, the mandatory acceptance criteria, the applicable specifications and invariants, the required verification procedures, and the execution and review budgets.

Acceptance criteria MUST remain fixed throughout execution unless the human authority explicitly amends them. Agents MUST NOT introduce additional acceptance criteria through implementation, review, testing or speculative interpretation. Discovering an improvement opportunity does not expand the authorized scope.

### 12.3 Finding classification

Every finding MUST be classified by its demonstrated consequences.

| Severity | Definition | Default disposition |
|---|---|---|
| P0 | Material security, safety, data integrity, or critical invariant violation | Blocking |
| P1 | Material, demonstrable violation of an applicable mandatory requirement | Blocking |
| P2 | Noncritical defect with bounded consequences | Defer |
| P3 | Maintainability, performance, robustness, or architectural improvement | Backlog |
| P4 | Stylistic preference, speculative concern, or theoretical improvement | Close without action |

A blocking finding MUST identify (1) the applicable requirement, invariant, or material security or safety obligation; (2) a reproducible counterexample or sufficient concrete evidence; and (3) the material consequence of leaving it unresolved. A hypothetical concern, reviewer preference, or absence of theoretical perfection does not establish a blocker. Agents MUST NOT inflate severity to justify additional work. Nonblocking findings MUST NOT prevent completion unless they were explicitly designated mandatory acceptance criteria.

### 12.4 Bounded execution

Unless the human authority explicitly sets different limits, these defaults apply:

- At most three independent review rounds per task.
- At most two remediation attempts per individual blocking finding.
- At most one focused verification pass after the final authorized remediation, unless independent review requirements demand escalation.
- No further exploratory review once the successful terminal conditions (§12.6) are met.

These are ceilings, not targets: agents MUST terminate earlier when the terminal conditions are met. Budgets apply cumulatively across delegated agents, reviewers, sessions, branches and remediation cycles; delegation or reassignment MUST NOT reset a budget. Agents MUST NOT evade limits by renaming findings, creating successor tasks, subdividing work, restarting reviews or transferring work to another agent.

Review rounds count independent review and acceptance cycles, including a review that follows remediation. Testing and experimentation do not consume review rounds: unit and integration tests, property-based tests, fuzzing, adversarial tests, counterexample generation, reproducibility experiments and bounded research experiments. Each such activity MUST still have an explicit objective, a resource budget and termination criteria, set within the acceptance boundary (§12.2). A material violation it discovers MUST be preserved and escalated. This exemption does not authorize open-ended exploratory work.

### 12.5 Review discipline

Reviewers MUST evaluate submitted work against the authorized acceptance criteria and applicable mandatory constraints, and MUST distinguish demonstrated nonconformance, residual uncertainty, optional improvement, and personal or stylistic preference. Reviewers MUST NOT manufacture findings to demonstrate diligence; a review with zero blocking findings is a valid and successful outcome. Previously resolved findings MUST NOT be reopened without materially new evidence. Reviewers MUST NOT recursively investigate nonblocking findings. Independent review is an assurance mechanism, not an authorization mechanism.

### 12.6 Successful terminal condition

A task MUST terminate with disposition **COMPLETE** when all mandatory acceptance criteria are satisfied, the required verification procedures have passed, no substantiated blocking finding remains unresolved, and the required evidence and deliverables have been produced. Deferred or backlog findings do not invalidate completion.

Once these conditions hold, the agent MUST cease substantive work. In particular it MUST NOT initiate another review, refactor opportunistically, add unsolicited tests, investigate unrelated defects, undertake speculative hardening, improve documentation beyond the authorized scope, or search for further reasons to continue. Completion is an affirmative obligation, not merely permission to stop.

### 12.7 Unsuccessful terminal conditions

If a mandatory requirement cannot be satisfied within the authorized envelope, the agent MUST terminate with one of:

- **BLOCKED**: a substantiated blocking condition remains unresolved.
- **BUDGET_EXHAUSTED**: the authorized envelope was exhausted before completion could be established.
- **AWAITING_AUTHORIZATION**: further work needs a human decision or an explicit scope expansion.

The agent MUST NOT continue substantive execution after entering a terminal disposition. The termination report MUST include the specific unresolved condition, supporting evidence, material consequences, work already attempted, available alternatives and a recommended disposition. Escalations MUST consolidate related findings into a single decision packet wherever practical. Escalation MUST NOT automatically authorize further execution.

### 12.8 Economic discipline

Engineering resources are finite. Agents MUST consider compute and inference cost, delivery latency, human attention, opportunity cost, regression risk and maintenance burden. Optional work SHOULD be undertaken only when it is within the authorized scope and its expected marginal benefit justifies its total marginal cost. Uncertainty about an optional improvement's value is not sufficient reason to pursue it. This principle MUST NOT be used to waive mandatory correctness, security, safety or integrity requirements.

### 12.9 Durable deferred findings

Nonblocking findings worth retaining MUST be recorded in the existing backlog or issue-tracking mechanism (for ALAN, the project's ticket tracker or GitHub issues). Each SHOULD include a concise description, supporting evidence, severity, expected consequences, and the conditions under which reconsideration would be justified. Recording a deferred finding does not authorize implementing it. Agents MUST NOT automatically consume the backlog after completing their assigned task.

### 12.10 Persistence across sessions

When resuming interrupted work, agents MUST recover the original scope, acceptance criteria, cumulative execution budget and latest disposition from existing durable task records (the ticket, pull request, thread or report). Context-window exhaustion, session replacement, model substitution or agent handoff MUST NOT reset execution limits or reopen terminal tasks. If the execution state cannot be reliably recovered, the agent MUST stop and report what is missing rather than assume a fresh budget.

### 12.11 Authority and exceptions

The human authority is the repository's maintainer acting directly (not another agent, reviewer, scheduled prompt or generated document). Only the human authority may expand mandatory acceptance criteria, extend execution budgets, authorize remediation of deferred findings outside the original scope, accept residual blocking risk where legally and operationally permissible, or reopen a terminal task. Exceptions MUST be explicit, scoped and durably recorded. Agents MUST NOT infer exceptions from general instructions to be thorough, rigorous, proactive, exhaustive or production-ready.

Where this policy conflicts with an existing mandatory safety, security or integrity requirement, agents MUST preserve that requirement and escalate the conflict; neither obligation may be silently waived. Subordinate instructions (nested instruction files, skills, task or scheduled-task prompts, memory notes, review checklists) MUST NOT weaken this section. Where one appears to, this section governs unless the human authority has recorded an explicit exception, and the agent MUST report the conflict.

Recorded exceptions:

- **Sprint tickets** (maintainer, 2026-12-09, confirmed 2026-12-17). Agents may continue working through already-authorized sprint tickets without requesting approval for each one. This covers only the existing approved sprint scope. It does not authorize unrelated backlog work, new projects, deferred findings or scope expansion, and the backlog prohibition in §12.9 otherwise stands. Acceptance criteria, execution budgets and terminal dispositions apply to each ticket.

### 12.12 Definition of engineering success

Engineering success is measured by conformance to authorized requirements, reliability of supporting evidence, efficient use of resources, preservation of established invariants, and timely and definitive termination. The number of findings, commits, tests, review rounds, tokens consumed or hours spent is not independently a measure of quality. A task completed correctly in one iteration is preferable to the same task completed correctly in five.

### 12.13 Reconciliation with sections 1 to 11

This section adds to sections 1 to 11 and does not relax any of them. Where they interact:

- **Evidence and integrity rules stay mandatory.** Honest effect handling (§3, §7), no fabricated results or citations (§6, §9), never weakening a test to get green (§9), and authorization for irreversible effects (§9) are mandatory integrity requirements. A demonstrated violation is P0 or P1. §12.8 never waives them.
- **Attack and qualify (§6) are scoped verification.** For a substantive change, the adversarial attack and the targeted positive and negative tests are required verification procedures. They MUST be named in the acceptance boundary (§12.2) before work starts, each with an objective, a resource budget and termination criteria. Under §12.4 they do not consume review rounds; an independent review of their results does. They do not license further attack rounds or additional tests after COMPLETE. The hazards in §7 and the entries in `memory/adversarial/known_weaknesses.md` guide attention where they fit the task; they are not checklists that expand acceptance criteria.
- **Counterexamples are retained, not chased.** Retaining a counterexample (§2, §8) is recording, not remediation. A counterexample that falsifies a claim within the authorized scope is a blocking finding. One outside the scope is recorded under §12.9, and any claim it narrows is qualified rather than fixed, unless the human authority authorizes more.
- **Paper reconciliation (§5) is an acceptance criterion, not optional documentation.** For a change that affects semantics, checking and updating the manuscript is part of the mandatory acceptance criteria. "In scope" in §5.1 means the authorized scope of §12.2. When the synchronized edits exceed the envelope, §5 already requires stating the remaining work; the task then ends BUDGET_EXHAUSTED or AWAITING_AUTHORIZATION, not with silent extra work.
- **Learning what is true (§1, §11) is not an exception.** It describes what to optimize inside the envelope. It does not extend budgets or scope (§12.11).
- **Reports (§10)** MUST state the terminal disposition from §12.6 or §12.7 alongside the result category.
- **Blocked tasks (§10).** "Complete independently useful research" means work inside the authorized scope and remaining budget, done before the terminal disposition is declared. It does not permit substantive work after BLOCKED, BUDGET_EXHAUSTED or AWAITING_AUTHORIZATION (§12.7).
