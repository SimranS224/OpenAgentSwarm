"""Run with the original visualizER checkout as the only argument. See README."""
import itertools
import json
from pathlib import Path
import subprocess
import sys

runner = Path(__file__).with_name('visualizer-replay.py')
def run(layout, gap):
    raw = subprocess.check_output([sys.executable, str(runner), sys.argv[1], layout, str(gap)])
    frames = json.loads(raw)['frames']
    starts = []
    for i, patient in enumerate([1,6,7,8,5,4,2,3,9]):
        times = []
        last = i*gap
        for j, duration in enumerate([5,3,10,1]):
            active = [t for a,b in zip(frames,frames[1:]) if patient in a['states'][j]['active']
                      for t in range(a['time'],b['time'])]
            assert len(active)==duration and active[0]>=last
            assert active == list(range(active[0],active[0]+duration))
            times.append(active[0])
            last = active[0]+duration
        starts.append(times)
    wait = sum((b['time']-a['time'])*sum(len(s['waiting']) for s in a['states'])
               for a,b in zip(frames,frames[1:]))
    assert wait==sum(t[-1]+1-i*gap-19 for i,t in enumerate(starts))
    return starts

keys=[''.join(map(str,c)) for c in itertools.product(range(1,6),repeat=4) if sum(c)==8]
assert len(keys)==35
print(json.dumps([{key:run(key,gap) for key in keys} for gap in (0,5)],separators=(',',':')))
