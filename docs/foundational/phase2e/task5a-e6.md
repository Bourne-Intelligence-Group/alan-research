# Phase 2E Task 5a: E6, the independent admission-log checker

Status: **E6 met on the recorded corpus.** Phase 2E as a whole is still unqualified. Task 5b runs the full ordinary, integration and race suites, the E4 replay of frozen stores and E7, and writes `03-qualification.md`. Tracked as Sprints ALN-24.

- Plan: [01-plan.md](01-plan.md) Task 5.
- Contract: [00-contract.md](00-contract.md) E6.
- Base: `alan-research` `2990b922` plus the Phase 4E commit `a3eefee3`. That commit does not touch `internal/executor`.

## What was built

**[`tools/check_admission_log.py`](tools/check_admission_log.py)**
- Python, standard library only (`sqlite3`, `hashlib`, `json`).
- Shares no code with `internal/executor`.
- Written from [02-format.md](02-format.md) §3 and the [registry](../../format-registry.md)'s Phase 2E assignment, not from the executor's source.
- Python was chosen because its standard library reads SQLite. A Go checker would have needed the cgo driver, against the "standard library only" requirement. That resolves the open question in the ticket's estimate without a ruling.

**What it checks:**
- **Gate.** The version and lineage gate: `(schema_version, lineage)` must be a registry row, and `user_version` must equal `schema_version`.
- **Downgrade (§3.6).** An old format with `admission_*` tables or a `lineage` column is rejected.
- **Profile and seed.** The profile tags are recognised, and the seed recomputes from the namespace and the creation version.
- **Positions.** They run contiguously from 1.
- **Records.**
  - Every `previous` and `chain` value recomputes.
  - Every `ref` is canonical JSON.
  - Every record digest recomputes from the rows it covers, with the field order of §3.4.1.
- **Head.** It matches the last record.
- **Bijection.** Covered rows and records match one to one.
- **Format records.** They explain every promotion, using the registry's lookup table.
- **Origins.** Records are `migrated` or `admitted` according to `migration_boundary`.
- **Anchors.** Counted and reported as unverified.

It does not re-run programs. Part I's recomputation is Replay's job, and E6 is about the digests and the chain.

**Export hook.** [`internal/executor/admission_e6_export_test.go`](../../../internal/executor/admission_e6_export_test.go) adds `replayE6`. Every admission-log test now calls Replay through it. When `ALAN_E6_EXPORT` names a directory, the hook copies each store it replays there, together with Replay's verdict. The hook copies stores and records verdicts only; it computes nothing.

## Results

Run at `a3eefee3` plus this change, on 2026-12-11.

```sh
ALAN_E6_EXPORT=/tmp/e6 go test -count=1 -tags integration -run Admission ./internal/executor
go build -o /tmp/alanbin ./cmd/alan
python3 -I docs/foundational/phase2e/tools/check_admission_log.py --compare /tmp/e6
python3 -I docs/foundational/phase2e/tools/check_admission_log.py --mutate --replay /tmp/alanbin /tmp/e6
```

| Check | Result |
|---|---|
| Stores exported by the E1–E5 tests | 115 |
| Old formats with no log (out of scope; the E1 legacy and E4 witnesses) | 15 |
| Compared | 100: Replay accepted 72 and rejected 28 |
| **Disagreements (accept versus reject, or log length and migration boundary on accepted stores)** | **0** |
| Mutation sweep over the 72 accepted stores: logged cells changed one at a time | 1,818, all rejected by the checker **and** by Replay |
| §3.3 cells (excluded from the digests) changed | 279, all accepted by the checker |
| Changes that SQLite's own constraints refuse | 152, not counted |

**Mutable cells in Replay.** Changing a §3.3 cell is caught by Replay's derived checks, except for the authority counter:

| Column | Accepted by Replay |
|---|---|
| `runs.projection` | 0 of 84 |
| `runs.sequence` | 0 of 84 |
| `observations.consumed_sequence` | 0 of 27 |
| `runs.epoch` | 84 of 84 |

This is what §3.3 states: `runs.epoch` is an authority counter outside Part I, and it is not claimed.

**Reasons agree as well as verdicts.** Each of the 28 rejections names the same record or row in both checkers. There is one exception, the store whose `schema_version` is set to 105 with no `format` record:
- Replay reports that the version is not explained by a `format` record.
- The checker reports that the seed does not recompute.

Both reject it. The reason differs because the checker derives the creation version from the current version when there are no `format` records.

## What re-deriving the format pinned

These readings of 02-format were not explicit. They agree with the executor on every fixture:
- **Nested profile rows** (`composition_profile`, `reconciliation_profile`) include every column in table order, including `singleton`.
- **Nested `run_origins` and `composition_members` rows** omit the `subject` and `generation` key columns. Only the columns listed in the §3.4.1 table are encoded.
- **Creation version and lineage.** The `store` record binds the first `format` record's old version, or the current version when there is none. The lineage bound is the unpromoted marker of that version's line.
- **Migrated stores.** For a migrated store, that "creation" version is the digest number written by the migration (for example 104 for a migrated 18). It is not the legacy number. This is how "binds its version at migration time" (§5) is realised. The seed uses the same version.
- **`ref` canonical JSON** is Go's `encoding/json` output, including its HTML-safe escapes.

## CI

`scripts/ci/check.py pr` now runs `admission_e6()`: the export, `--compare`, and `--mutate --replay`. A disagreement or a surprise fails the PR job. It adds about 25 seconds locally.

## Limits

- **One author.** The checker and the executor were both written by Claude, from the same frozen document. They do not share code or the encoder, but they do share the document's ambiguities. The pinned readings above are the places where an error would be shared.
- **Bounded corpus.** The corpus is the stores the existing E1–E5 tests produce, not a sample of real deployments. E6 says nothing about formats outside 100–109.
- **Mutations are local.** The sweep changes one cell at a time. Coordinated rewrites of a row and its log record are the (W_d) boundary. E3 witnesses those, and by design neither checker detects them.
- **Not qualification.** The race suite, the full suites, the E4 replay of frozen evidence stores and E7 are Task 5b.
