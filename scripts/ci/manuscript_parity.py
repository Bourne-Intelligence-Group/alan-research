"""Check that the LaTeX manuscript numbers its formal results like the Markdown.

The Markdown numbers results by hand ("**Theorem 6.6 (...)**"). LaTeX numbers
them with one counter per section shared by every theorem-like environment.
This check simulates that counter over the .tex source and compares the
sequence of (kind, number) with the Markdown's. It also compares the
counterexample headings of the falsification section and refuses
cross-references to "Markdown" numbering.

It also checks the bibliography: every key the .tex cites (\\cite or \\nocite)
is in references.bib, every BibTeX entry is cited, and the Markdown's numbered
References list names the same works (first author's surname and a year).

With --prose-report it prints Markdown paragraphs that have no close LaTeX
counterpart. That report is a word-overlap heuristic for finding condensed or
missing prose, not a check, and never fails. Standard library only.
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


BIB_ENTRY = re.compile(r"^@[A-Za-z]+\{([^,\s]+),", re.M)
TEX_CITE = re.compile(r"\\(?:no)?cite[a-z]*\*?(?:\[[^\]]*\])*\{([^}]*)\}")
MD_REFERENCE = re.compile(r"^[0-9]+\. \*\*(.+?)\*\*(.*)$", re.M)


def bib_keys(bib_text):
    return BIB_ENTRY.findall(bib_text)


def tex_cites(tex_text):
    tex_text = re.sub(r"(?<!\\)%.*", "", tex_text)
    return {k.strip() for group in TEX_CITE.findall(tex_text) for k in group.split(",") if k.strip()}


def letters(s):
    return re.sub(r"[^a-z]", "", s.lower())


def markdown_references(md_text):
    """(surname, years) for each item of the numbered References list."""
    _, _, tail = md_text.partition("\n## References")
    refs = []
    for authors, rest in MD_REFERENCE.findall(tail):
        # Any year in the item counts, so a reprint or extended version
        # ("2009 ... Extended version ... 2013") matches either entry year.
        refs.append((letters(authors.split(",")[0]), set(re.findall(r"\b(?:19|20)[0-9]{2}\b", rest))))
    return refs


def key_parts(key):
    m = re.match(r"([a-z]+)([0-9]{4})", key)
    return (m.group(1), m.group(2)) if m else (key, "")


def compare_citations(md_text, tex_text, bib_text):
    problems = []
    keys = bib_keys(bib_text)
    for key in sorted({k for k in keys if keys.count(k) > 1}):
        problems.append(f"references.bib defines {key} more than once")
    cited = tex_cites(tex_text)
    for key in sorted(cited - set(keys)):
        problems.append(f"LaTeX cites {key}, which references.bib lacks")
    for key in sorted(set(keys) - cited):
        problems.append(f"references.bib entry {key} is never cited or \\nocite'd in the LaTeX")
    refs = markdown_references(md_text)
    unmatched = list(refs)
    for key in keys:
        surname, year = key_parts(key)
        hit = next((r for r in unmatched if r[0] == surname and year in r[1]), None)
        if hit is None:
            problems.append(f"references.bib entry {key} has no item in the Markdown References list")
        else:
            unmatched.remove(hit)
    for surname, years in unmatched:
        problems.append(f"Markdown reference {surname} ({'/'.join(sorted(years))}) has no references.bib entry")
    return problems, len(keys)


def words(text):
    text = re.sub(r"\\[A-Za-z]+\*?", " ", text)
    text = re.sub(r"\]\([^)]*\)", " ", text)
    return {w for w in re.sub(r"[^A-Za-z0-9]+", " ", text).lower().split() if len(w) > 3}


def prose_report(md_text, tex_text, threshold=0.6):
    """Markdown paragraphs (line, overlap, opening) whose best LaTeX match (one
    paragraph or a run of up to three) shares fewer than threshold of their words."""
    body = md_text.partition("\n## References")[0]
    single = [words(p) for p in re.split(r"\n\s*\n", tex_text)]
    # LaTeX often splits one Markdown paragraph (a definition and its items,
    # say) into several, so compare against runs of up to three.
    tex_paras = [set().union(*single[i : i + n]) for n in (1, 2, 3) for i in range(len(single))]
    out, offset = [], 0
    for para in re.split(r"(\n\s*\n)", body):
        line = body.count("\n", 0, offset) + 1
        offset += len(para)
        if len(para.split()) <= 25:
            continue
        w = words(para)
        best = max((len(w & t) / len(w) for t in tex_paras), default=0.0) if w else 1.0
        if best < threshold:
            out.append((line, best, " ".join(para.split())[:100]))
    return out


def main(argv=None):
    argv = sys.argv[1:] if argv is None else argv
    md = (ROOT / "paper/alan-dissertation.md").read_text(encoding="utf-8")
    tex = (ROOT / "paper/alan-dissertation.tex").read_text(encoding="utf-8")
    bib = (ROOT / "paper/references.bib").read_text(encoding="utf-8")
    if argv == ["--prose-report"]:
        rows = prose_report(md, tex)
        print(f"{len(rows)} Markdown paragraphs have no LaTeX paragraph sharing 60% of their words")
        for line, best, opening in rows:
            print(f"  md:{line:<5} {best:.2f}  {opening}")
        return 0
    problems, n, c = compare(md, tex)
    cite_problems, entries = compare_citations(md, tex, bib)
    if problems or cite_problems:
        print("Manuscript drift:", *problems, *cite_problems, sep="\n  ")
        return 1
    print(f"Manuscript parity: {n} numbered results, {c} counterexamples and {entries} references match")
    return 0


if __name__ == "__main__":
    sys.exit(main())
