"""Grade a forecast separately from the agent packet. Never execute submissions."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path

DATA = Path(__file__).resolve().parents[2] / "data/research"
TARGET = "https://proceedings.mlr.press/v306/nowak26a.html"


def tally(data):
    grades = data["grades"]
    votes = {}
    for style, calls in data["decisions"].items():
        for call in calls:
            case, menu, choice = str(call["id"]), tuple(call["order"]), call["file"]
            group = votes.setdefault((case, menu), {})
            if style in group or choice not in grades[case]:
                raise ValueError("Invalid vote")
            group[style] = choice
    if any(set(group) != set(data["decisions"]) for group in votes.values()):
        raise ValueError("Incomplete prompts")
    results = []
    for size in range(2, len(data["decisions"]) + 1):
        counts = {case: dict(total=0, approved=0, wrong=0) for case in grades}
        for (case, _), group in votes.items():
            row = counts[case]
            for picks in itertools.combinations(group.values(), size):
                row["total"] += 1
                if len(set(picks)) == 1:
                    row["approved"] += 1
                    row["wrong"] += int(not grades[case][picks[0]])
        results.append(dict(k=size, cases=counts, **{
            key: sum(c[key] for c in counts.values()) for key in ("total", "approved", "wrong")
        }))
    return results


def replay():
    raw = (DATA / "consensus/order.json").read_bytes()
    if hashlib.sha256(raw).hexdigest() != json.loads((DATA / "consensus/brief.json").read_text())["sha256"]:
        raise ValueError("Snapshot changed")
    return tally(json.loads(raw)["data"])


def grade(track, answer):
    packet = json.loads((DATA / "discovery" / (track + ".json")).read_text())
    if not isinstance(answer, dict) or set(answer) != set(packet["response"]):
        raise ValueError("Use exactly the response fields in the packet")
    for key, value in answer.items():
        if not isinstance(value, str) or not value.strip():
            raise ValueError("Missing text for " + key)
    if track == "rediscovery":
        # Nowak et al., ICML 2026, aggregate directions reported in abstract.
        expected = dict(variance="lower", mean="lower")
        source = TARGET
    else:
        rows = replay()
        a, b = rows[0], rows[-1]
        if not min(a["approved"], b["approved"]):
            raise ValueError("Undefined conditional error rate")
        delta = b["wrong"] * a["approved"] - a["wrong"] * b["approved"]
        expected = dict(wrong_share="higher" if delta > 0 else "lower" if delta < 0 else "unchanged")
        source = packet["premises"][-1]["url"]
    if any(answer[k] not in ("higher", "lower", "unchanged") for k in expected):
        raise ValueError("Invalid forecast direction")
    return dict(id=packet["id"], source=source, expected=expected,
                matched=[k for k in expected if answer[k] == expected[k]],
                review="Pending independent assessment of reasoning, evidence and novelty")


def graph():
    nodes, edges = [], []
    for track in ("rediscovery", "discovery"):
        packet = json.loads((DATA / "discovery" / (track + ".json")).read_text())
        answer = json.loads((DATA / "discovery" / (track + "-answer.json")).read_text())
        report = grade(track, answer)
        task = packet["id"]
        nodes.extend(packet["premises"])
        nodes.append(dict(id=task, kind="question", text=packet["question"]))
        edges.extend([p["id"], "motivates", task] for p in packet["premises"])
        nodes.append(dict(id=task+"-forecast", kind="forecast", response=answer))
        nodes.append(dict(**{**report, "id":task+"-check"}, kind="direction check"))
        edges.extend([[task, "predicts", task+"-forecast"], [task+"-forecast", "graded by", task+"-check"]])
    edges.append(["selection-01-check", "same publication", "labels26"])
    rows = replay()
    a, b = rows[0], rows[-1]
    def rate(row, omit):
        removed = row["cases"].get(omit, dict(wrong=0, approved=0))
        return (row["wrong"]-removed["wrong"])/(row["approved"]-removed["approved"])
    differences = {case:round(100*(rate(b,case)-rate(a,case)),3) for case in a["cases"]}
    nodes.append(dict(id="sensitivity", kind="exploratory replay", omitted_figure_delta_pp=differences))
    edges.append(["votes-01-check", "stress tested by", "sensitivity"])
    nodes.append(dict(id="votes-02", kind="open question",
                      text="Does the effect persist with equal figure weights and independent models?"))
    edges.append(["sensitivity", "motivates", "votes-02"])
    return dict(nodes=nodes, edges=edges)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("track", choices=["rediscovery", "discovery", "replay", "graph"])
    parser.add_argument("response", nargs="?", type=Path)
    args = parser.parse_args()
    try:
        if args.track == "graph":
            print(json.dumps(graph(), indent=2))
        elif args.track == "replay":
            print(json.dumps(replay(), indent=2))
        elif args.response:
            print(json.dumps(grade(args.track, json.loads(args.response.read_text())), indent=2))
        else:
            print((DATA / "discovery" / (args.track + ".json")).read_text())
    except (ValueError, OSError) as err:
        parser.error(str(err))
