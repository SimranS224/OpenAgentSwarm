#!/usr/bin/env python3
"""Reference checker for literal agreement with a supplied archive record.

This is not a check of source authenticity, tissue identity or receptor function.
It reads JSON data only. It never runs a submitted command.
"""
import json
from pathlib import Path
import sys

FIELDS = {"run_accession", "sample_accession", "scientific_name", "tissue_annotations"}


def valid_record(record):
    return isinstance(record, dict) and set(record) == FIELDS and all(
        isinstance(record[key], str) and bool(record[key].strip())
        for key in FIELDS - {"tissue_annotations"}
    ) and isinstance(record["tissue_annotations"], list) and all(
        isinstance(value, str) for value in record["tissue_annotations"]
    )


def verify(value):
    if not isinstance(value, dict) or not valid_record(value.get("reference")):
        return "abstain"
    candidate = value.get("candidate")
    if not valid_record(candidate):
        return "reject"
    return "accept" if candidate == value["reference"] else "reject"


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: reference_verifier.py manifest.json verdicts.json")
    manifest = json.loads(Path(sys.argv[1]).read_text())
    predictions = [{"id": case["id"], "verdict": verify(case["input"])} for case in manifest["fixtures"]]
    Path(sys.argv[2]).write_text(json.dumps(predictions, indent=2) + "\n")
