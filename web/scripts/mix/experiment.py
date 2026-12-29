import hashlib
import json
import random
import socket
import subprocess
import sys
import time
from pathlib import Path
from urllib.error import URLError
from urllib.request import Request, urlopen

MODELS = ["qwen", "smol", "llama"]
LETTERS = "AB"


def cases():
    rng = random.Random(4127)
    for i in range(48):
        # Hospitals 0 and 1. Hospital 0 has fewer long waits in BOTH groups.
        low, high = rng.randint(5, 25), rng.randint(50, 75)
        rates = [[low, high], [low + rng.randint(2, 10), high + rng.randint(2, 10)]]
        for mix in ["balanced", "reversed"]:
            sizes = (
                [[500, 500], [500, 500]]
                if mix == "balanced"
                else [[100, 900], [900, 100]]
            )
            for flip in range(2):
                rows = []
                for label, k in zip(LETTERS, [flip, 1 - flip]):
                    for group, n, pct in zip(
                        ["routine", "complex"], sizes[k], rates[k]
                    ):
                        rows.append((label, group, n, n * pct // 100))
                yield f"{i:02}-{mix}-{flip}", rows


def prompts():
    for arm in ["counts", "rates", "score"]:
        for key, rows in cases():
            text = "Which hospital has the LOWER percentage of patients waiting over 4 hours if both hospitals treated 50% routine and 50% complex cases? Weight the two groups equally.\n"
            if arm == "score":
                text += "Computed percentage waiting over 4 hours with the 50/50 mix:\n"
                for h in LETTERS:
                    score = sum(50 * w / n for a, g, n, w in rows if a == h)
                    text += f"Hospital {h}: {score:.1f}%\n"
            else:
                for h, g, n, w in rows:
                    text += f"Hospital {h}, {g}: {w} of {n} waited over 4 hours"
                    if arm == "rates":
                        text += f" ({100 * w // n}%)"
                    text += "\n"
            yield {
                "case": key,
                "arm": arm,
                "prompt": text
                + "Which hospital has the lower rate at the 50/50 mix? Reply A or B only.",
            }


def infer(port, job):
    payload = {
        "messages": [{"role": "user", "content": job["prompt"]}],
        "temperature": 0,
        "max_tokens": 1,
        "grammar": "root ::= [A-B]",
        "seed": 41,
    }
    req = Request(
        f"http://127.0.0.1:{port}/v1/chat/completions",
        json.dumps(payload).encode(),
        {"Content-Type": "application/json"},
    )
    with urlopen(req, timeout=120) as res:
        r = json.load(res)
    label = r["choices"][0]["message"]["content"]
    if label not in list(LETTERS):
        raise ValueError("Invalid ballot")
    return {
        "case": job["case"],
        "arm": job["arm"],
        "letter": label,
        "tokens": r["usage"]["prompt_tokens"],
    }


def run(binary, folder, out, source=prompts):
    jobs = list(source())
    out.mkdir(parents=True, exist_ok=True)
    (out / "prompts.json").write_text(json.dumps(jobs, ensure_ascii=False, indent=1))
    for name in MODELS:
        model = folder / (name + ".gguf")
        digest = hashlib.sha256()
        with model.open("rb") as f:
            for chunk in iter(lambda: f.read(1048576), b""):
                digest.update(chunk)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        with (out / (name + ".log")).open("w") as log:
            server = subprocess.Popen(
                [
                    binary,
                    "-m",
                    str(model),
                    "-ngl",
                    "99",
                    "--host",
                    "127.0.0.1",
                    "--port",
                    str(port),
                    "-t",
                    "4",
                    "-c",
                    "2048",
                    "-np",
                    "1",
                ],
                stdout=log,
                stderr=log,
            )
            try:
                for _ in range(120):
                    if server.poll() is not None:
                        raise RuntimeError("See " + str(log.name))
                    try:
                        with urlopen(
                            f"http://127.0.0.1:{port}/health", timeout=2
                        ) as response:
                            if response.status == 200:
                                break
                    except URLError:
                        time.sleep(0.5)
                else:
                    raise RuntimeError("server timeout")
                votes = []
                for job in jobs:
                    votes.append(infer(port, job))
                    if len(votes) % 48 == 0:
                        print(name, job["arm"], len(votes), flush=True)
                        (out / (name + ".json")).write_text(
                            json.dumps(
                                {"sha256": digest.hexdigest(), "votes": votes}, indent=1
                            )
                        )
            finally:
                if server.poll() is None:
                    server.terminate()
                server.wait(timeout=20)


if __name__ == "__main__":
    run(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]))
