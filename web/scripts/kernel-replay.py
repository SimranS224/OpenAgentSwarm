"""Regenerate the findings chart and its self-contained offline replay."""
import json
from pathlib import Path
from statistics import mean
import sys
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

web = Path(__file__).resolve().parents[1]
# Pass a trusted source directory with the layout of the extracted replay.
if len(sys.argv) != 2:
    sys.exit("usage: kernel-replay.py PATH_TO_EXTRACTED_REPLAY")
root = Path(sys.argv[1]).resolve()
allocation = root / "transfer/allocation"
sys.path.insert(0, str(allocation))
from followup import analyze, BUDGET, SEEDS

results = analyze(allocation / "repeat")
chart = []
for name in ("Full", "Fixed"):
    data = results[name]
    losses = [loss for scores, _ in data.values() for loss in scores.values()]
    chart.append(dict(plan=name, probes=BUDGET[name],
                      ms=round(mean(sum(t.values()) for _, t in data.values()), 1),
                      mean=round(mean(losses), 3), worst=round(max(losses), 1),
                      misses=sum(loss > 0 for loss in losses), decisions=len(losses)))
(web / "data/research/probes.json").write_text(json.dumps(chart, indent=2) + "\n")

files = [root / "widths.py", root / "transfer/score.py"]
files += [allocation / name for name in ("followup.py", "evaluate.py", "PLAN.md",
                                         "FOLLOWUP.md", "repeat/environment.txt")]
files += [allocation / f"repeat/{seed}.csv" for seed in SEEDS]
with ZipFile(web / "public/research/kernel-replay.zip", "w") as archive:
    for path in files:
        archive.writestr(ZipInfo(path.relative_to(root).as_posix()), path.read_bytes(), ZIP_DEFLATED)
    archive.writestr(ZipInfo("README.txt"), """From this extracted folder, run with Python 3.10 or later

cd transfer/allocation
python3 followup.py repeat

Compare Full and Fixed. This replays archived Apple M4 measurements offline.
It does not time your computer. FOLLOWUP.md describes the 64-row experiment.
PLAN.md describes the preceding design and scoring procedure.
""")
