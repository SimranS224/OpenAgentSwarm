"""Offline paired replay. Each recorded call participates equally in each arm."""
import hashlib
import itertools
import json
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / "data/research/consensus"


def replay(data):
    grades, decisions = data["grades"], data["decisions"]
    totals = {"shared": Counter(), "rotated": Counter()}
    by_case = {}
    first = 0
    for case, options in grades.items():
        names = list(options)
        menus = set(itertools.permutations(range(len(names))))
        answers = {}
        for prompt, rows in decisions.items():
            rows = [x for x in rows if str(x["id"]) == case]
            picks = {tuple(x["order"]): x["file"] for x in rows}
            if len(rows) != len(menus) or set(picks) != menus or not set(picks.values()) <= set(names):
                raise ValueError(f"Incomplete or invalid menu for {case}, {prompt}")
            first += sum(names[m[0]] == choice for m, choice in picks.items())
            answers[prompt] = picks
        counts = {arm: Counter() for arm in totals}
        for a, b in itertools.combinations(answers.values(), 2):
            for m in menus:
                # A cyclic shift is a bijection over the complete menu set.
                for arm, other in (("shared", m), ("rotated", m[1:] + m[:1])):
                    x, y = a[m], b[other]
                    counts[arm]["pairs"] += 1
                    counts[arm]["correct" if options[x] else "wrong"] += int(x == y)
        for arm in totals:
            totals[arm].update(counts[arm])
        by_case[case] = {"solvable": any(options.values()), **counts}
    return {"first_slot": first, "calls": sum(map(len, decisions.values())),
            "totals": totals, "cases": by_case}


if __name__ == "__main__":
    raw = (ROOT / "order.json").read_bytes()
    brief = json.loads((ROOT / "brief.json").read_text())
    if hashlib.sha256(raw).hexdigest() != brief["sha256"]:
        raise SystemExit("Unexpected pilot snapshot")
    result = replay(json.loads(raw)["data"])
    if result != json.loads((ROOT / "result.json").read_text()):
        raise SystemExit("Replay differs from recorded results")
    print(json.dumps({**brief, "pilot": result}, indent=2))
