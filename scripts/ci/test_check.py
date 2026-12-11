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


if __name__ == "__main__":
    unittest.main()
