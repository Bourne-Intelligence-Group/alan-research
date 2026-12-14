# Phase 4L: list arguments in a model-proposed tool loop

Status: specification with executable witnesses on the research executor
(Sprints ALN-96, base `alan-research` `527e8bda`, `alan` `549828d`). Nothing
here changes the executor, a store format, a public API or runtime semantics.
The witness program is `research/structuredtools/structuredtools_test.go`
(`agent`). The runtime port is ALN-98, and the bug found on the way is ALN-97.

## Question

[Phase 4A](../phase4a/00-contract.md) lets a model propose the next tool call
and lets the retained program decide. Every argument it allows is a scalar. Many
real tools take a list: the lines of an order, the rows to write or the files to
read. So the question is:

> **Can a tool loop accept a tool argument that is a bounded list of flat
> records and keep Phase 4A's guarantees?** Those guarantees are: every proposal
> is validated before use, only a declared tool is requested, a committed
> proposal is not asked again, the list reaches the tool exactly once and in
> order, and replay dispatches nothing. A second question follows from it:
> **can the model see the list arguments it proposed earlier,** given that a
> transcript row may not contain a list?

## Construction

The schema already allows what the loop needs. A record field may be a `list`
whose element is a closed record of scalars, with a `MaxItems` and a byte bound.
Lists cannot nest. An effect's input and output records may contain such a
field. An `Await` binds a list field to a variable, a `Request` passes a list
variable as a list input, and `ForEach` iterates over a list variable. The
construction uses only these existing steps.

1. **Proposal.** The model's output record gains the list argument as an
   ordinary field (`items: list<{sku, qty}>`, `MaxItems` 3) beside `tool` and
   `text`. The adapter validates the whole record against the output schema, the
   list's item and byte bounds included, before the observation becomes valid.
2. **Dispatch.** The matching branch requests the tool with `items: Var("items")`.
   The tool receives exactly the retained value.
3. **History (design D2).** A transcript row is a flat record, so it cannot hold
   the list. For each list argument, the program declares a second collection,
   `arg_items`, whose element is the list's element plus `turn`. After the
   proposal row it runs `ForEach(items) { Append(arg_items, {turn, sku, qty}) }`.
   The model's next request receives `arg_items` beside the transcript.
   Design D1 is the alternative: omit list arguments from the model's context
   and rely on the tool's result text. The store still retains the arguments in
   the observation and the intent, so only the model's view differs.

## Claims and evidence

All rows are tested implementation properties of the research executor at the
base commit, for the witness program and the stated fixtures. They are not
proofs over all programs, models or hosts. Reproduce them with
`go test -count=1 -v ./research/structuredtools/`.

| # | Claim | Witness |
| --- | --- | --- |
| S1 | Two orders, with lists of 2 rows and 1 row, reach the tool equal to the proposed lists, in order. The run succeeds. Replay agrees and dispatches nothing. | `TestListArgumentReachesToolAndModel`: 5 intents, 49 history entries |
| S2 | Under D2, the third model request receives all 3 earlier elements, tagged with turns 0, 0 and 1. Under D1 it receives none. D2 costs 16 more history entries than D1 for these 3 elements (49 against 33). | same; `TestWithoutHistoryTheModelLosesItsArguments` |
| S3 | A proposal with 4 elements against `MaxItems` 3 is an invalid observation (`schema_invalid`). The run fails with the model request as its only intent. | `TestOverlongListIsInvalidObservation` |
| S4 | The owner stops after the proposal, its history rows and the tool intent have committed, but before dispatch. A fresh owner then sends the committed list once, equal to the proposal, and never asks the model again for that turn. | `TestCommittedListSurvivesRestart`: model 3, order 2 |
| S5 | When the history's byte bound is too small (600 bytes for 9 possible rows), an append that exceeds it is a **runner error, not a program failure**. The run stays `open` at the append, and every later `Run` stops there with the same error. The first order, already committed, is not sent again. The loop can never finish. | `TestUndersizedHistoryOverflows` |
| S6 | With the history bound set by the sizing rule below (2,746 bytes), adversarial proposals that fill the history fit and do not overflow: every list at `MaxItems`, every string at its bound in a character JSON escapes to 6 bytes, every int at `MinInt64`. The run ends by the loop's turn rule. | `TestWorstCaseBoundCannotOverflow` |
| S7 | The hazard in S5 is not specific to lists. A Phase 4A transcript whose bound (4,000 bytes) is below its worst case (11,893 bytes) is stranded in the same way when the model writes escaped text. | `TestUndersizedTranscriptStrandsTheLoop` |

## What the attack found

- **An append past a list's byte bound strands the run (S5, S7).** The reducer
  does not treat the overflow as a program failure, so the run cannot fail and
  cannot continue. Safety holds: nothing is sent twice and nothing is invented.
  Liveness does not. Because the model chooses the text and the list elements,
  **an untrusted model can trigger this deliberately** in any loop whose bounds
  allow it. This applies to the runtime's existing `author.ToolLoop` as well. In
  `alan` at `549828d`, a loop with `TranscriptBytes` 1,500, `TextBytes` 512 and a
  tool returning 500 bytes stays `open` with `append: list byte bound` on every
  run. That is ALN-97.
- **The byte bound counts the internal encoding, not the text.** The list check
  marshals each row as a JSON object of `schema.Value` records
  (`{"Kind":…,"Number":…,"Text":…,"Flag":…,"List":…}`), with Go's HTML-safe
  escaping. One byte of `<`, `>` or `&` costs 6, and a 16-byte string field
  costs far more than 16. A bound sized from the visible text is therefore
  unsound. An `items` bound of `3 × 64` bytes refused a 2-row list of short
  strings outright.
- **Sizing rule.** For a list with at most `n` rows of element `E`, a byte bound
  of `2 + n · w(E) + (n − 1)` cannot overflow. Here `w(E)` is the encoded length of
  one row of `E` with every string at `MaxBytes` copies of `<`, every int at
  `MinInt64` and every bool `false`, 2 counts the brackets and `n − 1` the
  separators the check charges. (The first draft of this rule left out the
  brackets; S6 still passed because real rows are shorter than `w(E)`. alan's
  `schema.WorstListBytes` tests the rule exactly, with rows that reach `w(E)`,
  and one byte less overflows.) The rule follows from the check's own accounting: each row's encoded
  length is at most `w(E)`, because escaping expands one byte to at most 6 bytes
  and `<` reaches that maximum. S6 exercises it at the bound. It is an upper
  bound: S6 used about 2,575 of 2,746 bytes, because real turns are shorter than
  `MinInt64`.
- **The history is not free (S2).** Each element costs a `ForEach` iteration and
  an `Append`, so committed steps grow with `turns × MaxItems`. Runner step
  budgets must allow for that. The cost is bounded by the declaration.
- **The list fence is byte-exact.** Phase 4E's run fence compares the whole
  payload, so a reordered list is a different call. This follows from the list
  value's equality, which compares rows in order. It is not tested separately
  here.

## Decision and requirements for ALN-97 and ALN-98

D2 is chosen. Without it, the model cannot tell what it already ordered except
from the tool's result text, and D1 gives up that context for no saving in
safety. Requirements:

1. **ALN-97 (all tool loops).** `author.ToolLoop` must refuse, at construction,
   a transcript bound below the sizing rule for `2 × Turns` rows, and report the
   required value. A zero bound selects the required value.
2. **ALN-98.** A tool's `Input` may contain list fields of flat records. Two
   tools that share a list argument name must declare it identically, as
   scalars already must. The proposal record carries each list field. The tool
   receives it unchanged. For each list argument `a`, the loop keeps a history
   `arg_a` with element `E(a) ∪ {turn}` and `Turns × MaxItems(a)` rows, sized by
   the rule. The model's request includes every history.
3. The model adapters must send each list field of the output as a JSON-schema
   array of closed objects. The runtime validates the reply against the
   declared bounds, whatever the provider enforces. An over-long list is
   `schema_invalid`, and the loop fails that run (S3).
4. Tool outputs stay scalar with a `text` field. The model sees results as text.
   A tool that returns structured data must render it into `text`.

## Assumptions and limits

- Single trusted host and store, and trusted adapters, as in Phase 4A.
- The sizing rule is derived from the list check in `schema/collections.go` at
  the base commit. A change to that encoding must re-derive it.
- Lists of lists and list outputs from tools are out of scope.
- No manuscript claim moves. Like Phase 4A, this applies existing observation,
  intent, list and iteration semantics. S5 and S7 are a liveness limit of
  bounded collections that the manuscript's resource discussion does not state.
  It is recorded here as an open item for the manuscript goal (G4), not
  silently added.
