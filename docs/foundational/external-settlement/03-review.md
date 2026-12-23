# Independent review

**This was a review by a separate AI agent of the same model family as the author, not by a person.** It got the acceptance criteria, the documents and the code of commit `807f2f3b`, and was asked to derive the class table and the rule by itself before it read the author's models. One review round of at most three was used, and one focused check of the corrections.

## Round 1

Verdict: the settlement rule is sound, the class table and the matrix numbers are right, and three claims were not acceptable as written. No P0.

The reviewer's own Python model covered classes 1 to 8 (up to 3,976 states a class). It agreed with §6 of the study. It also ran the author's explorer on 160 combinations of provider capabilities with keys kept for ever and found no unsound settlement.

| Finding | Class | What was wrong | Correction |
| --- | --- | --- | --- |
| **P1-1** | P1 | Proposition 9 and "all but one case" were false as stated. If work can end without a trace, "processing" and then "nothing found" justifies "not applied" for an only copy. The error was on the safe side | Hypothesis added, third kind of case listed, transition added to the model, test runs with and without it |
| **P1-2** | P1 | "Nothing found after the bound" was called justified without the condition that the provider still keeps its records. **Unsafe if followed**: a program would book twice. The proposed store rule was not affected | Condition restored everywhere. The design no longer points programs to it. New test with both counterexamples |
| **P1-3** | P1 | The counterexample for "crash after it is saved" contained no crash. The model could get stuck without one | The second commit is now a step of its own that a crash loses. Not stuck without a crash, stuck with one |
| P2-1 | P2 | Completeness was claimed for 2, 3 and 4 pieces and tested only for 3 | Tested for all three (4 without a clock) |
| P2-2 | P2 | The text said that 5C's `refused` never settles. It does for an only send (K5) | Corrected in both documents |
| P2-3 | P2 | The table of failed assumptions left out a case for class 7 | Footnote extended |
| P3-1, P3-2 | P3 | Two limits of the models were not stated | Added to §13 |
| P3-3, P3-4 | P3 | A wrong reference, and a sentence too strong for classes 8 and 9 | Corrected |

Not checked by the reviewer: class 9 and changeable tentative answers in its own model, an independent model of `commit`, the literature and provider documentation, and whether the proposed API can be built beyond reading it.

## Focused check of the corrections

A second separate AI agent checked commit `ba74dc07` against the findings. Nine of ten were resolved and the corrected models were right. It found two things, both text:

| Finding | Class | What was wrong | Correction |
| --- | --- | --- | --- |
| Rest of P1-1 | P1 | The held manuscript text still said that non-execution can be shown "only" in two ways | Reworded |
| New, present since `807f2f3b` | P1 | **`fenced` had the gap of P1-2.** A provider that has forgotten an executed call can close its key, the proposed rule then settles as not applied, and the program books twice. The models knew a fence only together with records kept for ever | Condition stated in result 1, §4, Proposition 5 and §11, and made part of what a declaration promises (02 §3). New test `TestFenceNeedsCompleteRecords` |
| New | P3 | A mix of a refused and an arrived copy fitted none of the three kinds | Added to way 3 |

**These last corrections were checked by the author's tests and not by another reviewer.** The repository's budget allows one focused check, and it was used.
