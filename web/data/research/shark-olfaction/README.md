# Public metadata checkpoint for Claude Conjecture 22

This is an archive audit, not an expression analysis or a test of receptor function. The source is
[Claude Conjectures #22](https://conjectures.claude.com/genome-gazing/22). The ten run accessions are the eight
discovery libraries and the two Greenland-shark blind-test libraries listed there. `accessions.tsv` preserves that
cohort distinction. No sequence reads were downloaded.

The method follows the source-pinning and explicit coverage checks used in the earlier BioModels studies and
[OpenAgentSwarm review handoffs](https://github.com/SimranS224/swarmbench/blob/main/research/reviews/README.md).
Those were scripted roles on one team's host, not independent institutional review. This checkpoint was run by
deterministic Python code, not a model or a live swarm.

## Replay

From `web/` or the extracted kit directory `open-swarm/`, with the Python standard library:

```sh
python3 scripts/research/shark_audit.py --check
python3 -m unittest discover -s scripts/research -p 'test_*.py'
```

The first command replays the saved snapshot and compares it to `report.json` without overwriting it. It exits zero when the replay matches, including the expected gaps. Running without `--check` regenerates the report and exits one if any records are unresolved. It does not substitute an invented row. `--refresh`
intentionally fetches and replaces the snapshot; normal replay makes no network requests.

`provenance.json` records exact ENA URLs, retrieval time and SHA-256 hashes. `raw/` contains returned run tables and
sample XML, including header-only reports. The script reads only literal tissue attributes and never infers cell
type from expression or a generic library title. See [ENA programmatic access](https://ena-docs.readthedocs.io/en/latest/retrieval/programmatic-access.html).

## Current snapshot and limits

Eight runs resolve to run and sample records. Two have explicit olfactory annotations, two say muscle, and four
have no tissue field. Both blind-test runs return header-only ENA reports but have public NCBI experiment records:
[SRR33286451](https://www.ncbi.nlm.nih.gov/sra/SRX28531678%5Baccn%5D) and
[SRR33286464](https://www.ncbi.nlm.nih.gov/sra/SRX28531664%5Baccn%5D). They remain unresolved *by this ENA query*;
they have not been declared nonexistent or excluded from the scientific question.

The source already discusses tissue reassignment from marker expression. Different archive labels neither
establish sample misidentification nor refute the source. Runs and BioSample records are not independent animals.
The next step is to reconcile blind-test metadata and inspect processed tables and inclusion rules. No receptor
abundance, receptor function, biological novelty or experimental validation is established here.
