"""Generate Montréal challenge from the same pinned MSSS mirror as forecast.py."""
import csv, json, hashlib
from pathlib import Path
from forecast import SHA, REV

base=Path(__file__).resolve().parents[2]
path=Path(__file__).with_name("er-hourly.csv")
assert hashlib.sha256(path.read_bytes()).hexdigest()==SHA
sites={}
days={}
with path.open(encoding="utf8") as f:
    for r in csv.DictReader(f):
        date,h=r['ts_local'].split('T')
        if r['region_code']!='06' or h not in ('08:00','12:00') or not r['waiting']:
            continue
        key=r['facility_id']
        sites.setdefault(key,r['facility_name'])
        group=days.setdefault(date,{}).setdefault(h,{})
        assert key not in group
        group[key]=int(r['waiting'])
ids=sorted(sites)
full=[dict(date=date,am=[d['08:00'][i] for i in ids],noon=[d['12:00'][i] for i in ids])
      for date,d in sorted(days.items()) if all(d.get(h,{}).keys()==sites.keys() for h in ('08:00','12:00'))]
train=[day for day in full if day['date']<'2026-12-01']
test=[d for d in full[len(train):] if d['am']!=d['noon']]
def delta(d,i):return d['noon'][i]-d['am'][i]
usual=max(range(len(ids)),key=lambda i:sum(delta(day,i) for day in train))
wins=sum(delta(d,usual)==max(delta(d,i) for i in range(len(ids))) for d in test)
assert (len(ids),len(train),len(test))==(17,85,19)
print(usual,wins)
result=dict(revision=REV,names=[sites[i] for i in ids],ids=ids,training=len(train),days=test,usual=usual,wins=wins)
(base/'app/research/noon/data.json').write_text(json.dumps(result,ensure_ascii=False,indent=2)+'\n')
with (base/'public/research/flow/montreal.csv').open('w') as f:
    w=csv.writer(f)
    w.writerow(['split','date_local','facility_id','site','waiting_0800','waiting_1200'])
    for d in train+test:
        for i in ids:
            w.writerow(['train' if d in train else 'test',d['date'],i,sites[i],d['am'][ids.index(i)],d['noon'][ids.index(i)]])
