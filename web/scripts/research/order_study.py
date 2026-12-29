"""Record one-token choices from local llama.cpp servers or replay the frozen votes."""
import argparse
import json
import random
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.request import urlopen, Request

DATA = Path(__file__).resolve().parents[2] / "data/research/discovery"
URL = "https://datasets-server.huggingface.co/rows?dataset=allenai%2Fai2_arc&config=ARC-Challenge&split=test&offset=0&length=60"
MODELS = ["Qwen2.5-1.5B-Instruct", "SmolLM2-1.7B-Instruct"]
N = 48


def record(source, port):
    questions = [x["row"] for x in source["rows"] if len(x["row"]["choices"]["text"]) == 4][:N]
    votes = choose_all(port, [(q,s) for q in questions for s in range(4)])
    return [dict(id=q["id"],key=q["choices"]["label"].index(q["answerKey"]),
                 picks=votes[i*4:i*4+4]) for i,q in enumerate(questions)]


def choose_all(port, jobs):
    def choose(job):
        q, shift = job
        options = q["choices"]["text"]
        display = options[shift:] + options[:shift]
        prompt = q["question"] + "\n" + "\n".join(f"{k}. {v}" for k,v in zip("ABCD",display))
        prompt += "\nWhich answer is correct? Reply with one letter only."
        payload = dict(messages=[dict(role="user",content=prompt)], temperature=0,
                       max_tokens=1, grammar='root ::= [ABCD]', seed=41)
        req = Request(f"http://127.0.0.1:{port}/v1/chat/completions",
                      json.dumps(payload).encode(), {"Content-Type":"application/json"})
        with urlopen(req, timeout=120) as res:
            label = json.load(res)["choices"][0]["message"]["content"]
        if label not in list("ABCD"):
            raise ValueError(label)
        return ("ABCD".index(label) + shift) % 4
    with ThreadPoolExecutor(4) as pool:
        return list(pool.map(choose, jobs))


def summarize(runs):
    if len(runs)!=2 or any(len(rows)!=N for rows in runs):
        raise ValueError("Incomplete runs")
    if len({r["id"] for r in runs[0]})!=N:
        raise ValueError("Repeated question")
    scores = {k:dict(approved=0,wrong=0,total=4*N) for k in ["shared","rotated"]}
    paired = []
    for a,b in zip(*runs):
        if (a["id"],a["key"])!=(b["id"],b["key"]):
            raise ValueError("Different questions or answer keys")
        for row in [a,b]:
            if len(row["picks"])!=4 or any(type(x)!=int or x not in range(4) for x in row["picks"]+[row["key"]]):
                raise ValueError("Invalid choice")
        delta=0
        for offset,counts in enumerate(scores.values()):
            for i,x in enumerate(a["picks"]):
                if x==b["picks"][(i+offset)%4]:
                    counts["approved"]+=1
                    counts["wrong"]+=int(x!=a["key"])
                    delta += (1 if offset else -1)*int(x!=a["key"])
        paired.append(delta)
    rng=random.Random(41)
    bootstrap=sorted(100*sum(rng.choices(paired,k=N))/(4*N) for _ in range(10000))
    return dict(arms=scores, delta=100*sum(paired)/(4*N),
                interval=[bootstrap[250],bootstrap[9749]],
                changed=[sum(len(set(q["picks"]))>1 for q in rows) for rows in runs],
                correct=[sum(x==q["key"] for q in rows for x in q["picks"]) for rows in runs])


if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("--port",type=int)
    p.add_argument("--source",type=Path)
    p.add_argument("--combine",nargs=2,type=Path)
    args=p.parse_args()
    if args.port:
        source=json.loads(args.source.read_text()) if args.source else json.load(urlopen(URL,timeout=30))
        print(json.dumps(record(source,args.port)))
    elif args.combine:
        runs=[json.loads(path.read_text()) for path in args.combine]
        print(json.dumps(dict(source=URL,models=MODELS,runs=runs,scores=summarize(runs))))
    else:
        saved=json.loads((DATA/"order-study.json").read_text())
        result=summarize(saved["runs"])
        if result!=saved["scores"]:
            raise ValueError("Score mismatch")
        print(json.dumps(result,indent=2))
