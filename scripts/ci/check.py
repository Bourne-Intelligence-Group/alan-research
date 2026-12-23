"""Explicit CI scopes. Full suites require a separate command."""

import argparse
import json
import os
from pathlib import Path
import re
import shlex
import subprocess


ROOT = Path(__file__).resolve().parents[2]
SMOKE_PACKAGES = ["./schema", "./effects", "./compose", "./author", "./research/twoagent", "./research/toolchoice", "./research/unknowncontinuation", "./research/dynamicspawn", "./research/supervisedwait", "./research/twostore", "./research/peerfence", "./research/crosshost", "./research/settlement", "./research/templatesynthesis", "./research/structuredtools", "./research/structuredresults", "./research/programevolution", "./research/durabletimers", "./research/keyedretry", "./research/externalsettlement", "./research/externalsettlement/knowledge", "./research/externalsettlement/commit"]
STATICCHECK_PACKAGES = ["./schema", "./effects", "./compose", "./research/twoagent", "./research/toolchoice", "./research/unknowncontinuation", "./research/dynamicspawn", "./research/supervisedwait", "./research/twostore", "./research/peerfence", "./research/crosshost", "./research/settlement", "./research/templatesynthesis", "./research/structuredtools", "./research/structuredresults", "./research/programevolution", "./research/durabletimers", "./research/keyedretry", "./research/externalsettlement", "./research/externalsettlement/knowledge", "./research/externalsettlement/commit"]
RUNTIME_SMOKE = [
    "TestAdapterRunReopenReplay",
    "TestUnknownAdapterNeverRepeats",
    "TestRuntimeAuthoredControlPaths",
]


def run(*args, cwd=ROOT, capture=False):
    print(f"[{Path(cwd).relative_to(ROOT)}] {shlex.join(args)}", flush=True)
    result = subprocess.run(args, cwd=cwd, text=True, capture_output=capture)
    if capture and result.returncode:
        print(result.stdout, end="")
        print(result.stderr, end="")
    result.check_returncode()
    return result.stdout


def tests(packages, timeout, *, names=(), subtests=(), integration=False, race=False, cwd=ROOT):
    flags = ["-count=1", f"-timeout={timeout}"]
    if integration:
        flags += ["-tags", "integration"]
    if race:
        flags += ["-race"]
    if names:
        pattern = "^(" + "|".join(names) + ")$"
        # Go accepts a selector that matches nothing. Make removed/renamed gates fail.
        listed = run("go", "test", *flags, "-list", pattern, *packages, cwd=cwd, capture=True)
        missing = set(names) - set(listed.splitlines())
        if missing:
            raise RuntimeError(f"CI test selector lost tests: {sorted(missing)}")
        pattern += "".join(f"/^{re.escape(name)}$" for name in subtests)
        flags += ["-run", pattern]
    output = run("go", "test", *flags, "-v", *packages, cwd=cwd, capture=bool(subtests))
    if subtests:
        print(output, end="")
        full_name = "/".join([names[0], *subtests])
        if f"--- PASS: {full_name} (" not in output:
            raise RuntimeError(f"CI subtest did not pass: {full_name}")


def pr():
    files = run("git", "ls-files", "-z", "--", "*.go", ":(exclude)docs/**", capture=True)
    unformatted = run("gofmt", "-l", *files.rstrip("\0").split("\0"), capture=True)
    if unformatted:
        raise RuntimeError(f"Run gofmt on:\n{unformatted}")
    run("python3", "-m", "unittest", "discover", "-s", "scripts/ci", "-p", "test_*.py", "-v")
    run("go", "mod", "verify")
    run("go", "build", "./...")
    run("go", "vet", "./...")
    run("go", "vet", "-tags", "integration", "./...")
    run("staticcheck", *STATICCHECK_PACKAGES)
    run("staticcheck", "-tags", "integration", *STATICCHECK_PACKAGES)
    tests(SMOKE_PACKAGES, "120s")
    tests(["./runtime"], "120s", names=RUNTIME_SMOKE, integration=True)
    # Phase 4H process crash matrix: two stores in two processes, about a second.
    tests(["./research/twostore"], "120s", names=["TestProcessCrashMatrix"], integration=True)
    admission_e6()
    legacy_format_guard()
    run("python3", "scripts/ci/manuscript_parity.py")


# Phase 2E 02-format §8 decision 5: only tests and frozen evidence may create
# old-format stores. The declaration and the one read in Create are allowed.
# The search ignores case because encoding/json matches field names that way.
LEGACY_ALLOWED = {
    ("internal/executor/store.go", "// LegacyFormat creates a current-format store (3-8, 17-20) without an"),
    ("internal/executor/store.go", "LegacyFormat bool `json:\",omitempty\"`"),
    ("internal/executor/store.go", "} else if !p.LegacyFormat && (!testLegacyDefault || p.admissionFormat) {"),
    ("internal/executor/store.go", "if composition != nil || p.Reconciliation != nil || p.LegacyFormat {"),
    ("internal/executor/store.go",
     "if composition == nil || composition.Version != compositionDrainProtocolVersion || p.Reconciliation != nil || p.LegacyFormat || p.UnknownRelease || p.PeerSettlement {"),
}


def legacy_format_violations(lines):
    """lines: (path, text) pairs from git grep. Returns the disallowed ones."""
    bad = []
    for path, text in lines:
        if path.startswith("docs/") or path.endswith("_test.go") or "/testdata/" in path:
            continue
        if (path, text.strip()) in LEGACY_ALLOWED:
            continue
        bad.append(f"{path}: {text.strip()}")
    return bad


def legacy_format_guard():
    out = subprocess.run(["git", "grep", "-n", "-i", "legacyformat", "--", "*.go", "*.json"], cwd=ROOT,
                         text=True, capture_output=True).stdout
    lines = []
    for line in out.splitlines():
        path, _, rest = line.partition(":")
        _, _, text = rest.partition(":")
        lines.append((path, text))
    bad = legacy_format_violations(lines)
    if bad:
        raise RuntimeError("Provision.LegacyFormat outside tests and frozen evidence:\n" + "\n".join(bad))
    print(f"LegacyFormat guard: {len(lines)} occurrences, all in tests, evidence or the declaration", flush=True)


def admission_e6():
    """Phase 2E E6: the independent checker must agree with Replay on every
    admission-log test store, and reject every change to a logged cell."""
    import tempfile
    with tempfile.TemporaryDirectory() as tmp:
        export = os.path.join(tmp, "stores")
        binary = os.path.join(tmp, "alan")
        env = dict(os.environ, ALAN_E6_EXPORT=export)
        print(f"[.] ALAN_E6_EXPORT={export} go test -tags integration -run Admission ./internal/executor", flush=True)
        subprocess.run(["go", "test", "-count=1", "-timeout=300s", "-tags", "integration", "-run", "Admission",
                        "./internal/executor"], cwd=ROOT, env=env, check=True)
        run("go", "build", "-o", binary, "./cmd/alan")
        checker = "docs/foundational/phase2e/tools/check_admission_log.py"
        run("python3", "-I", checker, "--compare", export)
        run("python3", "-I", checker, "--mutate", "--replay", binary, export)


def regression():
    runtime_names = RUNTIME_SMOKE + [
        "TestKnownAdapterResultResumesWithoutRegistry",
        "TestHistoricalReplayAndArtifactEncodingCompatibility",
        "TestRuntimeEnforcesAuthoredSchemasBeforeCommit",
        "TestRuntimeEnforcesUnambiguousSendContracts",
    ]
    for race in (False, True):
        tests(["./runtime"], "5m", names=runtime_names, integration=True, race=race)
        tests(["./internal/executor"], "5m", names=["TestReceiptConflictCrash"], integration=True, race=race)
        tests(
            ["./internal/durabletest"], "5m", integration=True, race=race,
            names=[
                "TestAutomaticCLINestedCommitCrashBoundaries",
                "TestAutomaticNestedAuthorizationDecisionTerminalAndRepeatedCrash",
            ],
        )


def consumer(name):
    cwd = ROOT / "examples" / name / "consumer"
    run("go", "mod", "verify", cwd=cwd)
    run("go", "vet", "./...", cwd=cwd)
    tests(["./..."], "240s" if name == "worktree" else "15m", cwd=cwd)
    if name == "worktree":
        tests(["./..."], "240s", race=True, cwd=cwd)
    else:
        tests(
            ["./..."], "10m", race=True, cwd=cwd,
            names=["TestAdaptivePublicConsumerDirectNested"],
            subtests=["nested=true", "capacity=2", "paired=true"],
        )


def security():
    run("govulncheck", "./...")
    run("govulncheck", "-tags", "integration", "./...")
    for name in ("worktree", "adaptive"):
        run("govulncheck", "./...", cwd=ROOT / "examples" / name / "consumer")


def lint_report():
    for tags in ([], ["-tags", "integration"]):
        command = ["staticcheck", "-f", "json", *tags, "./..."]
        print(shlex.join(command), flush=True)
        result = subprocess.run(command, cwd=ROOT, text=True, capture_output=True)
        print(result.stdout, end="")
        print(result.stderr, end="")
        diagnostics = [json.loads(line) for line in result.stdout.splitlines() if line.strip()]
        # Findings are advisory here. Tool/build failures still fail the job.
        if result.returncode not in (0, 1) or result.stderr or (result.returncode == 1 and not diagnostics):
            raise RuntimeError("Staticcheck report failed to execute")
        if any(item.get("code") == "compile" or "location" not in item for item in diagnostics):
            raise RuntimeError("Staticcheck could not load/compile the complete scope")
        label = "integration" if tags else "ordinary"
        log_dir = os.environ.get("CI_LOG_DIR")
        if log_dir:
            Path(log_dir, f"staticcheck-{label}.jsonl").write_text(result.stdout)
        message = f"Global {label} Staticcheck: {len(diagnostics)} diagnostics (advisory scope)."
        print(message)
        if diagnostics:
            print(f"::warning::{message}")
        summary = os.environ.get("GITHUB_STEP_SUMMARY")
        if summary:
            with open(summary, "a") as stream:
                stream.write(message + "\n\n")


# examples/adaptive alone runs past 60 minutes on GitHub's ubuntu-24.04
# runners (ALN-59, run 48810954925), with no slowdown against earlier commits.
# It gets its own watchdog; every other package keeps the README's 60m.
SLOW_PACKAGES = {"./examples/adaptive": "180m"}


def full(integration):
    module = run("go", "list", "-m", capture=True).strip()
    slow = {module + "/" + p[2:]: p for p in SLOW_PACKAGES}
    listed = run("go", "list", *(["-tags", "integration"] if integration else []), "./...", capture=True).split()
    missing = set(slow) - set(listed)
    if missing:
        raise RuntimeError(f"slow packages not found: {sorted(missing)}")
    rest = ["./" + p[len(module) + 1:] if p != module else "." for p in listed if p not in slow]
    tests(rest, "60m", integration=integration)
    for path, timeout in SLOW_PACKAGES.items():
        tests([path], timeout, integration=integration)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("suite", choices=[
        "pr", "regression", "worktree", "adaptive", "security", "lint-report",
        "full-ordinary", "full-integration", "full-adaptive-race",
    ])
    suite = parser.parse_args().suite
    run("go", "version")
    if suite == "pr":
        pr()
    elif suite == "regression":
        regression()
    elif suite in ("worktree", "adaptive"):
        consumer(suite)
    elif suite == "security":
        security()
    elif suite == "lint-report":
        lint_report()
    elif suite == "full-adaptive-race":
        tests(["./..."], "60m", race=True, cwd=ROOT / "examples/adaptive/consumer")
    else:
        full(integration=suite == "full-integration")


if __name__ == "__main__":
    main()
