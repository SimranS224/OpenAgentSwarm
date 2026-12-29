import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import shutil
from urllib.parse import urlencode

from shark_audit import DATA, FIELDS, audit, parse_run


class MetadataAuditTest(unittest.TestCase):
    def test_saved_public_snapshot_replays_offline(self):
        expected = json.loads((DATA / "report.json").read_text())
        with tempfile.TemporaryDirectory() as folder:
            copied = Path(folder) / "snapshot"
            shutil.copytree(DATA, copied)
            with patch("shark_audit.urlopen", side_effect=AssertionError("offline replay reached the network")):
                self.assertEqual(audit(copied), expected)

    def test_ena_sample_prefix_and_changed_snapshot(self):
        raw = b"run_accession\tsample_accession\tscientific_name\ninvalid\tSAMEA123\tExample species\n"
        with self.assertRaises(ValueError):
            parse_run(raw, "ERR1")
        raw = raw.replace(b"invalid", b"ERR1")
        self.assertEqual(parse_run(raw, "ERR1")["sample_accession"], "SAMEA123")
        with tempfile.TemporaryDirectory() as folder:
            data = Path(folder)
            (data / "accessions.tsv").write_text("run_accession\tcohort\nERR1\tdiscovery\n")
            (data / "raw").mkdir()
            xml = b'<SAMPLE_SET><SAMPLE accession="SAMEA123"><SAMPLE_ATTRIBUTES><SAMPLE_ATTRIBUTE><TAG>tissue</TAG><VALUE>Muscle</VALUE></SAMPLE_ATTRIBUTE></SAMPLE_ATTRIBUTES></SAMPLE></SAMPLE_SET>'
            urls = {
                "ERR1.tsv": "https://www.ebi.ac.uk/ena/portal/api/filereport?" + urlencode({"accession": "ERR1", "result": "read_run", "fields": FIELDS, "format": "tsv"}),
                "SAMEA123.xml": "https://www.ebi.ac.uk/ena/browser/api/xml/SAMEA123",
            }
            files = {}
            for name, content in [("ERR1.tsv", raw), ("SAMEA123.xml", xml)]:
                (data / "raw" / name).write_bytes(content)
                files[name] = {"url": urls[name], "sha256": hashlib.sha256(content).hexdigest()}
            (data / "provenance.json").write_text(json.dumps({"retrieved_at": "2026-12-25T00:00:00Z", "files": files}))
            result = audit(data)
            self.assertEqual(result["resolved"], 1)
            self.assertEqual(result["tissue_counts"]["other tissue annotation"], 1)
            (data / "raw/SAMEA123.xml").write_bytes(xml.replace(b"Muscle", b"Olfactory epithelium"))
            saved_report = (data / "report.json").read_bytes()
            changed = audit(data, write=False)
            self.assertEqual(saved_report, (data / "report.json").read_bytes())
            self.assertEqual(changed["resolved"], 0)
            self.assertIn("snapshot mismatch", changed["errors"][0]["error"])


if __name__ == "__main__":
    unittest.main()
