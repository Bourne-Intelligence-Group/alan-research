"""Check that the LaTeX manuscript numbers its formal results like the Markdown.

The Markdown numbers results by hand ("**Theorem 6.6 (...)**"). LaTeX numbers
them with one counter per section shared by every theorem-like environment.
This check simulates that counter over the .tex source and compares the
sequence of (kind, number) with the Markdown's. It also compares the
counterexample headings of the falsification section and refuses
cross-references to "Markdown" numbering. Standard library only.
"""

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
KINDS = ("Theorem", "Lemma", "Proposition", "Corollary", "Definition", "Remark", "Counterexample")
MD_ITEM = re.compile(r"^\*{1,2}(" + "|".join(KINDS) + r") ([0-9]+\.[0-9]+) \(", re.M)
MD_COUNTER = re.compile(r"^### [0-9]+\.[0-9]+ (Counterexample [0-9]+):", re.M)
TEX_EVENT = re.compile(
    r"\\section(\*?)\{|\\begin\{(" + "|".join(k.lower() for k in KINDS) + r")\}"
    r"|\\subsection\*?\{(?:\\texorpdfstring\{)?(Counterexample [0-9]+):"
)


def markdown_items(text):
    return [(kind, number) for kind, number in MD_ITEM.findall(text)]


def markdown_counterexamples(text):
    return MD_COUNTER.findall(text)


def tex_items(text):
    """(kind, number) in document order, simulating \\newtheorem{..}[theorem] per section."""
    text = re.sub(r"(?<!\\)%.*", "", text)
    section, counter, items, counters = 0, 0, [], []
    for m in TEX_EVENT.finditer(text):
        starred, env, ce = m.group(1), m.group(2), m.group(3)
        if env:
            counter += 1
            items.append((env.capitalize(), f"{section}.{counter}"))
        elif ce:
            counters.append(ce)
        elif starred == "":
            section, counter = section + 1, 0
    return items, counters


def compare(md_text, tex_text):
    problems = []
    md, md_ce = markdown_items(md_text), markdown_counterexamples(md_text)
    tex, tex_ce = tex_items(tex_text)
    if md != tex:
        width = max(len(md), len(tex))
        for i in range(width):
            a = md[i] if i < len(md) else None
            b = tex[i] if i < len(tex) else None
            if a != b:
                problems.append(f"result {i + 1}: Markdown {a}, LaTeX {b}")
                break
    if md_ce != tex_ce:
        problems.append(f"counterexamples: Markdown {md_ce}, LaTeX {tex_ce}")
    for m in re.finditer(r"\(Markdown [A-Z][a-z]+ [0-9.]+\)", tex_text):
        problems.append(f"LaTeX cites Markdown numbering: {m.group(0)}")
    return problems, len(md), len(md_ce)


def main():
    md = (ROOT / "paper/alan-dissertation.md").read_text(encoding="utf-8")
    tex = (ROOT / "paper/alan-dissertation.tex").read_text(encoding="utf-8")
    problems, n, c = compare(md, tex)
    if problems:
        print("Manuscript numbering differs:", *problems, sep="\n  ")
        return 1
    print(f"Manuscript parity: {n} numbered results and {c} counterexamples match")
    return 0


if __name__ == "__main__":
    sys.exit(main())
