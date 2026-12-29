"""Three blinded one-letter predictions per item, plus offline paired scoring."""
import argparse
import json
import random
from math import comb
from pathlib import Path
from urllib.request import urlopen
from order_study import DATA, MODELS, URL, choose_all

SOURCE = URL.split("&offset=")[0] + "&offset=200&length=100"
NAMES = MODELS + ["Llama-3.2-1B-Instruct"]
COUNT = 100


def collect(source, port):
    questions = [x["row"] for x in source["rows"]]
    if len(questions)!=COUNT or any(len(q["choices"]["text"])!=4 for q in questions):
        raise ValueError("Expected 100 four-choice questions")
    shifts = list(range(4))*25
    random.Random(41).shuffle(shifts)
    votes = choose_all(port, list(zip(questions, shifts)))
    return [dict(id=q["id"],key=q["choices"]["label"].index(q["answerKey"]),shift=s,pick=v)
            for q,s,v in zip(questions,shifts,votes)]


def evaluate(runs):
    if len(runs)!=3 or any(len(run)!=COUNT for run in runs):
        raise ValueError("Expected three complete runs")
    if len({r["id"] for r in runs[0]})!=COUNT:
        raise ValueError("Duplicate question")
    previous = json.loads((DATA/"order-study.json").read_text())
    if {r["id"] for r in previous["runs"][0]} & {r["id"] for r in runs[0]}:
        raise ValueError("Overlap with previous study")
    shifts = list(range(4))*25
    random.Random(41).shuffle(shifts)
    scores = {name:dict(right=0,wrong=0,deferred=0) for name in
              NAMES+["Majority","Qwen + SmolLM2","Qwen + Llama","SmolLM2 + Llama","Unanimous"]}
    fixed = broken = ties = 0
    for i,rows in enumerate(zip(*runs)):
        if len({(r["id"],r["shift"],r["key"]) for r in rows})!=1 or rows[0]["shift"]!=shifts[i]:
            raise ValueError("Mismatched menus")
        key = rows[0]["key"]
        a,b,c = [r["pick"] for r in rows]
        if any(type(x)!=int or x not in range(4) for x in (a,b,c,key)):
            raise ValueError("Invalid choice")
        majority = b if b==c else a
        ties += len({a,b,c})==3
        fixed += majority==key and a!=key
        broken += majority!=key and a==key
        choices = [a,b,c,majority,a if a==b else None,a if a==c else None,
                   b if b==c else None,a if a==b==c else None]
        for count, choice in zip(scores.values(),choices):
            count["deferred" if choice is None else "right" if choice==key else "wrong"]+=1
    n = fixed+broken
    p = min(1,2*sum(comb(n,i) for i in range(min(fixed,broken)+1))/2**n)
    return dict(scores=scores, fixed=fixed, broken=broken, ties=ties, paired_p=p)


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    group=parser.add_mutually_exclusive_group()
    group.add_argument("--port",type=int)
    group.add_argument("--combine",nargs=3,type=Path)
    parser.add_argument("--source",type=Path)
    args=parser.parse_args()
    if args.port:
        source=json.loads(args.source.read_text()) if args.source else json.load(urlopen(SOURCE,timeout=30))
        print(json.dumps(collect(source,args.port)))
    elif args.combine:
        runs=[json.loads(file.read_text()) for file in args.combine]
        print(json.dumps(dict(source=SOURCE,models=NAMES,runs=runs,result=evaluate(runs))))
    else:
        saved=json.loads((DATA/"reviewers.json").read_text())
        if saved["models"]!=NAMES or evaluate(saved["runs"])!=saved["result"]:
            raise ValueError("Replay mismatch")
        print(json.dumps(saved["result"],indent=2))
