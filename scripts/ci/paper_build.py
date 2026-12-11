"""Build the manuscript PDF reproducibly, or check the committed PDF.

    python3 scripts/ci/paper_build.py build   # rebuild paper/alan-dissertation.pdf
    python3 scripts/ci/paper_build.py check   # fresh build must match the committed PDF

The build runs xelatex, bibtex, xelatex, xelatex in a temporary directory with
SOURCE_DATE_EPOCH and FORCE_SOURCE_DATE fixed, so the PDF's dates and ID do not
depend on the clock or the directory. With the same TeX Live packages two builds
are byte-identical. The pinned toolchain is Ubuntu 24.04's TeX Live 2023
(texlive-xetex, texlive-latex-extra, texlive-fonts-recommended
2023.20240207-1) and poppler-utils for pdftotext.

check fails when LaTeX reports an error or an undefined reference or citation,
or when the committed PDF's text differs from a fresh build's (the PDF is
stale). If only the bytes differ, the toolchain differs from the one that built
the committed PDF: check prints the versions and passes. Standard library only.
"""

import hashlib
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PAPER = ROOT / "paper"
NAME = "alan-dissertation"
# 2026-01-01T00:00:00Z. A constant, not a commit time, so the PDF does not
# change when only unrelated files are committed.
EPOCH = "1767225600"
SOURCES = (f"{NAME}.tex", "references.bib")
PASSES = (("xelatex",), ("bibtex",), ("xelatex",), ("xelatex",))
LOG_PROBLEMS = re.compile(
    r"^! |LaTeX Warning: (?:Reference|Citation) .* undefined"
    r"|LaTeX Warning: There were undefined references"
    r"|Warning--I didn't find a database entry",
    re.M,
)


def log_problems(text):
    return [m.group(0) for m in LOG_PROBLEMS.finditer(text)]


def build(out_dir):
    out_dir = Path(out_dir)
    for name in SOURCES:
        shutil.copy2(PAPER / name, out_dir / name)
    env = dict(os.environ, SOURCE_DATE_EPOCH=EPOCH, FORCE_SOURCE_DATE="1", TZ="UTC")
    logs = []
    for (tool,) in PASSES:
        if tool == "bibtex":
            cmd = ["bibtex", NAME]
        else:
            cmd = [tool, "-interaction=nonstopmode", "-halt-on-error", f"{NAME}.tex"]
        proc = subprocess.run(cmd, cwd=out_dir, env=env, capture_output=True, text=True, errors="replace")
        logs.append(proc.stdout)
        if proc.returncode != 0:
            raise RuntimeError(f"{' '.join(cmd)} failed:\n{proc.stdout[-3000:]}")
    final_log = (out_dir / f"{NAME}.log").read_text(errors="replace")
    blg = (out_dir / f"{NAME}.blg").read_text(errors="replace")
    problems = log_problems(final_log) + log_problems(blg)
    if problems:
        raise RuntimeError("LaTeX build problems:\n  " + "\n  ".join(problems))
    return out_dir / f"{NAME}.pdf"


def pdf_text(path):
    return subprocess.run(["pdftotext", "-layout", str(path), "-"], check=True, capture_output=True, text=True).stdout


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def versions():
    out = []
    for cmd in (["xelatex", "--version"], ["bibtex", "--version"], ["pdftotext", "-v"]):
        proc = subprocess.run(cmd, capture_output=True, text=True)
        out.append((proc.stdout or proc.stderr).splitlines()[0])
    return out


def main(argv=None):
    argv = sys.argv[1:] if argv is None else argv
    if argv not in (["build"], ["check"]):
        print(__doc__)
        return 2
    committed = PAPER / f"{NAME}.pdf"
    with tempfile.TemporaryDirectory() as tmp:
        fresh = build(tmp)
        if argv == ["build"]:
            shutil.copy2(fresh, committed)
            print(f"Built {committed.relative_to(ROOT)} sha256 {sha256(committed)}")
            return 0
        if sha256(fresh) == sha256(committed):
            print(f"Committed PDF matches a fresh build byte for byte (sha256 {sha256(fresh)})")
            return 0
        if pdf_text(fresh) != pdf_text(committed):
            print("The committed PDF's text differs from a fresh build. Run:")
            print("  python3 scripts/ci/paper_build.py build")
            return 1
        print("Committed PDF text matches a fresh build, but the bytes differ.")
        print("The toolchain differs from the one that built it:", *versions(), sep="\n  ")
        return 0


if __name__ == "__main__":
    sys.exit(main())
