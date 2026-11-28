#!/usr/bin/env bash
# Cross-open witness for format numbers 17-20 (docs/format-registry.md, Collisions).
# Exports both repos at pinned commits into a temp dir, generates 17-20 stores with
# each, then opens each repo's stores with the other (Replay, Inspect, Open, each on
# a fresh copy). Rejection sites are located by tagging ErrVersion returns and the
# composition_profile query errors with their file:line in the exported copies only.
# Usage: run.sh <research-repo> <research-rev> <alan-repo> <alan-rev>
set -euo pipefail
R=$1 RREV=$2 A=$3 AREV=$4
HERE=$(cd "$(dirname "$0")" && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/research" "$T/alan" "$T/stores"
git -C "$R" archive "$RREV" | tar -x -C "$T/research"
git -C "$A" archive "$AREV" | tar -x -C "$T/alan"
for r in research alan; do
  d="$T/$r/internal/executor"
  cp "$HERE/read_test.go.in" "$d/xopen_read_test.go"
  cp "$HERE/${r}_gen_test.go.in" "$d/xopen_gen_test.go"
  for f in $(grep -l ErrVersion "$d"/*.go | grep -v _test.go); do
    perl -pi -e 's/(return\b[^\n]*?)\bErrVersion\b/$1xverr()/g unless /var ErrVersion|ErrVersion *=/' "$f"
  done
  perl -pi -e 's/return invocationProtocolVersion\(version\), err$/return invocationProtocolVersion(version), xwrap(err)/' "$d/composition_reservation.go" 2>/dev/null || true
  perl -0pi -e 's/(FROM composition_profile WHERE singleton=1"\)\.Scan\([^\n]*\n\s*return [^\n]*?)\berr\n/$1xwrap(err)\n/g' "$d"/*.go
  cp "$HERE/xverr.go.in" "$d/xverr.go"   # after tagging, so xverr is not rewritten
done
gen() { (cd "$T/$1" && XOPEN_OUT="$T/stores" go test -tags integration -count=1 -run "^$2\$" ./internal/executor >/dev/null); }
gen research TestXOpenGenerateResearch
gen alan TestXOpenGenerateAlan
for f in "$T"/stores/alan-*.sqlite; do sqlite3 "$f" 'pragma wal_checkpoint(TRUNCATE);' >/dev/null; rm -f "$f-wal" "$f-shm"; done
read() { (cd "$T/$1" && XOPEN_IN="$T/stores" XOPEN_GLOB="$2" go test -tags integration -count=1 -v -run '^TestXOpenRead$' ./internal/executor) \
  | grep -E "Replay:|Inspect:|Open:|FAIL|fatal|panic" | sed 's/^ *xopen_read_test.go:[0-9]*: //'; }
echo "research=$(git -C "$R" rev-parse --short "$RREV") alan=$(git -C "$A" rev-parse --short "$AREV")"
echo "## control: alan reads alan";         read alan 'alan-*.sqlite'
echo "## control: research reads research"; read research 'research-*.sqlite'
echo "## alan reads research";              read alan 'research-*.sqlite'
echo "## research reads alan";              read research 'alan-*.sqlite'
