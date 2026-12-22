# Phase 5A: bounded checks of the production design's proof sketches

Status: **research result, for the maintainer's review** (Sprints I130, 2026-12-21). It runs the two bounded checks proposed in [the production design](04-production-design.md) §12, which the maintainer authorized on 2026-12-21 at 13:16 UTC. Nothing here changes the executor, a store format, a registry, a public API or runtime behavior. The code is in [`research/programevolution`](../../../research/programevolution): `model.go` (derived transitions), `family.go` (`RunDerivedFamily`), `derived_test.go`, `slice.go` and `slice_test.go`.

> **Later result (I142, 2026-12-22).** Both sketches were then found false as written, on programs these families cannot express, and derivation needs a fourth reachability rule (merged event order). The results below stand within their stated families. See [06-proofs.md](06-proofs.md). The corrected rules were adopted into the design on 2026-12-22, so references below to the design's §4.3 and §5 mean its version at `ee01fba7`.

**Budget, fixed before the runs.**

- Check 1: the Phase 5A family at length 5.
- Check 2: the largest length that finishes in 10 minutes or less.
- One pass each, with no exploration after the results were recorded.

Length 6 of check 2 took 32 s, and length 7 passed 10 minutes and was stopped, so check 2 is reported at length 6.

## Summary

| Claim under test | Check | Result | Kind |
| --- | --- | --- | --- |
| §4.3: a derived transition carries every obligation | Check 1, length-5 family, 754,912 scenarios | No obligation mismatch and no violation in 15,140 admitted scenarios | Bounded |
| §4.2: derivation implies Phase 5A's alignment (A) | Check 1, same run | Never failed | Bounded, and immediate in the model (§1.3) |
| Derivation establishes historical reachability, not a weaker compatibility | Check 1 and an argument against the executor | **Holds in the model. In the executor setting, three gaps reduce it to compatibility unless closed** (§2). Each needs a mechanical rule, added to the revised design | Argument; the gaps are found by reading the code, not by the model |
| Derivation establishes the residual protocol (R) | Check 1, ablation | **No.** Without (R), 11,198 of 31,154 admitted scenarios violate | Bounded negative result |
| §5: peer-slice identity implies (R) when programs branch | Check 2, 6,814,024 residual pairs | 0 unsound. 353,360 pairs where (R) holds are refused | Bounded |
| Phase 5A's straight-line residual comparison is valid with branches | Check 2 | **No.** It accepts 501,988 pairs where (R) fails | Bounded negative result |

## 1. Check 1: derived transitions

### 1.1 What was added

A `Derive` migration in the model carries nothing:

- The destination's owed replies are recomputed by re-executing the destination over the run's recorded past. Each trace step now records the message a receive consumed, as a history row records its selected observation.
- The data value is recomputed the same way.
- Effect records belong to the store and are kept as they are.

The `Derived` guard admits a `Derive` migration only when the destination's first k instructions equal, in order, the k instructions the run executed in its current generation, and the destination position is k. Every other guard refuses `Derive` migrations, so the Phase 5A family is unchanged. A rerun at length 5 reproduced `family-5.json` exactly: 754,912 scenarios, 51,925,500 states, and every guard's counts.

Two diagnostics are charged to a `Derived` guard whenever it admits an upgrade:

- `derive_not_aligned` fires if the state fails Phase 5A's (A).
- `derive_obligation_mismatch` fires if the recomputed obligations differ from the run's actual obligations O(σ). This tests §4.3 directly, because the recomputation never reads `r.Owed`.

### 1.2 Family result

Command: `PROGEVO_MAXLEN=5 PROGEVO_DERIVED_OUT=derived-5.json go test -run TestDerivedFamily ./research/programevolution` (46 s). Report: [`derived-5.json`](derived-5.json). The family has the same 617 programs and 9,461 pairs, with every source position and every destination position. That gives 754,912 scenarios and 31,950,709 states, with 0 truncated.

| Guard | Admitting scenarios | Violating | Kinds |
| --- | ---: | ---: | --- |
| derived (derivation + residual protocol) | 15,140 | **0** | |
| derived without residual protocol | 31,154 | 11,198 | dropped reply 7,396; protocol refusal 4,486; stranded message 3,476; message schema changed 2,212; orphaned result 1,914 |
| minimal, Phase 5A (carrying migrations only) | 15,140 | 0 | |

Neither diagnostic fired in any scenario.

**Coverage.** Of 54,466 (pair, source position) points, minimal admits an upgrade at 15,140 and derived at 15,140, all of them the same points. Within this family, the stricter production rule refuses nothing that Phase 5A's permutation-tolerant alignment admits. That is a property of straight-line programs of this size, not a general claim.

### 1.3 How much check 1 shows

- **The alignment diagnostic is weak evidence.** In the model, exact ordered derivation implies the multiset alignment by construction. That it never fired confirms the implementation and nothing more.
- **The obligation diagnostic is the substantive check.** Recomputed obligations equal the source's actual obligations in every admitted state:
  - in-flight, unknown and known effects;
  - one crash;
  - every interleaving with the peer's sends.

  This is bounded evidence for §4.3. It covers the obligation kinds the model has: owed replies, inbox and effects. Cursors, lifecycle awaits and composition are not in the model.
- **Derivation is not enough without the residual protocol.** The ablation shows this, with the violations above. Derivation establishes the past. The future needs (R). The witness "derivation does not establish the residual protocol" (`derived_test.go`) is the smallest case: v1 `[recv(p1,t1) reply(t1)]`, v2 `[recv(p1,t1) recv(p2,t1) reply(t1)]`, derived at position 1. v2 waits for a notice nobody sends, and the reply is dropped.

### 1.4 Witnesses (`derived_test.go`)

| Case | Result |
| --- | --- |
| Effect committed at the upgrade, then in flight, unknown after a crash, or known | Admitted, no violation. v2 awaits the same intent under the same declaration |
| Recorded result whose declaration v2 changes | Refused at every point after the request. No derivation exists |
| Owed reply | Recomputed from the recorded request. Admitted, no violation |
| Destination before an effect already requested (Phase 5A witness 7.4) | Refused. The duplicate logical effect cannot arise |
| Derivation without the residual protocol | Dropped reply. The derived guard refuses |
| Two successive derived upgrades, v1 → v2 → v3 | Admitted, no violation. The second derivation re-executes v3 over the whole past, including v2's step |

## 2. Does re-derivation establish historical reachability?

The question is whether a successful derivation shows that the destination program P′ could actually have produced the run's recorded history, which is (A), or only that P′ is compatible with it.

**In the model, it is reachability.** Exact derivation constructs a path of P′ that performs the recorded steps in order and ends in σ′. Every step of that path is a P′ step under the model's semantics.

**In the executor setting, the derivation as §2 of the design stated it does not yet establish reachability.** Reading the code found three gaps. Each would let a derivation succeed although no execution of P′ could have produced the recorded history. Each is closed by a mechanical rule, now part of the revised design.

### Gap 1: the starting state is chosen, not recorded

The design let the host supply ι′, the initial projection the derivation starts from, validated against P′. A path of P′ from an arbitrary valid ι′ reaches σ′. But the run was started with a recorded initial projection `runs.initial`, which is part of its history. A ι′ that differs from it on a field both programs declare is a different start, so the path proves only compatibility.

**Rule:** ι′ is the run's recorded initial projection itself, unchanged, and it must validate under P′. If P′ cannot accept the recorded start, the upgrade is refused. Successive upgrades use the same original start, so nothing can drift.

A weaker rule would let the host add fields that only P′ declares, or drop fields only the source declares. It gives reachability from a start the record does not contain, which is compatibility for those fields. It is left out of the initial scope, as decision 1 directs, rather than adopted.

### Gap 2: past refusals are not re-derived

The derivation replays the observations x consumed. It does not look at admissions to x that were refused. If P′ would have admitted a message that the source refused, P′'s history would contain an admission, and possibly a receive, that the record does not have. The peer was told "refused" (`schema_invalid`). That is a different history.

**Rule:** every refused admission to x whose reason depends on the program must also be refused under P′. Today `schema_invalid` is the one reason that does: `authorAdmissionValid` reads only the program and the descriptor. The check is static: `authorAdmissionValid(P′, d)` must be false.

The model cannot show this gap. In its well-formed family, no message is ever refused without the upgrade.

### Gap 3: effect inputs that differ

The first design allowed a destination whose re-executed intent had a different payload, and recorded the difference. The recorded result was produced for the source's request. A P′ execution would have sent another request, and the record holds no response to that request. So the path the derivation builds is not a path of P′ in any world consistent with the record.

This is the maintainer's decision 2, and it is a reachability argument, not only a policy choice. Divergence gives compatibility at most.

**Rule:** intents must match on identity, declaration and payload. Divergence is refused.

### What reachability rests on once the gaps are closed

- **Selection.** At each step, the derivation selects the recorded observation. `Store.Commit` accepts any eligible, unconsumed observation the caller names (`store.go`, `Commit`), and the runner's choice of the first one is scheduling, not semantics. So a P′ step that selects the recorded observation is a legal step if the observation was eligible at that time. It was present, because the source consumed it there.

  Eligibility must be judged **as of that step**. Today `supersededByRelease` reads the release records as they are now. A derivation must not refuse a consumed observation because of a release recorded after it was consumed. This is a precise rule for the implementation, not a gap in the argument.
- **Environment.** The recorded results and messages are one possible environment of P′'s identical requests. A nondeterministic world could have answered differently. That does not matter: reachability needs one path, not every path.
- **Retry generations.** A derivation covers the current generation. A generation created by a retry starts on the version the retry decision records (design §7).

With the three rules, derivation establishes (A) with the identity permutation, for the executor's events: consumed observations, emitted intents, refused admissions and the recorded start. This is an argument from the code at `cc10badf`, not a model result.

## 3. Check 2: the peer-slice check when programs branch

### 3.1 What was built

Check 2 is a static check, independent of the explorer (`slice.go`). The language adds `if(e,+k)`: when effect e's result value is 1, skip the next k instructions.

**Well-formed programs**:

- every region ends inside the program and nests inside any enclosing region;
- each effect is requested and awaited at most once, outside any region;
- an `if` reads only an effect already awaited.

**Oracle for (R).** For every assignment of the two effects' result values, the same assignment for both programs, as "the same environmental responses" in Definition 6.9 requires, the source from pc and the destination from pc2 must perform the same sequence of peer-visible instructions.

**Slice check, as the design states it.** Build each residual's peer slice:

- the peer-visible instructions;
- each `if` whose region contains a slice item, with that region as its body;
- the request and await of every effect such an `if` reads, iterated to a fixpoint.

The check passes when the two slices, written without instruction indices, are equal.

**Family.**

- Every well-formed program with at least one `if`, of length up to 6: 2,620 programs.
- Every well-formed single edit of each, of length up to 7: 130,740 pairs.
- Every pair of positions (pc, pc2), not only aligned ones, so soundness is tested for every pair of positions: 6,814,024 checks.

Command: `PROGEVO_SLICE_MAXLEN=6 PROGEVO_SLICE_OUT=slice-6.json go test -run TestSliceFamily ./research/programevolution` (30 s). Report: [`slice-6.json`](slice-6.json).

### 3.2 Result

| Count | Value |
| --- | ---: |
| (R) holds by the oracle | 934,968 |
| Slice check accepts | 581,608 |
| **Accepted where (R) fails (unsound)** | **0** |
| Refused where (R) holds (incomplete) | 353,360 (37.8% of the pairs where (R) holds) |
| Phase 5A's straight-line comparison accepts where (R) fails | **501,988** |

- **Soundness.** In this family, slice identity never accepted a residual pair whose peer protocol differs. This is bounded evidence for the §5 sketch, not a proof.
- **Incompleteness is large.** The smallest retained example: source `[reply(t1) req(e1,t1) await(e1,t1) if(e1,+1) reply(t1)]` at position 1, destination `[req(e1,t1) await(e1,t1) if(e1,+1) reply(t1)]` at position 1. The protocols agree, but the effect call is in the source's residual and in the destination's past, so the slices differ. Refusal is intended (decision 1), and this is what it costs.
- **Negative result: the Phase 5A model's (R) check is valid only for straight-line programs.** It compares the peer-visible instructions of the residuals in order, ignoring branches. In the branching family it accepts 501,988 pairs where (R) fails. The smallest: `[req(e1) await(e1) if(e1,+1) reply(t1)]` against `[req(e1) await(e1) reply(t1)]`. The second always replies, the first only when e1's result is 0. Phase 5A's paper already confines its family to straight-line programs, and the family's zero-violation results stand within that scope. They cannot be read as evidence for programs that branch.

### 3.3 What check 2 does not cover

- **Branches on message content.** Branches read only effect results. In the executor, branches can also read received data. A branch on a received message's content puts that receive in the slice, but the oracle does not model message values.
- **Loops**, `ForEach` and variables written and read through data.
- **Condition 2 of the slice check**, that σ and σ′ agree on the variables the slice reads. Here it holds by construction, because effect results are shared records and nothing else is read.
- **The obligations around the residual.** Check 2 tests (R) alone. Check 1 tests the conditions together, but only for straight-line programs.

## 4. Assumptions and remaining obligations

| Item | Status after these checks |
| --- | --- |
| §4.3, derived transitions carry obligations | Bounded evidence for straight-line programs with replies, inbox and effects (check 1). Argument only for cursors, lifecycle awaits and composition. Not proved |
| Derivation establishes (A) | Model: yes. Executor: an argument, holding once gaps 1–3 are closed by mechanical rules (§2). Not proved |
| Derivation establishes (R) | **No** (check 1 ablation). (R) needs its own check |
| §5, slice identity implies (R) | Bounded evidence for forward branches on effect results (check 2, length 6). Not proved. Message-content branches and loops are untested |
| Phase 5A family's (R) check | Valid for straight-line programs only (check 2, 501,988 counterexamples with branches) |
| The cost of refusal | Check 2: the slice check refuses 37.8% of residual pairs that keep the protocol. Check 1: no extra refusals in the straight-line family |

**Disposition: COMPLETE** for the authorized checks. No counterexample to either proof sketch was found within the bounds. Two negative results and three gaps are recorded above. Nothing was pursued beyond the budget.
