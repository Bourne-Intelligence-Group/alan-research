# Phase 4M: structured tool results in a model-proposed tool loop

Status: specification with executable witnesses on the research executor
(Sprints ALN-102, base `alan-research` `554064b1`, `alan` `69091c19`). Nothing
here changes the executor, a store format, a public API or runtime semantics.
The witness program is `research/structuredresults/structuredresults_test.go`
(`agent`). The runtime port is ALN-103.

## Question

[Phase 4L](../phase4l/00-contract.md) let a tool take a bounded list of flat
records but kept every tool's output scalar with a `text` field (its
requirement 4): a tool that returns structured data had to render it into
text. Many real tools return structure, such as a count, a status flag or the
rows of a query. So the question is:

> **Can a tool loop accept tool results that carry scalar fields beyond `text`
> and bounded lists of flat records, show them to the model, and keep the
> Phase 4A and 4L guarantees?** Those are: every result is validated against
> the declared output before use, a committed call is not sent again, replay
> dispatches nothing, and no bound the model or a tool can fill strands the
> run. One more requirement is new here: **the model must not be shown result
> data that no call in that turn produced.**

## Construction

The witness program has two tools. `inventory(sku)` returns
`{text, stock: int, lots: list<{lot, qty}>}`, with `MaxItems` 2. `note(memo)`
returns `{text}`. It uses only existing steps:

1. **Scalar results in the row.** The transcript row is one flat record
   shared by every row kind and tool. It gains the scalar result field
   (`stock`) beside the scalar arguments (`sku`, `memo`). The `Await` of each
   tool binds its own result fields. An invalid result (a known disposition,
   or `schema_invalid`) binds typed defaults: `schema.ResultRecord` already
   requires that.
2. **List results in a history.** For each list result `r`, the program
   declares a collection `result_r` whose element is `r`'s element plus
   `turn`. After the result is awaited, `ForEach(r) { Append(result_r, {turn, …}) }`
   copies the list. The model's request includes every result history, as
   Phase 4L's design D2 does for list arguments.
3. **Reset (design R).** At the start of each turn the program sets every
   result variable to its typed default (`stock = 0`, `lots = []`), and the
   list copy sits inside the branch of the tool that returns the list. The
   result list variable is declared as a collection so that it has a type
   before its first `Await` and so the reset can assign an empty list.

The alternative the witnesses attack is the **naive construction**: no
reset, and one list copy after the dispatch chain for whichever tool ran.

## Claims and evidence

All rows are tested implementation properties of the research executor at the
base commit, for the witness program and the stated fixtures. They are not
proofs over all programs, models or hosts. Reproduce them with
`go test -count=1 -v ./research/structuredresults/`.

| # | Claim | Witness |
| --- | --- | --- |
| M1 | Under design R, an `inventory` result (stock 7, two lots) reaches the model's next request: the result row carries `stock` 7 and `text` "2 lots", and `result_lots` holds both lots tagged with turn 0. The run succeeds with 3 model calls and one call of each tool. Replay agrees and dispatches nothing. | `TestStructuredResultReachesModel`: 5 intents, 51 history entries |
| M2 | **Counterexample to the naive construction.** Turn 0 calls `inventory`, turn 1 calls `note`. The `note` result row shows `stock` 7, the turn-1 proposal row shows it too, and the two lots are appended again under turn 1 (4 rows). Nothing is sent twice and the run succeeds, but the model is shown result data that no call in that turn produced. | `TestNaiveConstructionShowsStaleResults` |
| M3 | Under design R, the same script gives every row other than the `inventory` result row `stock` 0, and `result_lots` holds only the two real lots. | `TestResetKeepsResultsToTheirTurn` |
| M4 | An invalid result binds typed defaults. This covers a tool that returns 3 lots against `MaxItems` 2, which the runtime marks `schema_invalid`, and a known `no_such_sku`. Its row's text is the disposition, its `stock` is 0, and no lot is copied. Unlike an invalid proposal, the loop continues, and the tool is not called again for that turn. | `TestInvalidResultsCarryDefaults` |
| M5 | An owner that stops after every committed step (`MaxSteps` 1, a fresh owner each time, 51 owners) reaches the same transcript, `result_lots` and answer as an uninterrupted run. Each tool is called once per turn and the model 3 times. This includes the window between an awaited result and its history appends. | `TestStopAfterEveryStep` |
| M6 | With the result field in the row element, a transcript sized by the Phase 4L rule (11,323 bytes) and a result history sized by the rule (1,543 bytes for 6 rows) take adversarial results without overflow. In these results every string is at its bound in `<`, every int is `MinInt64` and every list is at `MaxItems`. The run ends by the loop's turn rule. | `TestWorstCaseResultsFit` |
| M7 | A result history below the rule (200 bytes) strands the loop exactly as Phase 4L S5 does: the append is a runner error, the run stays `open`, every later `Run` stops at the same append, and the committed call is not sent again. A tool chooses the list contents, so a tool that returns adversarial data can trigger this in a loop whose bounds allow it. | `TestUndersizedResultHistoryStrands` |

## What the attack found

- **Stale result data (M2).** The runtime keeps invalid results honest:
  `ResultRecord` gives every payload field its typed default. The hazard comes
  from how the program is constructed. A transcript row is one record for
  every tool, so its column for one tool's result is read on every row.
  Variables keep their last value across turns. Without a reset, a turn that
  calls a different tool, or a proposal row, repeats the previous call's
  values. A list copy placed after the dispatch chain repeats the previous
  list as if it were new. No effect is duplicated, so Phase 4A safety holds.
  But the evidence shown to the model is wrong: it pairs a call with data the
  call did not return. A loop generator must reset the result variables every
  turn, or build each row from the matching tool's own fields.
- **A default is not a value.** Under design R, `stock` 0 on a `note` row or
  on an invalid `inventory` row means "not produced", which the model cannot
  tell from a real 0 except through the row's `tool` and `text`. M4 shows
  that the text of an invalid row is the disposition. This is a presentation
  limit, not a safety one. The port must document it.
- **Sizing (M6, M7).** A result list is filled by a tool, not the model, but
  the hazard is the same: the bound must follow the rule, and the row
  element's worst case grows with each scalar result field.
- **Cost.** Each result element costs a `ForEach` iteration and an `Append`.
  Committed steps grow with `turns × MaxItems` per list result, as Phase 4L
  noted for arguments. The ToolLoop storage study (another thread, 2026-12-15)
  notes that every model request carries the whole transcript and every
  history. Result histories add to that cost.

## Decision and requirements for ALN-103

Design R is chosen. Requirements for `author.ToolLoop`:

1. A tool's `Output` may contain scalar fields besides `text`, and list
   fields of flat records. `text` stays required.
2. Scalar result fields join the transcript row element. A name shared with
   another tool's result must be declared identically. A result may not share
   a name with an argument, because one column would then hold an argument
   on proposal rows and a result on result rows. Names the loop reserves stay
   reserved. A string result with an enum gets a row column without the enum,
   because its typed default `""` is not one of the enum's values and an
   append of it would be refused. The tool's own output still enforces the
   enum.
3. For each list result `r`, the loop keeps a history `result_r` with element
   `E(r) ∪ {turn}` and `Turns × MaxItems(r)` rows, sized by the rule. The copy
   happens only in the branch of a tool that declares `r`. The model's
   request includes every result history.
4. Every result variable is reset to its typed default at the start of each
   turn.
5. `ToolLoopTranscriptBytes` includes the scalar result fields in the row's
   worst case.
6. The documentation states that a column holding its typed default means "not
   produced by this row's tool", and that an invalid result's row carries the
   disposition as its text.

## Assumptions and limits

- Single trusted host and store, and trusted adapters, as in Phase 4A. A
  tool's result is an adapter observation, validated against the declared
  output before the program reads it.
- The sizing rule is Phase 4L's, derived from `schema/collections.go` at the
  base commit.
- Nested lists and object-valued result fields are out of scope.
- No manuscript claim moves. Like Phase 4L, this applies existing observation,
  result-record, list and iteration semantics. M2 is a construction hazard
  for programs built from those semantics, not a property of the reducer. The
  manuscript does not discuss how a generated program presents results. It is
  recorded here as evidence for the port, not added to the manuscript.
