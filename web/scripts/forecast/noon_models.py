"""Local inference only. Pass a llama.cpp server binary and directory of three GGUFs."""
import csv, hashlib, json, random, socket, subprocess, sys, time
from pathlib import Path
from statistics import mean
from urllib.request import Request,urlopen
from urllib.error import URLError

HERE=Path(__file__).resolve().parent
DATA=HERE/"montreal.csv" if (HERE/"montreal.csv").exists() else HERE.parents[1]/"public/research/flow/montreal.csv"
LETTERS='ABCDEFGHIJKLMNOPQ'
MODELS=['qwen','smol','llama']
ARMS=['morning','history','shuffled']
SITES=["Maisonneuve-Rosemont","Verdun","Sainte-Justine","Montréal Children’s","Royal Victoria","LaSalle","Lakeshore","Lachine","Douglas","Mental Health Institute","Santa Cabrini","CHUM","Notre-Dame","Cardiology Institute","Montréal General","St. Mary’s","Jewish General"]

def prompts(source):
    train={}
    morning={}
    with source.open(encoding='utf8') as stream:
        for r in csv.DictReader(stream):
            site=r['facility_id']
            if r['split']=='train':
                assert r['date_local']<'2026-12-01'
                train.setdefault(site,[]).append(int(r['waiting_1200'])-int(r['waiting_0800']))
            else:
                morning.setdefault(r['date_local'],{})[site]=int(r['waiting_0800'])
    ids=sorted(train)
    assert len(ids)==17 and len(morning)==19 and all(len(t)==85 for t in train.values())
    for arm in ARMS:
        for i,(date,counts) in enumerate(sorted(morning.items())):
            order=sorted(range(17),key=lambda j:-counts[ids[j]])
            if arm=='shuffled':
                random.Random(41+i).shuffle(order)
            text="At 8 am in Montréal, predict which ER will have the largest increase in people waiting by noon (noon count minus 8 am count). Choose one site.\n"
            text+="Date: "+date+". Columns: site | 8 am waiting"
            if arm!='morning':
                text+=" | average increase from 8 am to noon over 85 earlier mornings"
            text+="\n"
            for label,j in zip(LETTERS,order):
                site=ids[j]
                text+=f'{label}. {SITES[j]} | {counts[site]}'
                if arm!='morning':
                    text+=f' | {mean(train[site]):+.2f}'
                text+='\n'
            text+="Which ER will have the largest increase? Reply with the letter only."
            yield dict(arm=arm,date=date,order=order,prompt=text)

def infer(port,job):
    payload=dict(messages=[dict(role='user',content=job['prompt'])],temperature=0,
                 max_tokens=1,grammar='root ::= [A-Q]',seed=41)
    req=Request(f'http://127.0.0.1:{port}/v1/chat/completions',
                json.dumps(payload).encode(),{'Content-Type':'application/json'})
    with urlopen(req,timeout=120) as res:
        r=json.load(res)
    label=r['choices'][0]['message']['content']
    assert label in list(LETTERS)
    return dict(date=job['date'],arm=job['arm'],letter=label,pick=job['order'][LETTERS.index(label)],
                tokens=r['usage']['prompt_tokens'])

def review_prompts(jobs,first):
    for i,job in enumerate(jobs):
        votes=[first[name]['votes'][i] for name in MODELS]
        assert all(v['date']==job['date'] and v['arm']==job['arm'] for v in votes)
        ballot=", ".join(sorted(v['letter'] for v in votes))
        yield dict(job,prompt=job['prompt'].split('Which ER will')[0]+
            f"Three models independently voted for these choices: {ballot}. "+
            "These are guesses, not outcomes. Reconsider the table and the votes. "+
            "Which ER will have the largest increase? Reply with the letter only.")

def run(binary,folder,out,review=False):
    jobs=list(prompts(DATA))
    out.mkdir(exist_ok=True)
    if review:
        first={name:json.loads((out/(name+'.json')).read_text()) for name in MODELS}
        jobs=list(review_prompts(jobs,first))
        out=out/'review'
        out.mkdir(exist_ok=True)
    (out/'prompts.json').write_text(json.dumps(jobs,ensure_ascii=False,indent=1))
    for name in MODELS:
        model=folder/(name+'.gguf')
        digest=hashlib.sha256()
        with model.open('rb') as f:
            for chunk in iter(lambda:f.read(1048576),b''):digest.update(chunk)
        with socket.socket() as sock:
            sock.bind(('127.0.0.1',0))
            port=sock.getsockname()[1]
        with (out/(name+'.log')).open('w') as log:
            server=subprocess.Popen([binary,'-m',str(model),'-ngl','99','--host','127.0.0.1','--port',str(port),'-t','4','-c','2048','-np','1'],stdout=log,stderr=log)
            try:
                for _ in range(120):
                    if server.poll() is not None: raise RuntimeError('See '+str(log.name))
                    try:
                        with urlopen(f'http://127.0.0.1:{port}/health',timeout=2) as response:
                            if response.status==200:break
                    except URLError:time.sleep(.5)
                else:raise RuntimeError('server timeout')
                votes=[]
                for job in jobs:
                    votes.append(infer(port,job))
                    if len(votes)%19==0:
                        print(name,job['arm'],len(votes),flush=True)
                        (out/(name+'.json')).write_text(json.dumps(dict(sha256=digest.hexdigest(),votes=votes),indent=1))
            finally:
                if server.poll() is None:server.terminate()
                server.wait(timeout=20)

if __name__=='__main__':run(sys.argv[1],Path(sys.argv[2]),Path(sys.argv[3]),"--review" in sys.argv)
