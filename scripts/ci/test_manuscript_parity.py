import contextlib
import io
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import manuscript_parity as mp  # noqa: E402

MD = """## 1. A
**Definition 1.1 (D).** x
**Theorem 1.2 (T).** y
*Remark 1.3 (R).* z
## 2. B
### 2.1 Counterexample 1: c
"""

TEX_OK = r"""\section{A}
\begin{definition}[D] x \end{definition}
\begin{theorem}[T] y \end{theorem}
\begin{lemma*}[unnumbered] u \end{lemma*}
\begin{remark}[R] z \end{remark}
\section*{Unnumbered}
\section{B}
\subsection{Counterexample 1: c}
"""


class ParityTest(unittest.TestCase):
    def test_matching(self):
        problems, n, c = mp.compare(MD, TEX_OK)
        self.assertEqual(problems, [])
        self.assertEqual((n, c), (3, 1))

    def test_missing_environment_shifts_numbers(self):
        tex = TEX_OK.replace(r"\begin{definition}[D] x \end{definition}", "")
        problems, _, _ = mp.compare(MD, tex)
        self.assertTrue(problems)

    def test_missing_counterexample_and_markdown_reference(self):
        tex = TEX_OK.replace(r"\subsection{Counterexample 1: c}", "(Markdown Definition 6.5)")
        problems, _, _ = mp.compare(MD, tex)
        self.assertEqual(len(problems), 2)

    def test_repository(self):
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(mp.main([]), 0)


CITE_MD = """Body.

## References

1. **O’Hearn, P. W.** (2007). Resources.
2. **Plotkin, G. D., & Pretnar, M.** (2009). Handlers. Extended version in *LMCS*, 2013.
"""
CITE_TEX = r"""See~\cite{ohearn2007resources}. % \cite{commented2000out}
\nocite{plotkin2013handling}"""
CITE_BIB = "@article{ohearn2007resources,\n}\n@article{plotkin2013handling,\n}\n"


class CitationTest(unittest.TestCase):
    def test_matching(self):
        problems, n = mp.compare_citations(CITE_MD, CITE_TEX, CITE_BIB)
        self.assertEqual(problems, [])
        self.assertEqual(n, 2)

    def test_uncited_and_missing_keys(self):
        tex = CITE_TEX.replace(r"\nocite{plotkin2013handling}", r"\cite{absent1999key}")
        problems, _ = mp.compare_citations(CITE_MD, tex, CITE_BIB)
        self.assertIn("LaTeX cites absent1999key, which references.bib lacks", problems)
        self.assertTrue(any("plotkin2013handling is never cited" in p for p in problems))

    def test_reference_lists_differ(self):
        bib = CITE_BIB + "@article{ware2011conflict,\n}\n@article{ware2011conflict,\n}\n"
        md = CITE_MD.replace("(2007)", "(2008)")
        problems, _ = mp.compare_citations(md, CITE_TEX + r"\nocite{ware2011conflict}", bib)
        self.assertIn("references.bib defines ware2011conflict more than once", problems)
        self.assertIn("references.bib entry ohearn2007resources has no item in the Markdown References list", problems)
        self.assertIn("Markdown reference ohearn (2008) has no references.bib entry", problems)


class ProseReportTest(unittest.TestCase):
    def test_flags_missing_paragraph_only(self):
        kept = " ".join(f"word{i}" for i in range(30))
        lost = " ".join(f"other{i}" for i in range(30))
        md = f"{kept}\n\n{lost}\n\n## References\n"
        rows = mp.prose_report(md, kept)
        self.assertEqual([r[0] for r in rows], [3])
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(mp.main(["--prose-report"]), 0)


if __name__ == "__main__":
    unittest.main()
