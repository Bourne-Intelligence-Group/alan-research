# Claim ledger

This ledger records the epistemic status of every numbered or named formal item in
[`paper/alan-dissertation.md`](../paper/alan-dissertation.md), as AGENTS.md section 2
requires: proved result, proof sketch, model-checked bounded result, tested
implementation property, conjecture, intended behavior, or open obligation. It also
records whether [`paper/alan-dissertation.tex`](../paper/alan-dissertation.tex)
carries the item.

The sweep was made on 2026-12-11 (ticket ALN-25) against main `e4cee85b`. Phase 2E's plan calls this record "the claim ledger (C48)"; no earlier file of that name existed. It reads
the manuscript and its cited evidence. It does not re-check any proof. A "proof"
entry means the Markdown gives a complete argument, not that the argument was
independently verified.

## How to use it

- Update a row in the same PR that changes the claim, its label, or its evidence.
- A row marked **unreconciled** names the follow-up ticket that owns it. Do not
  treat it as settled until that ticket lands.
- LaTeX numbering gaps were closed by ALN-44, and CI checks them. Labels and
  arguments are owned by the tickets named in each row.
- The bibliography and the committed PDF are checked too (ALN-29). Prose the
  LaTeX still condenses, in Sections 1 to 6.7, is ALN-60. List it with
  `python3 scripts/ci/manuscript_parity.py --prose-report`.

## Section 2: expressiveness and termination

| Item | Status in the Markdown | .tex | Next step |
| --- | --- | --- | --- |
| Def 2.1, contextual equivalence | Definition | Present | None |
| Def 2.2, macro-eliminability | Definition | Present | None |
| Thm 2.3, inexpressibility of `Conditional` | Proof | Present | None |
| Thm 2.5, bounded supervisory policy | Labeled proof sketch (program invariant over the listing; Store steps by code reading) plus tested implementation property | Present | None |
| Lemma, finite parent traces at a ledger-only boundary | Proof (unnumbered) | Present, as an unnumbered lemma | None |
| Thm 2.6, laminar cursor conservation | Proof | Present | None |

## Section 3: determinism

| Item | Status in the Markdown | .tex | Next step |
| --- | --- | --- | --- |
| Lemma 3.1, purity and strong determinism of the reducer | Proof | Present | None |

## Section 4: authority, identity, resources, composition

| Item | Status in the Markdown | .tex | Next step |
| --- | --- | --- | --- |
| Thm 4.1, authority non-amplification (I3) | Labeled tested implementation property (ALN-43) | Present | None |
| Def 4.2, domain-separated admission and identity algebra | Definition | Present | None |
| Prop 4.3, collision freedom | Labeled proof under stated assumptions: (1) needs UTF-8-valid fields (counterexample `\xff`/`\xfe` otherwise; ALN-74 makes admission refuse them), (2) needs uniform independent `crypto/rand` namespaces. No hash is involved | Present | None |
| Thm 4.4, root resource conservation | Labeled tested implementation property | Present | None |
| Def 4.5, admissible composition contexts | Definition | Present | None |
| Def 4.6, budget-indexed bisimulation | Definition | Present | None |
| Lemma 4.7, nonblocking turn structure | Code-level justification, stated as an obligation | Present | None (label already says obligation) |
| Thm 4.8, conditional congruence | Labeled open general claim | Present | None |

## Section 5: lowering and effect evidence

| Item | Status in the Markdown | .tex | Next step |
| --- | --- | --- | --- |
| Prop 5.1, lowering into ITree | Labeled definition, well-defined by guarded corecursion (proof sketch) on the fault-free domain; faults are outside it | Present | None |
| Def 5.2, evidence for one original effect | Definition | Present | None |
| Lemma 5.3, first settlement and durable receipt evidence | Labeled tested implementation property (projection by $H$ is a definition; monotonicity and crash survival by code reading and crash-cut tests) | Present | None |
| Thm 5.4, source closure before first permission | Labeled tested implementation property under a trusted dispatcher; the withdrawn launch clause is an unnumbered remark | Present | None |

## Section 6: crash consistency

| Item | Status in the Markdown | .tex | Next step |
| --- | --- | --- | --- |
| Prop 6.1, no unconditional symmetric crash bisimulation in W3 | Proof | Present | None |
| Def 6.2, epoch-abstracted store projection | Definition | Present | None |
| Def 6.3, observational bisimulation modulo epoch | Definition | Present | None |
| Def 6.4, directed epistemic prefix | Definition | Present | None |
| Def 6.5, epistemically convergent supervisory continuations | Definition | Present | None |
| Thm 6.6, two-regime durable computation | Part I proved under hypothesis (W). The 2026-12-11 note (anchor `thm66-part1-2e`) adds (W_d) for state admitted in the digest formats 100–109, as a tested implementation property ([Phase 2E qualification](foundational/phase2e/03-qualification.md)). Parts II and III are labeled open obligations | Present, with both revision notes | None (ALN-27 done) |
| Thm 6.7, non-deduplication across retry generations | Proof and executable witness | Present | None |
| Prop 6.8, causal consistency of store snapshots | Labeled tested implementation property | Present | None |
| Phase 4E release paragraphs (Sections 5.3, 6.3, 6.4, 6.5), ALN-55 | Labeled tested implementation property (release, fence, Replay checks, formats 120 and 121); the directed relation after a release is stated as open. The owner-end assumption (an epoch ends only after its transports end) is stated, and the bounded model shows it is needed (M9, ALN-75) | Present | None |
| Phase 4G paragraphs (Section 4.2 generations of a declared peer, Section 6.9 detecting the serial wait), ALN-65 | Tested implementation property (A1/A2 under `alan/1i/v1`; `BlockedRuns` sound by construction, completeness checked over a finite straight-line family, not proved) | Present | alan port ALN-66 |
| Phase 4H paragraph (Section 6.7, two stores on one host), ALN-68 | Tested implementation property at seven process cuts plus four in-process witnesses; the cross-store cut is checked externally, not proved | Present | Settled by Phase 4I below |
| Phase 4I paragraph (Section 6.7, settling a cross-store send), ALN-82 | Bounded model-checked property of the specification (fence-if-absent plus adoption, `research/peerfence`); tested property of the receiver half over TCP with a fault proxy (`research/crosshost`, 9 witnesses, 200-schedule campaign per policy). Not proved | Present | Adoption profile in the sender executor (ALN-83); first-class fence at the receiver (ALN-84) |
| Phase 4J paragraph (Section 6.7, conditions and retention for cross-store settlement), ALN-85 evidence, ALN-86 amendment, decisions D1–D3 (`docs/foundational/phase4j/01-decisions.md`) | Counterexamples from bounded exploration (`research/settlement`); prose arguments independent of the explorer (rollback cannot invent a receipt, in-store incarnation detects nothing, partition indistinguishability, retention lower bound), not machine-checked; necessity and sufficiency of the safety conditions model-checked within bounds only, not claimed in general; D1–D3 are semantic commitments, D1's retry rule stricter than the model requires; one store measurement | Present (awaiting review) | Unbounded proof or independent model-checker cross-check; several senders per receiver; anchor failure model (anchor out of runtime scope, D2); O(window) retention qualified by a bounded obligation window (D3); no implementation authorized |
| Durable store state, owner-lock sentence (Section on the durable store $\mathcal{D}$), ALN-78 | Tested implementation property: loss of the lock file is detected before each commit and dispatch; not exclusion. Counterexample retained in [history](history/2026-12-12-owner-lock-loss.md) | Present | None |
| Phase 4F paragraphs (Section 2.3 admission not macro-expressible, 4.3 admitted template identities, 4.4 open catalogue and the extension of Theorem 4.4(1), 6.2 replay of admitted templates), ALN-62 | Argument for non-expressibility; tested implementation property (F1–F7 in formats 122 and 123; witnesses for M1–M5); ID injectivity rests on digest collision resistance | Present | alan port ALN-63 |
| Phase 4K report (from a model's proposal to an admitted template), ALN-91 | Tested implementation properties of the research executor in named scenarios (`research/templatesynthesis`); the D2 parser differential is cross-checked at the syntax layer by an independent stdlib Python reader; the D3 argument is prose; finding K1 (descriptor decoded case-insensitively) was a witnessed defect, fixed by template validator v2 (ALN-92; tested implementation property, v1 admissions replay under v1) | Section 6.2 sentence on validator v2 (ALN-92); the D1–D4 results are not in the manuscript | alan port ALN-93 |
| Phase 4M report (structured tool results in a tool loop), ALN-102 | Tested implementation properties of the research executor for the witness program (`research/structuredresults`, M1–M7); M2 is a retained counterexample to a naive loop construction, not a reducer defect | Not in the manuscript (no claim moves; construction-level result) | alan port ALN-103 |
| Def 6.9 and Thm 6.10 (Section 6.21, program evolution), Phase 5A, I121; manuscript section I122 | Thm 6.10: proof in prose (Phase 5A paper §7.3), reviewed blind by a separate AI agent (I142), not by a human expert and not machine-checked. The review falsified part (5) under the first, per-peer definition of (R); (R) now compares the joint peer-visible event sequence. Necessity of (A), (R) and (C): model-checked within bounds only (`research/programevolution`, length-5 family, 754,912 scenarios; ablations), not claimed in general. Necessity of (At), (V) and (Δ): hand-written witnesses. Zero violations under the minimal guard is a bounded result, not a safety proof. The model shares its condition definitions with the theorem. Conjectures C1 (refinement) and C2 (decidability) stated, untested. Not realized by the executor: one program per run today. I130: the model's straight-line (R) comparison is unsound once programs branch (501,988 counterexample pairs at length 6), so the family's zero-violation results hold for straight-line programs only. The production design's stricter admission (derivation, identical effect inputs, peer-slice check) is policy, not a change to the theorem; its two proof sketches are false as written (I142: counterexamples from compiled programs) and proved in corrected, weaker form under hypotheses H1 to H5 (`docs/foundational/phase5a/06-proofs.md`). The maintainer accepted that weaker guarantee, (R°), and its six rules for the design on 2026-12-22 (I145) | Present (awaiting review; final paragraph subject to proof and editorial review) | Maintainer review of the section; human or machine-checked proof of Thm 6.10 and `06-proofs.md`; H2 to H5 are assumed, not checked; untested scopes in `05-proof-checks.md` §4 |
| Phase 5B report (durable timers and deadlines), I143 | Thm 5B.1 and Prop 5B.2: proof in prose, not independently checked or machine-checked. Need for R1 and R5 to R10: model-checked within bounds only (`research/durabletimers`, length-4 family, 1,302 scenarios per rule set); R3, R4 and R11 not shown to be needed one at a time. H0a (a timer as an ordinary effect) also falsified on the research executor by a kill witness. Zero violations under the full rule set is a bounded result, not a safety proof. Not realized by the executor | Not in the manuscript (paragraph proposed, held for review) | Maintainer's decisions in `docs/foundational/phase5b/01-decision.md` |
| Sections 6.8 to 6.20, phase results | Each labeled in prose (finite model, bounded model check, conditional source argument, tested property) | Present as subsections. The prose report finds no condensed paragraphs here. They contain no numbered results | None |

## Section 7: counterexamples

| Item | Status in the Markdown | .tex | Next step |
| --- | --- | --- | --- |
| Counterexamples 1 to 5 (7.1 to 7.5) | Retained counterexamples with phase references | Present | None |
| Counterexample 6 (7.6, Receive-wait upgrade hypothesis), Phase 5A | Retained bounded counterexamples (`research/programevolution`, family report `docs/foundational/phase5a/family-5.json`, catalogue witnesses 5.1 to 8.8) | Present (awaiting review) | None |

## Links

The same sweep checked all 165 links in the Markdown manuscript: no relative link or
anchor is broken. One link to code pointed at `blob/main`, so it would drift. It now
points at commit `ce8108469377f30b6e7bc4abf435be964917a9bc`.

## Summary

- Five items carry no status label or argument that matches their claim: Thm 2.5,
  Lemma 5.3 and Thm 5.4 (owned by I57), and Prop 4.3 and Prop 5.1 (owned by I58).
  I57 (ALN-57) labeled Thm 2.5, Lemma 5.3 and Thm 5.4, and I58 (ALN-58) gave Prop 4.3 and
  Prop 5.1 arguments with explicit assumptions, on 2026-12-12. I58 found that Prop 4.3 (1)
  fails for invalid UTF-8; the research executor bug it exposed is fixed by ALN-74.
- The sweep found eleven items and all of Section 7 missing from the .tex, and two
  titles that differed. ALN-44 closed these on 2026-12-11. `scripts/ci/manuscript_parity.py`
  now checks the numbering of every formal result and counterexample in CI.
- No item claims more than its cited evidence supports, apart from the five above.
