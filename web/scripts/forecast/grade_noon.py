"""Offline replay. Run python3 grade_noon.py path/to/recordings path/to/montreal.csv."""
import csv,json,sys
from collections import defaultdict
from pathlib import Path
from noon_models import prompts,review_prompts,MODELS,ARMS,LETTERS,SITES

def check(condition,jobs):
    assert jobs==json.loads((condition/'prompts.json').read_text())
    records={}
    for name in MODELS:
        rec=json.loads((condition/(name+'.json')).read_text())
        assert len(rec['votes'])==len(jobs)==57
        for j,v in zip(jobs,rec['votes']):
            assert (j['arm'],j['date'])==(v['arm'],v['date'])
            assert v['pick']==j['order'][LETTERS.index(v['letter'])]
            assert 0<v['tokens']<2048
        records[name]=rec
    return records

def evaluate(folder,source):
    jobs=list(prompts(source))
    first=check(folder,jobs)
    final=check(folder/'review',list(review_prompts(jobs,first)))
    assert all(first[m]['sha256']==final[m]['sha256'] for m in MODELS)
    raw=defaultdict(dict)
    prior=defaultdict(list)
    with source.open(encoding='utf8') as stream:
        for r in csv.DictReader(stream):
            delta=int(r['waiting_1200'])-int(r['waiting_0800'])
            site=r['facility_id']
            if r['split']=='train':prior[site].append(delta)
            else:raw[r['date_local']][site]=delta
    ids=sorted(prior)
    assert len(raw)==19 and all(len(row)==17 for row in raw.values())
    baseline=ids.index(max(ids,key=lambda i:sum(prior[i])/len(prior[i])))
    def vote(rec,i):
        a,b,c=[rec[name]['votes'][i]['pick'] for name in MODELS]
        return [a,b,c,b if b==c else a]
    result={}
    for arm in ARMS:
        days=[]
        for i,j in enumerate(jobs):
            if j['arm']!=arm:continue
            day=j['date']
            winners=[k for k,key in enumerate(ids) if raw[day][key]==max(raw[day].values())]
            a,b,c,majority=vote(first,i)
            x,y,z,review=vote(final,i)
            picks=dict(qwen=a,smol=b,llama=c,majority=majority,review=review,baseline=baseline,
                       qwenSmol=a if a==b else None,qwenLlama=a if a==c else None,
                       smolLlama=b if b==c else None,unanimous=a if a==b==c else None,
                       reviewedQwen=x,reviewedSmol=y,reviewedLlama=z)
            days.append(dict(date=day,winners=winners,picks=picks,
                             split=len({a,b,c})==3,reviewSplit=len({x,y,z})==3))
        assert len({d['date'] for d in days})==len(days)==19
        def right(d,k):return d['picks'][k] in d['winners']
        scores={k:dict(hits=sum(right(d,k) for d in days),answered=sum(d['picks'][k]!=None for d in days))
                for k in days[0]['picks']}
        result[arm]=dict(scores=scores,days=days,ties=sum(d['split'] for d in days),
                         reviewTies=sum(d['reviewSplit'] for d in days),
                         fixed=sum(not right(d,'majority') and right(d,'review') for d in days),
                         lost=sum(right(d,'majority') and not right(d,'review') for d in days))
    assert all(r['scores']['baseline']['hits']==15 for r in result.values())
    return result

if __name__=='__main__':
    print(json.dumps(evaluate(Path(sys.argv[1]),Path(sys.argv[2])),indent=2))
