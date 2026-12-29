"""Build website data and a clean, replayable download from complete recordings."""

import json
import subprocess
import sys
import zipfile
from pathlib import Path

from workers import source, verify

root = Path(__file__).resolve().parent
web = root.parents[1]
recordings = root / "recordings"
if not verify(source, recordings / "combine.csv"):
    sys.exit("Invalid swarm artifact")
data = json.loads(
    subprocess.check_output(
        [sys.executable, "-B", str(root / "audit.py"), str(recordings)]
    )
)
if any(
    v["b"] != [192, 192, 0, 192] or v["retained"] or v["correct"] != [96] * 4
    for v in data["original"].values()
):
    sys.exit("Result changed. Revise study copy and card before release.")
(web / "app/research/discovery/case-mix/results.json").write_text(
    json.dumps(data, indent=2) + "\n"
)
files = [
    root / name
    for name in [
        "README.md",
        "audit.py",
        "controls.py",
        "experiment.py",
        "make_data.py",
        "order.py",
        "swarm.sh",
        "test_mix.py",
        "vote.py",
        "workers.py",
    ]
]
files.extend(
    root / "task" / name
    for name in [
        "instruction.md",
        "task.toml",
        "swarm.json",
        "environment/Dockerfile",
        "environment/waits.csv",
        "solution/solve.sh",
        "tests/test.sh",
        "tests/check.py",
    ]
)
files.extend([recordings / "combine.csv", recordings / "swarm.txt"])
for folder in ["original", "order", "controls"]:
    files.extend(
        recordings / folder / (m + ".json")
        for m in ["qwen", "smol", "llama", "prompts"]
    )
with zipfile.ZipFile(
    web / "public/research/case-mix.zip", "w", zipfile.ZIP_DEFLATED
) as z:
    for f in sorted(files):
        z.write(f, f.relative_to(root))
