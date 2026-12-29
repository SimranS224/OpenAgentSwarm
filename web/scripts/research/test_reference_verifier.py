import hashlib
import json
from pathlib import Path
import unittest

from reference_verifier import verify

WEB = Path(__file__).resolve().parents[2]


class ReferenceVerifierTest(unittest.TestCase):
    def test_public_controls_and_source_digest(self):
        manifest = json.loads((WEB / "data/research/verifiers/record-check.json").read_text())
        code = WEB / manifest["implementation"]["path"]
        self.assertEqual(hashlib.sha256(code.read_bytes()).hexdigest(), manifest["implementation"]["sha256"])
        for case in manifest["fixtures"]:
            with self.subTest(case=case["id"]):
                self.assertEqual(verify(case["input"]), case["expected"])


if __name__ == "__main__":
    unittest.main()
