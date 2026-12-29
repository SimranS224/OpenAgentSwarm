"""PatientFlowBench v1. Python 3.9+, standard library only. See README.md."""
import csv
import datetime as dt
import hashlib
import json
import random
import statistics as st
import sys
from collections import defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
REV = '72217bbcae28008921ced10d7b5cc9777133e627'
SHA = '98e1fe2ccf2523594ad25e155f0e99a94c260b37366623a33fa0633d0d6368cb'
H = dt.timedelta(hours=1)
DEC = dt.datetime(2026,12,1)
END = dt.datetime(2026,12,26)


def read(path):
    if hashlib.sha256(path.read_bytes()).hexdigest() != SHA:
        raise ValueError('Wrong snapshot. Use the original er-hourly.csv in the kit.')
    data = defaultdict(dict)
    with path.open(encoding='utf8', newline='') as f:
        for row in csv.DictReader(f):
            if row['waiting']:
                series = data[row['facility_id']]
                t = dt.datetime.fromisoformat(row['ts_local'])
                if t in series:
                    raise ValueError('Duplicate facility and hour')
                series[t] = int(row['waiting'])
    return data


def examples(data):
    # Choose the held-out IDs before fitting. No per-site targets enter the fit.
    ids = sorted(data, key=lambda i: hashlib.sha256(i.encode()).digest())
    held = set(ids[::5])
    train, test = [], []
    for site in ids:
        series = data[site]
        for t, now in sorted(series.items()):
            end = t+4*H
            if site in held:
                if not DEC <= t < end < END:
                    continue
                out = test
            else:
                if end >= DEC or dt.datetime(2026,10,31,20) <= t < dt.datetime(2026,11,9):
                    continue
                out = train
            if end not in series or end-168*H not in series:
                continue
            days = [k*24*H for k in range(1,8)
                    if t-k*24*H in series and end-k*24*H in series]
            if len(days) < 5:
                continue
            before = st.mean(series[t-d] for d in days)
            after = st.mean(series[end-d] for d in days)
            out.append((site,t,now,series[end-168*H],before,after,series[end]))
    return train, test


def fit(rows):
    # Least squares through zero. Limit the transferred fraction to [0,1].
    xy = xx = 0
    for _,_,now,_,before,after,y in rows:
        xy += (now-before)*(y-after)
        xx += (now-before)**2
    return max(0,min(1,xy/xx)) if xx else 0


def validate(weights):
    if (type(weights) is not list or len(weights)!=24 or
        any(type(x) not in (int,float) or not 0 <= x <= 1 for x in weights)):
        raise ValueError('Expected a JSON array of 24 numbers between 0 and 1')
    return weights


def score(train, test, candidate=None):
    fixed = fit(train)
    weights = [fit(row for row in train if row[1].hour==hour) for hour in range(24)]
    losses = defaultdict(list)
    for site,t,now,week,before,after,y in test:
        def estimate(w):
            return max(0, after+w*(now-before))
        predictions = dict(current=now, week=week, blend=(now+week)/2, daily=after,
                           recentBlend=(now+after)/2, fixed=estimate(fixed), hourly=estimate(weights[t.hour]))
        if candidate is not None:
            predictions['candidate'] = estimate(validate(candidate)[t.hour])
        losses[site].append({k:abs(v-y) for k,v in predictions.items()})
    by_site = {site:{k:st.mean(row[k] for row in rows) for k in rows[0]}
               for site,rows in losses.items()}
    def summarize(sites):
        return {k:st.mean(by_site[i][k] for i in sites) for k in next(iter(by_site.values()))}
    def contrast(a,b):
        # Paired hospital bootstrap on the mean reduction in MAE.
        diffs = [r[a]-r[b] for r in by_site.values()]
        rng = random.Random(42)
        draws = sorted(sum(rng.choices(diffs,k=len(diffs)))/len(diffs) for _ in range(5000))
        return dict(gain=st.mean(diffs), wins=sum(v>0 for v in diffs),
                    interval=[draws[125],draws[4874]])
    return dict(revision=REV, trainSites=len({r[0] for r in train}), trainRows=len(train),
                sites=len(losses), rows=len(test), fixed=fixed, weights=weights,
                mae=summarize(list(losses)), vsBlend=contrast('blend','fixed'), vsRecent=contrast('recentBlend','fixed'),
                times=sorted({r[1].hour for r in test}), dates=len({r[1].date() for r in test}),
                vsFixed=contrast('fixed','hourly'), bySite=by_site)


if __name__ == '__main__':
    if len(sys.argv)>2:
        sys.exit('Usage: python3 forecast.py [weights.json]')
    try:
        candidate = validate(json.loads(Path(sys.argv[1]).read_text())) if len(sys.argv)==2 else None
        result = score(*examples(read(HERE/'er-hourly.csv')), candidate)
        print(json.dumps(result, indent=2, allow_nan=False))
    except (OSError, ValueError) as e:
        sys.exit(str(e))
