# SQLite binding qualification, November 24, 2026

The research executor recovered crashed stores across go-sqlite3 v1.14.52
and v1.14.53 in both directions. The candidate also read five archived
stores. Two research exporters rejected the candidate checkout because its
root module files differ from their authenticated predecessor sources.
The research root and all 13 active `examples/*/consumer` modules therefore
retain v1.14.52.

The runs used macOS 27.3/arm64, Go 1.27.4, CGO and Apple clang 21.0.0.
Both binaries used the executor from
`19b6d2f575ded6f24a5f846089a94a850cf86e42` and the crash test in this checkout.

| Binding | Bundled SQLite | SQLite source ID hash |
| --- | --- | --- |
| v1.14.52 | 3.53.4 | `bf7c7f30031888f4e796e429ab3978879485813aaca6f641c7b33e4e09459bcc` |
| v1.14.53 | 3.54.1 | `555e07ef33f69a0957d24d8e555b702464a131d6f1607f4c3c1e4551e8e6ca76` |

## Crash recovery

The writer created a store, authorized one raw non-idempotent intent, recorded
its first receipt (total 5), closed the store and reopened it. It then offered a
different valid receipt (total 10). Each child received SIGKILL at one of two
points. The recovering process used the other binding. It hashed the database
and nonempty WAL before replay and after each of replay and inspection. Both
files retained their bytes at each read. SQLite's shared-memory index is outside
this byte comparison. [Crash test](../internal/executor/receipt_conflict_crash_test.go)

| Writer's cut | Formats observed after the kill | Conflict evidence on replay |
| --- | --- | --- |
| Inside the SQLite commit hook | 3, 4, 5, 17, 18 | Zero additional receipts |
| After the recorder returned the conflict | 6, 7, 8, 19, 20 respectively | One conflict row for the original intent |

Under each cut, the reader then opened the store for execution, settled the
first receipt once, and completed the client with total 5. Replay after
settlement returned the same conflict evidence. All ten cases passed from .52
to .53 and from .53 to .52, in ordinary and race-instrumented builds (40
writer kills). The reverse direction used the current ALAN schema reader
compiled with the older binding.

Run the shell blocks from the repository root in the same shell. Build the
v1.14.52 binary with the checked-in module and the v1.14.53 binary with a
scratch module file. Check each binary's linked dependency before running it.

```sh
set -eu
export CGO_ENABLED=1 GOWORK=off GOTOOLCHAIN=local
export GOFLAGS='-mod=readonly -buildvcs=false'
q=$(mktemp -d)
base=19b6d2f575ded6f24a5f846089a94a850cf86e42
binding=github.com/mattn/go-sqlite3
cp go.mod "$q/candidate.mod"
cp go.sum "$q/candidate.sum"
go mod edit -modfile "$q/candidate.mod" -require "$binding@v1.14.53"
go mod tidy -modfile "$q/candidate.mod"
require_binding() {
  linked=$(go version -m "$1" | awk -v m="$binding" '$1 == "dep" && $2 == m {print $3}')
  test "$linked" = "$2"
}
for mode in ordinary race; do
  set --
  if [ "$mode" = race ]; then set -- -race; fi
  go test "$@" -tags integration -c \
    -o "$q/previous.test" ./internal/executor
  go test "$@" -modfile "$q/candidate.mod" -tags integration -c \
    -o "$q/candidate.test" ./internal/executor
  require_binding "$q/previous.test" v1.14.52
  require_binding "$q/candidate.test" v1.14.53
  ALAN_CONFLICT_CRASH_WRITER="$q/previous.test" "$q/candidate.test" \
    -test.v -test.run='^TestReceiptConflictCrash$'
  ALAN_CONFLICT_CRASH_WRITER="$q/candidate.test" "$q/previous.test" \
    -test.v -test.run='^TestReceiptConflictCrash$'
done
```

## Retained programs and historical formats

Inspection and replay from the two CLI builds agreed on every retained field
in copies of five archived databases. Each report identified its own SQLite
version and source ID. Each copied database retained its input bytes. The
fixtures were the three Phase 1F stores in
[`TestHistoricalReplayAndArtifactEncodingCompatibility`](../runtime/runtime_test.go)
and the two Phase 2A recorded-cut snapshots in
[`TestPhase2BExactPriorStores`](../internal/durabletest/phase2b_compatibility_test.go).
The .53 runtime also consumed both stored Phase 2A results after reopen and
retained the original keys and attempt IDs.

The following comparison uses the same module files as the crash test. It
copies every input to scratch storage, checks the engine identities at their
command-specific paths and compares the remaining fields.

```sh
set -eu
go build -o "$q/alan52" ./cmd/alan
go build -modfile "$q/candidate.mod" -o "$q/alan53" ./cmd/alan
require_binding "$q/alan52" v1.14.52
require_binding "$q/alan53" v1.14.53
phase=docs/foundational
for src in "$phase/phase1f/evidence/live-phase1e/store.sqlite" \
  "$phase/phase1f/evidence/live-development-v2/dev-01-baseline/store.sqlite" \
  "$phase/phase1f/evidence/live-development-v2/dev-01-investigation/store.sqlite" \
  "$phase/phase2a/evidence/process-normal/TestPhase2KnownEvidenceCrashCuts_idempotent_recorded-cut-local.sqlite.gz" \
  "$phase/phase2a/evidence/process-normal/TestPhase2KnownEvidenceCrashCuts_adapter_recorded-cut-local.sqlite.gz"
do
  case "$src" in
    *.gz) gzip -dc "$src" > "$q/input" ;;
    *) cp "$src" "$q/input" ;;
  esac
  dir=$(mktemp -d "$q/archive.XXXXXX")
  cp "$q/input" "$dir/store.sqlite"
  for action in inspect replay; do
    parent='[]'
    if [ "$action" = inspect ]; then parent='["Settings"]'; fi
    for v in 52 53; do
      case "$v" in
        52) engine=3.53.4
            source='2026-07-24 19:02:57 bf7c7f30031888f4e796e429ab3978879485813aaca6f641c7b33e4e09459bcc' ;;
        53) engine=3.54.1
            source='2026-10-16 14:45:20 555e07ef33f69a0957d24d8e555b702464a131d6f1607f4c3c1e4551e8e6ca76' ;;
      esac
      "$q/alan$v" "$action" --db "$dir/store.sqlite" > "$dir/raw$v"
      jq -eS --argjson p "$parent" --arg engine "$engine" --arg source "$source" '
        select(getpath($p + ["SQLiteVersion"]) == $engine and
               getpath($p + ["SQLiteSourceID"]) == $source)
        | delpaths([$p + ["SQLiteVersion"], $p + ["SQLiteSourceID"]])
      ' "$dir/raw$v" > "$dir/report$v"
    done
    cmp "$dir/report52" "$dir/report53"
  done
  cmp "$q/input" "$dir/store.sqlite"
done
```

The candidate passed the schema-1 and schema-2 rejection controls, the
read-only connection and missing-store control, and the existing
non-idempotent unknown-outcome test with its independent endpoint contact
counter. These commands exercise the specified application formats and cuts
on one host. Historical binaries, other application profiles, real power loss
and native SQLite C vulnerability analysis remain outside this qualification.
The manuscript's single-host WAL/FULL assumptions and conditional recovery
results in §§5–6 apply on the same terms. The frozen source and provenance
manifests continue to identify their original binding.

```sh
go test -modfile "$q/candidate.mod" -count=1 -tags integration -timeout=5m \
  -run '^(TestPhase2BExactPriorStores|TestHistoricalReplayAndArtifactEncodingCompatibility|TestSchemaV2RejectedBeforeEpochRenewal|TestStoreRejectsVersionOneBeforeActivation|TestReadOnlyReplaySettingsAndNoProvisioning|TestNonIdempotentUnknownNeverAutomaticallyRepeats)$' \
  ./internal/durabletest ./runtime ./internal/executor
```

## Frozen-source exports

Phase 3C.4 authenticates all 27 predecessor source records against files
in the working root. Phase 3C.5 does the same for 40 records. Both rosters
include the root `go.mod` and `go.sum`. The v1.14.53 checkout changed exactly
those two files in each roster. Each exporter exited 1 with empty stdout and
`input: predecessor source mismatch: go.mod`. The exporters are pure Go
models. The rejected input was the source manifest. [Phase 3C.4 contract](foundational/phase3c4/00-contract.md#immutable-predecessor-input-and-new-implementation) · [Phase 3C.5 contract](foundational/phase3c5/00-contract.md#frozen-input-fixtures-and-comparisons)

| Root file | Frozen SHA-256 (v1.14.52) | Candidate SHA-256 (v1.14.53) |
| --- | --- | --- |
| `go.mod` | `c8f0dc6ba18888769a104aa2f808cf720a3fdaff7ccaf36ed78b4dfd200646e2` | `89d4b2df921497ef5bd24f3a1df54225b968d806631fae55574ec25f9112c457` |
| `go.sum` | `9eb975c181ebee792e06f732fc13ef81acad0779d94731f75133ad2bba52c5ca` | `f08bce78f48fa305e0359a410379bc9b5cf2743861cc9f7f3c724fcaddab70ac` |

The v1.14.52 control passed both packages and both normal export commands.
The Phase 3C.4 export matched all 8,271,854 archived bytes (SHA-256
`b40f1d5ac0aea0f43999502ea318cb128f545eb8fb1fd129451915a5aa84bf1f`).
The Phase 3C.5 export matched all 14,097,260 bytes (SHA-256
`ab3cbdfda577a3ae804eb76a94a8c7ac665cf00c69f992ad6804b6e0d0e27b8a`).

```sh
set -eu
test "$(go list -m -f '{{.Version}}' "$binding")" = v1.14.52
go test -count=1 -timeout=5m ./research/residualinterfaces ./research/residualantichains
for pkg in residualinterfaces residualantichains; do
  case "$pkg" in
    residualinterfaces) frozen=phase3c4/evidence/task1/export.json.gz ;;
    residualantichains) frozen=phase3c5/evidence/task1/capture-4/export.json.gz ;;
  esac
  gzip -dc "docs/foundational/$frozen" > "$q/frozen.json"
  go run "./research/$pkg/cmd/export" > "$q/current.json"
  cmp "$q/frozen.json" "$q/current.json"
done
```

To reproduce the candidate root, use a disposable local checkout. Both
exporters read the physical module files in their working tree, even when
Go builds the executable with an alternate module file.

```sh
set -eu
git clone --quiet --local --no-hardlinks --no-checkout . "$q/source"
git -C "$q/source" checkout --quiet --detach "$base"
cp internal/executor/receipt_conflict_crash_test.go "$q/source/internal/executor/"
for module in "$q/source" "$q/source"/examples/*/consumer; do
  (
    cd "$module"
    sed 's/go-sqlite3 v1\.14\.52/go-sqlite3 v1.14.53/' go.mod > "$q/next.mod"
    mv "$q/next.mod" go.mod
    cp "$q/candidate.sum" go.sum
    go mod tidy -diff
    go mod verify
    test "$(go list -m -f '{{.Version}}' "$binding")" = v1.14.53
  )
done
cmp "$q/candidate.mod" "$q/source/go.mod"
cmp "$q/candidate.sum" "$q/source/go.sum"
printf '%s\n' 'input: predecessor source mismatch: go.mod' 'exit status 1' > "$q/rejection"
for pkg in residualinterfaces residualantichains; do
  if (cd "$q/source" && go run "./research/$pkg/cmd/export") > "$q/output" 2> "$q/error"; then
    exit 1
  else
    test "$?" -eq 1
  fi
  test ! -s "$q/output"
  cmp "$q/rejection" "$q/error"
done
```

## Module and repository checks

All 14 active modules in the candidate checkout passed `go mod tidy -diff`
and `go mod verify` and selected v1.14.53. The retained checkout selects
v1.14.52 in all 14 and passed both module checks. Its normal
`python3 scripts/ci/check.py pr` and `python3 scripts/ci/check.py regression`
also passed, including the ordinary and race crash tests. The archived
module manifests identify their original dependencies.
Global Staticcheck v0.8.2 emitted the same diagnostic records for the old and
new pins, 13 ordinary and 31 integration. The scoped Staticcheck job passed.
govulncheck v1.9.0 reported zero findings for the ordinary and
integration-tagged research root and the 13 ordinary consumer modules
(Go vulnerability database modified 2026-11-23 at 20:05:14 UTC).

The candidate's local `python3 scripts/ci/check.py pr`, `regression` and `adaptive`
suites passed, including the designated nested adaptive consumer race case.
`go test -count=1 -tags integration -race -timeout=20m ./internal/executor ./runtime`
passed both complete packages. Outside the two CI consumer modules, each of
the other eleven passed `go test -count=1 -tags integration -timeout=10m ./...`
from its own module directory.

In `python3 scripts/ci/check.py worktree`, the candidate passed module
verification, vet and the ordinary tests (24.991 seconds). Its first race
run exceeded the 240-second package watchdog during
`TestRetainedCollectionContract/nested=true/n=8` while other suites ran.
After those suites finished, the same
`go test -count=1 -timeout=240s -race -v ./...` command from
`examples/worktree/consumer` passed in 102.296 seconds.

From the candidate root, `go test -count=1 -timeout=60m -p=3 ./...`
completed with exit 1. Of 80 packages, 62 passed, 16 had no test files and
two failed. Three tests in `research/residualinterfaces` and two in
`research/residualantichains` rejected the root module file as above.
All 13 ordinary `examples/adaptive` tests completed in 3,564.979 seconds.

An explicit inventory of the candidate's optional ordinary tests recorded
54 skip events across 38 top-level tests. Three were example artifact
exports, 34 were delegation-correspondence corpus or full progress-query
tests (including its two command packages), and one was the opt-in
residual-antichain false-hypothesis diagnostic.

The full root integration and integration-race campaigns, the full adaptive
consumer race profile, historical application binaries, optional phase
artifact campaigns and external corpora remain outside this qualification.
