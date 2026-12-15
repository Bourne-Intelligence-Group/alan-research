# CI and releases

GitHub Actions validates pull requests into `main`, each landed commit, and a
manually selected semantic version release. The workflows use Ubuntu 24.04,
CGO, Go 1.27.5, Staticcheck v0.8.2 and govulncheck v1.9.0. Actions are pinned to
commit SHAs. Go's module and build caches are reused. Every test invocation uses
`-count=1`. Ordinary CI uses controlled fixtures and local processes.

## Automatic checks

| Check | Scope | Job watchdog |
| --- | --- | --- |
| PR checks | Active-source formatting, release-script tests, root module verification/build/vet in ordinary and integration modes, scoped Staticcheck in both modes, smoke packages and three runtime integration tests | 15 minutes |
| Main (pr) | Same checks on the landed SHA | 15 minutes |
| Main (regression) | Seven runtime tests, conflict-receipt crash recovery, and two CLI crash-boundary tests, each normally and with race instrumentation | 30 minutes |
| Main (worktree) | Separate worktree consumer module verification, vet, ordinary and race tests | 15 minutes |
| Main (adaptive) | Separate adaptive consumer module verification, vet, ordinary tests, and one nested/capacity-two/paired race fixture | 30 minutes |
| Main (security) | govulncheck for the ordinary and integration root module and the two consumer modules | 20 minutes |
| Main (lint-report) | Repository-wide ordinary and integration Staticcheck diagnostics | 20 minutes |
| License check (PR and main) | go-licenses allow-list, MPL-2.0 review flag, stdlib-only Python guard | 15 minutes |
| Secret scan (PR and main) | gitleaks over the commits the change adds | 15 minutes |
| Manuscript PDF (PR) | Ubuntu 24.04 TeX Live 2023 build of `paper/alan-dissertation.tex`; fails on a LaTeX error, an undefined reference or citation, or a committed PDF whose text differs from the fresh build | 15 minutes |

`scripts/ci/check.py` contains the exact package lists, named tests, and per-test
watchdogs. The smoke packages are `schema`, `effects`, `compose`, `author`,
`research/twoagent`, `research/toolchoice`, `research/unknowncontinuation`, `research/dynamicspawn`, `research/supervisedwait`, `research/twostore`, `research/peerfence`, `research/crosshost`, `research/settlement`, `research/templatesynthesis`, `research/structuredtools` and `research/structuredresults`. Named selectors are checked for missing tests before running. The PR scope also runs the Phase 2E E6 check: the admission-log tests export their stores, and the independent checker (`docs/foundational/phase2e/tools/check_admission_log.py`) must agree with Replay on each and reject every change to a logged cell ([task5a-e6.md](foundational/phase2e/task5a-e6.md)). It also enforces the Phase 2E legacy option: `Provision.LegacyFormat` may appear only in tests, frozen evidence under `docs/`, its declaration and use in `Create`, and `Create`'s refusal to combine it with `UnknownRelease` (all in `internal/executor/store.go`) ([02-format.md](foundational/phase2e/02-format.md) §8). `python3 -m unittest scripts/ci/test_check.py` tests that guard. It also runs `scripts/ci/manuscript_parity.py`, which fails when the LaTeX manuscript's numbered results or Section 7 counterexamples stop matching the Markdown's numbering, when the LaTeX cites a key `paper/references.bib` lacks, when a BibTeX entry is never cited (a work the Markdown lists before the LaTeX ports its passage is kept with `\nocite`), or when the Markdown's References list and the BibTeX entries name different works. `python3 scripts/ci/manuscript_parity.py --prose-report` lists Markdown paragraphs without a close LaTeX counterpart; it is a word-overlap heuristic for finding condensed prose and never fails.

To rebuild the PDF after editing the LaTeX or the bibliography, run `python3 scripts/ci/paper_build.py build` (Ubuntu 24.04 packages `texlive-xetex texlive-latex-extra texlive-fonts-recommended poppler-utils`). It fixes `SOURCE_DATE_EPOCH`, so the same packages produce a byte-identical PDF. The Manuscript PDF job runs `paper_build.py check`.
The regression scope covers selected crash/replay/unknown-outcome behavior.
These bounded checks provide regression evidence for their selected inputs.

Root `./...` excludes nested modules. Automatic consumer coverage includes the
worktree and adaptive modules documented in the root README. Other consumer
modules and independent Python phase auditors remain in their phase runbooks.
Formatting excludes frozen Go evidence under `docs/`.

Staticcheck is blocking in `schema`, `effects`, `compose`,
`research/twoagent`, `research/toolchoice`, `research/unknowncontinuation`, `research/dynamicspawn`, `research/supervisedwait`, `research/twostore`, `research/peerfence`, `research/crosshost`, `research/settlement`, `research/templatesynthesis`, `research/structuredtools` and `research/structuredresults`, in ordinary and integration modes. `author` remains in
the smoke tests and the complete advisory lint reports. Its ordinary
build currently reports the inherited unused `raceChildren` constant.
Prior qualification recorded
13 ordinary and 31 integration diagnostics globally at its recorded source.
The current complete reports are advisory, and their counts can differ.
Tool execution, loading, and compilation failures still fail the report job.
Each report is retained as JSON Lines and its diagnostic count appears in the
job summary. govulncheck findings and execution failures fail the security job.
govulncheck uses the current Go vulnerability database. Its Go analysis scope
does not establish coverage of vulnerabilities in bundled SQLite C code.

PR runs are cancelled when superseded. Every landed SHA gets its own Main
validation. Logs are retained for 14 days on PRs and 30 days on main.
Watchdogs indicate failure if exceeded. They are initial limits to calibrate
against hosted-runner results.

## Supply-chain checks

These were added in December 2026 (Zoho Sprints ALN-37 to ALN-40), with the
same policy as the `alan` repository.

**Licenses.** go-licenses v2.0.1 checks the root module in ordinary and
integration modes. MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0 and ISC pass.
MPL-2.0 passes but `scripts/ci/license_review.py` turns it into a CI warning
and a review line in the job summary, for a maintainer to look at before the
next release. Any other license, or one go-licenses cannot identify, fails.
Python here is tooling and must use only the standard library outside
`docs/foundational/` (`scripts/ci/check_python_imports.py`), so pip-licenses
has nothing to inspect until a Python dependency is declared.

**Secrets.** gitleaks v8.30.1 with its default rules scans the commits a PR
or push adds, after proving it catches a GitHub token generated at run time.
The full-history scan on 2026-12-09 (123 commits) found 523 matches, all rule
`generic-api-key` and none a credential: 251 SHA-256 digests in evidence
manifests, 271 named barrier tokens in qualification evidence (`Test...`,
`fault-...`, `phase2c-...`), and one prose match in `research/twoagent/README.md`.
`.gitleaks.toml` allows only those two value shapes, and `.gitleaksignore`
holds the prose fingerprint. Add to either only after checking a finding by
hand.

**Dependency updates.** Dependabot opens at most one grouped PR a week for Go
modules (root and `examples/*/consumer`) and one for GitHub Actions.

## Full qualification

In Actions, select **Main validation → Run workflow**. Leave `qualification`
as `none` for the automatic scopes, or explicitly choose `ordinary` or
`integration` to add the corresponding full root suite. Every package except
`examples/adaptive` runs with the README's `-timeout=60m` per-package watchdog.
`examples/adaptive` then runs on its own with `-timeout=180m`: on GitHub's
ubuntu-24.04 runners it alone passes 60 minutes (run 48810954925 timed out
inside `TestAdaptiveWorstCaseBytes` with no slowdown against earlier commits,
ALN-59). The job watchdog is 270 minutes. `scripts/ci/check.py` keeps the
list in `SLOW_PACKAGES` and fails if a listed package disappears. The suites
use a full working tree containing the frozen evidence.

Choose `adaptive-race` to run the complete adaptive consumer race profile with
its documented 60-minute per-package watchdog. Automatic CI runs all ordinary
adaptive consumer cases and the existing race subtest
`TestAdaptivePublicConsumerDirectNested/nested=true/capacity=2/paired=true`.
CI verifies that this exact subtest passed, so a renamed/missing case fails.
The complete local race profile's CLI cases alone took 654 seconds during CI
setup, which motivated keeping the full profile opt-in.

The complete integration race campaign retains its existing README command
and 600-minute per-package watchdog. Run that campaign in a suitable local
environment when needed. Automatic Main validation runs the bounded race
scope listed above. Main validation triggered manually can target a branch
for diagnosis. Release eligibility requires a successful **push-to-main** run.

For a local smoke run, install the pinned Staticcheck version, then run

```sh
CGO_ENABLED=1 GOTOOLCHAIN=local GOWORK=off \
  GOFLAGS='-mod=readonly -buildvcs=false' python3 scripts/ci/check.py pr
```

The other automatic scopes have the same command with `pr` replaced by
`regression`, `worktree`, `adaptive`, `security`, or `lint-report`.

## Publish a version

After Main validation succeeds, select **Release → Run workflow**, choose
`main`, and enter a version such as `v0.1.0` or `v0.2.0-rc.1`. The dispatch's
full SHA is fixed even if another commit subsequently lands on `main`.
The optional `commit` input accepts a full SHA from an earlier successful
push-to-main validation. Leave it empty to release the dispatch commit.

The release script requires the latest post-merge validation for that exact SHA
to be complete and successful. It creates a tag for that commit and publishes
a GitHub Release with generated notes, the full research SHA, and the validating
run and attempt. Prerelease versions are marked as prereleases. Use semantic
versions with a `v` prefix and optional prerelease identifiers. Build metadata
suffixes are excluded from this initial version format.

Each release carries SPDX and CycloneDX SBOMs of the released commit,
generated by Syft v1.57.2 with `docs/` and `paper/` left out. The release is
created as a draft, the SBOMs are uploaded, and only then is it published,
because release immutability forbids adding assets afterwards. A retry resumes
that draft and skips SBOMs it already holds.

Publication is serialized. An existing release or a conflicting tag fails.
If publication fails after tag creation, rerunning the workflow can finish
using that same tag and SHA. A retry after main advances must dispatch at the
original SHA using the `commit` input, with the same version. Existing
published versions are never overwritten by the workflow.

The released source is the research tree. The standalone `alan` module has a
separate implementation and no Go module dependency on this repository. Runtime
documentation can pin research citations to the release's full commit SHA.
Research Go imports use the separately documented `go-module` distribution
snapshot because the complete tree exceeds Go's intermediate Git archive limit.

## Repository settings

Once the first PR check has run, require the **PR checks** status check on
`main`, with the branch up to date before merging. Enable GitHub's **Release
immutability** setting before publishing the first version to lock release
tags and assets. These settings are stored by GitHub separately from the
workflow files.

The first hosted run qualifies the selected Ubuntu runner/toolchain combination.
Existing macOS qualification remains attributed to its recorded source and
environment. This CI setup changes qualification automation and release identity.
The manuscript's mathematical claims and executable semantics are unaffected.
