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
        self.assertEqual(mp.main(), 0)


if __name__ == "__main__":
    unittest.main()
