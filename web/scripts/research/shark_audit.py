#!/usr/bin/env python3
"""Audit public run/sample metadata for Claude Conjecture 22; do not download reads.

Run --refresh to fetch a fresh ENA snapshot, or without it to verify and replay
the checked-in snapshot. Metadata availability is not biological validation.
"""
import argparse
import csv
import hashlib
import io
import json
from pathlib import Path
import re
import sys
from datetime import datetime, timezone
from urllib.parse import urlencode
from urllib.request import Request, urlopen
import xml.etree.ElementTree as ET

DATA = Path(__file__).resolve().parents[2] / "data/research/shark-olfaction"
FIELDS = "run_accession,scientific_name,sample_accession,study_accession,library_strategy,library_source,instrument_platform,read_count,base_count,sample_title"
SOURCE = "https://conjectures.claude.com/genome-gazing/22"


def fetch(url):
    request = Request(url, headers={"User-Agent": "OpenAgentSwarm-public-metadata-audit/1.0"})
    with urlopen(request, timeout=30) as response:
        return response.read(2_000_001)


def parse_run(raw, expected):
    rows = list(csv.DictReader(io.StringIO(raw.decode("utf-8")), delimiter="\t"))
    if len(rows) != 1 or rows[0].get("run_accession") != expected:
        raise ValueError(f"expected one record for {expected}")
    row = rows[0]
    if not re.fullmatch(r"(?:SAMN\d+|SAMD\d+|SAMEA\d+|[EDS]RS\d+)", row["sample_accession"]):
        raise ValueError("unexpected sample accession")
    return row


def parse_sample(raw, expected):
    root = ET.fromstring(raw)
    sample = root.find("SAMPLE")
    if sample is None or sample.get("accession") != expected:
        raise ValueError(f"sample does not match {expected}")
    tissues = []
    for item in sample.findall("./SAMPLE_ATTRIBUTES/SAMPLE_ATTRIBUTE"):
        key = (item.findtext("TAG") or "").strip().lower().replace(" ", "_")
        if key in {"tissue", "tissue_type", "organ", "organism_part"}:
            tissues.append({"field": key, "value": item.findtext("VALUE") or ""})
    return tissues


def tissue_category(tissues):
    values = [t["value"].strip() for t in tissues if t["value"].strip().lower() not in
              {"", "missing", "not provided", "not applicable", "not collected", "unknown"}]
    if not values:
        return "not reported"
    if any(re.search(r"olfact|nostril|\bnose\b", value, re.I) for value in values):
        return "olfactory annotation"
    return "other tissue annotation"


def audit(data=DATA, refresh=False, *, write=True):
    inputs = list(csv.DictReader((data / "accessions.tsv").read_text().splitlines(), delimiter="\t"))
    accessions = [item["run_accession"] for item in inputs]
    if len(set(accessions)) != len(accessions) or any(not re.fullmatch(r"[EDS]RR\d+", a) for a in accessions):
        raise ValueError("run accessions must be valid and unique")
    rawdir = data / "raw"
    if refresh:
        rawdir.mkdir(parents=True, exist_ok=True)
    provenance_path = data / "provenance.json"
    old = json.loads(provenance_path.read_text()) if provenance_path.exists() else {}
    provenance = {"retrieved_at": datetime.now(timezone.utc).isoformat(), "source": SOURCE, "files": {}} if refresh else old
    rows, errors = [], []

    def obtain(name, url):
        path = rawdir / name
        if refresh:
            raw = fetch(url)
            if len(raw) > 2_000_000:
                raise ValueError("metadata response exceeds 2 MB")
            path.write_bytes(raw)
            provenance["files"][name] = {"url": url, "sha256": hashlib.sha256(raw).hexdigest()}
        raw = path.read_bytes()
        pinned = provenance.get("files", {}).get(name, {})
        if pinned.get("url") != url or pinned.get("sha256") != hashlib.sha256(raw).hexdigest():
            raise ValueError(f"snapshot mismatch: {name}")
        return raw

    for item in inputs:
        accession = item["run_accession"]
        try:
            url = "https://www.ebi.ac.uk/ena/portal/api/filereport?" + urlencode({
                "accession": accession, "result": "read_run", "fields": FIELDS, "format": "tsv"})
            row = parse_run(obtain(accession + ".tsv", url), accession)
            sample = row["sample_accession"]
            xml = obtain(sample + ".xml", "https://www.ebi.ac.uk/ena/browser/api/xml/" + sample)
            tissues = parse_sample(xml, sample)
            rows.append({**row, "cohort": item["cohort"], "tissues": tissues, "tissue_category": tissue_category(tissues)})
        except Exception as exc:
            errors.append({"run_accession": accession, "error": str(exc)})
    if refresh:
        provenance_path.write_text(json.dumps(provenance, indent=2) + "\n")
    report = {
        "source": SOURCE, "retrieved_at": provenance.get("retrieved_at"),
        "scope": "Archive metadata audit only. No sequence reads, expression estimates or receptor functions were tested.",
        "requested": len(inputs), "resolved": len(rows), "errors": errors,
        "unique_samples": len({r["sample_accession"] for r in rows}),
        "species": sorted({r["scientific_name"] for r in rows}),
        "tissue_counts": {category: sum(r["tissue_category"] == category for r in rows)
                          for category in ["olfactory annotation", "other tissue annotation", "not reported"]},
        "rows": rows,
        "limitations": [
            "A tissue annotation is the archive submitter's description, not a measurement of the sampled cells.",
            "Runs and BioSample records are not independent animals or biological replicates.",
            "Different archive labels do not refute the source's marker-based reassignment of tissues.",
            "This audit does not test receptor abundance, receptor function, novelty, or the conjecture itself.",
        ],
    }
    if write:
        (data / "report.json").write_text(json.dumps(report, indent=2) + "\n")
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--refresh", action="store_true")
    mode.add_argument("--check", action="store_true", help="Compare offline replay with the saved report without writing files.")
    args = parser.parse_args()
    result = audit(refresh=args.refresh, write=not args.check)
    print(json.dumps({k: result[k] for k in ["requested", "resolved", "unique_samples", "tissue_counts", "errors"]}, indent=2))
    if args.check:
        if result != json.loads((DATA / "report.json").read_text()):
            sys.exit("Replay differs from the archived report.")
        print("Replay matches the archived report, including unresolved records.")
        sys.exit(0)
    sys.exit(bool(result["errors"]))
