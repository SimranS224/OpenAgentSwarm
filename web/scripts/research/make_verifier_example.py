#!/usr/bin/env python3
"""Build the public verifier controls from the pinned shark metadata snapshot."""
import copy
import hashlib
import json
from pathlib import Path

WEB = Path(__file__).resolve().parents[2]
data = json.loads((WEB / "data/research/shark-olfaction/report.json").read_text())


def record(accession):
    row = next(r for r in data["rows"] if r["run_accession"] == accession)
    return {key: row[key] for key in ["run_accession", "sample_accession", "scientific_name"]} | {
        "tissue_annotations": [t["value"] for t in row["tissues"]]
    }


zebra = record("SRR19140257")
catshark = record("ERR6338425")
wrong_tissue = {**zebra, "tissue_annotations": ["Muscle"]}
invented_tissue = {**catshark, "tissue_annotations": ["Olfactory epithelium"]}
source = WEB / "scripts/research/reference_verifier.py"
manifest = {
    "schema_version": 1, "id": "archive-record-reference", "task_id": "shark-metadata",
    "description": "Check a candidate crosswalk row for literal agreement with a supplied archive record.",
    "kind": "deterministic",
    "implementation": {
        "path": "scripts/research/reference_verifier.py", "sha256": hashlib.sha256(source.read_bytes()).hexdigest(),
        "command": "python3 scripts/research/reference_verifier.py data/research/verifiers/record-check.json verdicts.json",
        "license": "Apache-2.0",
        "environment": "Python 3.9 or newer; standard library only. Record the exact Python version in run results.",
    },
    "input_description": "An object containing reference and candidate rows. Tissue annotations are literal strings; an empty list means the archive omitted them.",
    "scope": "Literal record agreement only. Does not establish source authenticity, biological tissue identity, receptor activity or scientific novelty. Controls are public development examples, not a held-out test.",
    "limits": {"timeout_seconds": 5, "memory_mb": 64, "network": "none"},
    "fixtures": [],
}
for name, group, reference, candidate, expected, reason in [
    ("zebra-exact", "zebra", zebra, zebra, "accept", "All literal fields agree."),
    ("zebra-wrong-tissue", "zebra", zebra, wrong_tissue, "reject", "The candidate changes the archive tissue annotation."),
    ("catshark-missing-preserved", "catshark", catshark, catshark, "accept", "The omitted tissue annotation remains omitted."),
    ("catshark-tissue-invented", "catshark", catshark, invented_tissue, "reject", "The candidate invents an annotation absent from the archive."),
    ("no-reference", "missing-source", None, zebra, "abstain", "A candidate cannot be checked without a reference record."),
]:
    manifest["fixtures"].append({"id": name, "group": group, "input": copy.deepcopy({"reference": reference, "candidate": candidate}), "expected": expected, "reason": reason})
output = WEB / "data/research/verifiers/record-check.json"
output.parent.mkdir(parents=True, exist_ok=True)
output.write_text(json.dumps(manifest, indent=2) + "\n")
print(output.name)
