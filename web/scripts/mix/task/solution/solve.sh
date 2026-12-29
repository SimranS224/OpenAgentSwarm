#!/bin/bash
set -eu
mkdir -p /logs/artifacts
python3 - <<'PY'
from fractions import Fraction
import csv
scores={}
with open('/app/waits.csv') as f:
    for key,h,g,n,w in list(csv.reader(f))[1:]:
        s=scores.setdefault(key,dict(A=0,B=0))
        s[h]+=Fraction(5000*int(w),int(n))
with open('/logs/artifacts/result.csv','w',newline='') as f:
    out=csv.writer(f)
    out.writerow(['case','A','B','winner'])
    for key,s in scores.items():
        a,b=s['A'],s['B']
        out.writerow([key,a,b,'tie' if a==b else 'A' if a<b else 'B'])
PY
