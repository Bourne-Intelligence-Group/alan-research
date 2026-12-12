import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check  # noqa: E402


class LegacyFormatGuardTest(unittest.TestCase):
    def test_allows_tests_evidence_and_declaration(self):
        lines = [
            ("internal/executor/store_test.go", "p.LegacyFormat = true"),
            ("docs/foundational/phase2e/witness/x.go", "LegacyFormat: true"),
            ("internal/executor/store.go", "\tLegacyFormat bool `json:\",omitempty\"`"),
        ]
        self.assertEqual(check.legacy_format_violations(lines), [])

    def test_rejects_production_caller_and_json(self):
        lines = [
            ("runtime/runtime.go", "p.LegacyFormat = true"),
            ("examples/x/provision.json", '"LegacyFormat": true'),
            ("examples/y/provision.json", '"legacyformat": true'),
        ]
        self.assertEqual(len(check.legacy_format_violations(lines)), 3)

    def test_repository_passes(self):
        check.legacy_format_guard()


class FullSuiteSplitTest(unittest.TestCase):
    def test_slow_package_runs_once_with_its_own_watchdog(self):
        calls = []
        original = check.tests
        check.tests = lambda packages, timeout, **kw: calls.append((list(packages), timeout, kw))
        try:
            check.full(integration=False)
        finally:
            check.tests = original
        self.assertEqual(len(calls), 2)
        rest, slow = calls
        self.assertEqual(rest[1], "60m")
        self.assertNotIn("./examples/adaptive", rest[0])
        self.assertIn("./internal/executor", rest[0])
        self.assertEqual(slow[0], ["./examples/adaptive"])
        self.assertEqual(slow[1], check.SLOW_PACKAGES["./examples/adaptive"])


if __name__ == "__main__":
    unittest.main()
