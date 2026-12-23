# Phase 5C: independent review of the production design

The maintainer required an independent review of the revised design and model before any implementation (condition 7, 2026-12-23).

**What this review is.** A separate AI agent (Claude Opus 5.6, the same model family as the author) reviewed commit `7fa0d67e` without having taken part in the design. It was given the documents, the model, the `alan` code at `bf36d52` and the maintainer's conditions, and was asked to attack them. It wrote its own model, which shares no code with `research/keyedretry`. **It is not a review by a person or by another kind of model**, and errors that this family of models tends to make may have passed both.

**Verdict on `7fa0d67e`:** not ready. 0 P0, 2 P1, 6 P2, 5 P3. The core argument held, including Theorem 5C.1 with the reading taken before the commit. All counts in the design's §10 were reproduced.

## Findings and what was done

| # | Class | Finding | Change in the design |
| --- | --- | --- | --- |
| F1 | P1 | The check before a call compared the clock only with the send's own reading. If another call had seen the clock go back in between, and the host then paused, the send could still leave, and the effect could be applied twice | §4.2: the check uses the mark and the era. Reproduced in our model, and the corrected rule has no violation (`TestHostPause`, §10) |
| F2 | P1 | The settling result had no log record of its own, so Replay could not check that no send follows it, nor protect its class, send number and reading | §3 and §8: a `result` record over the whole row, in one commit with the observation. §7 corrected |
| F3 | P2 | A regression seen by a transaction that refuses could be rolled back and lost | §4.2, §4.3: always committed |
| F4 | P2 | An abandoned call that is still running can send beside a resend, also with a true clock | §4.2: it blocks resends. §2.2: an adapter sends nothing after its context has ended |
| F5 | P2 | Existing code paths would drop a mismatch or a stored error that came with odd metadata | §5.1: the class is read first and always retained |
| F6 | P2 | Class and disposition could contradict each other, such as `refused` with `validated` | §2.2: only fitting combinations settle |
| F7 | P2 | "In progress" as the answer to an only send settled as not applied, although it shows a broken assumption | §2.2, §5.1: a class of its own that never settles |
| F8 | P2 | New fields could change the bytes of existing formats. A fixture contract could be used through a local proxy | §2.2: fields dropped and left out when empty. §2.3: only `alantest` can create a fixture contract |
| F9 | P3 | The source revision was not checked before a resend | §4.2 |
| F10 | P3 | "Reported once" was undefined after a crash | §5.2, §5.3 |
| F11 | P3 | Two readings in the commit of a first send under a wait deadline | §3: one reading |
| F12 | P3 | The full rule set had not been run with clock steps | §10: run without waits. Together with waits it is too large, and §10 says so |
| F13 | P3 | `EffectID` had no limits | §2.2 |

The findings below P1 were fixed because each needed only a few words before anything is built.

## Verification of the fixes

A second fresh agent of the same kind checked commit `2a193252` against the list above, once. **It found F1 to F13 closed**, and that `TestHostPause` is not vacuous. It found three new points in the corrected text:

| # | Class | Finding | Change |
| --- | --- | --- | --- |
| N1 | P1 | A reading after the year 9999 did not move the mark. If the clock then came back too low but above the old mark, a step that the store had seen went unrecorded, and a duplicate could follow | §4.4: such a reading counts as the nearest limit. `TestObserveOutsideTheRange` runs the trace |
| N2 | P2 | §8 would have rejected a call that was refused before any send | §8 |
| N3 | P3 | A pause between the check and the call was not named | §4.2, §10 |

**These last three changes have been tested as stated, but not reviewed again.** The budget was one review and one verification.

## The reviewer's own model

About 170 lines, three sends, two owners, one clock step of +2, −2 or −4 ticks, host pauses, and another call that reads the clock. No waits, mismatches or effect IDs. It stopped at 5 million states, so the rows marked "capped" are not exhaustive. The program was not kept in the repository.

| Case | W=4, L=2 | W=3, L=1 |
| --- | --- | --- |
| True clock | 1,279,103 states, none | 552,524, none |
| True clock, host pauses | 1,579,658, none | 718,759, none |
| Clock steps, all seen | capped, none | 3,864,519, none |
| Clock steps, all seen, host pauses, design as reviewed | violations (F1) | violations (F1) |
| The same with the corrected check | capped, none | 5,028,164, none |
| True clock, adapter sends after its context ended | violations (F4) | violations (F4) |
| Clock steps, hidden | violations, as documented | violations, as documented |

**Not checked by the reviewer:** what providers document, waits together with resends in its own model, `ToolLoop`, upgrades, `alantest`, and the inspection code in detail. F2, F3 and F5 to F8 come from reading and not from a failing store.
