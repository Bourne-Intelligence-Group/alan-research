import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import paper_build as pb  # noqa: E402


class LogProblemsTest(unittest.TestCase):
    def test_clean_log(self):
        log = "LaTeX Warning: Float too large for page\nOutput written on x.pdf (62 pages).\n"
        self.assertEqual(pb.log_problems(log), [])

    def test_errors_and_undefined(self):
        log = (
            "! Undefined control sequence.\n"
            "LaTeX Warning: Reference `thm:x' on page 3 undefined on input line 9.\n"
            "LaTeX Warning: Citation `nobody2000' on page 1 undefined on input line 4.\n"
            "LaTeX Warning: There were undefined references.\n"
            'Warning--I didn\'t find a database entry for "nobody2000"\n'
        )
        self.assertEqual(len(pb.log_problems(log)), 5)

    def test_usage(self):
        import contextlib
        import io

        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(pb.main([]), 2)


if __name__ == "__main__":
    unittest.main()
