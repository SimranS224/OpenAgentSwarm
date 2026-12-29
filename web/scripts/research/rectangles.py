"""Check candidates or enumerate rectangle packs invariant under a quarter turn."""
import argparse
import json
from itertools import combinations, product
from functools import lru_cache
from math import gcd
from pathlib import Path

DATA = Path(__file__).resolve().parents[2]/"data/research/rectangles"


def rotate(points,n):
    return {(n-1-y,x) for x,y in points}


def canonical(points,n):
    keys=[]
    for _ in range(4):
        keys.extend([tuple(sorted(points)),tuple(sorted((y,x) for x,y in points))])
        points=rotate(points,n)
    return min(keys)


def verify(item):
    n=item["n"]
    pts=item["points"]
    if type(n)!=int or n<2 or n%2 or not isinstance(pts,list) or len(pts)!=2*n:
        raise ValueError("Expected an even n and exactly 2n points")
    if any(not isinstance(p,list) or len(p)!=2 or any(type(x)!=int or not 0<=x<n for x in p) for p in pts):
        raise ValueError("Expected zero-based integer pairs inside the grid")
    points=set(map(tuple,pts))
    if len(points)!=2*n:
        raise ValueError("Repeated point")
    rows=[set() for _ in range(n)]
    cols=[set() for _ in range(n)]
    for x,y in points:
        rows[y].add(x)
        cols[x].add(y)
    if any(len(r)!=2 for r in rows+cols):
        raise ValueError("Each row and column needs exactly two marks")
    for a,b in cols:
        if rows[a]!=rows[b]:
            raise ValueError("A row-column cycle is longer than four")
    for x,y in points:
        seen=set()
        for u,v in points-{(x,y)}:
            dx,dy=u-x,v-y
            g=gcd(dx,dy)*(1 if (dx,dy)>(0,0) else -1)
            slope=(dx//g,dy//g)
            if slope in seen:
                raise ValueError(f"Collinear triple through {(x,y)}")
            seen.add(slope)
    return canonical(points,n)


def catalog():
    records=json.loads((DATA/"examples.json").read_text())
    known={verify(r) for r in records}
    if len(known)!=15 or len(records)!=15:
        raise ValueError("Reference count mismatch")
    return known


def straight(a,b,c):
    return (a[0]-c[0])*(b[1]-c[1])==(b[0]-c[0])*(a[1]-c[1])


def orbits(n):
    # Each rectangle uses two rows and two columns. Its rotations must be
    # identical or disjoint in BOTH projections. A complete orbit uses the
    # same index set on both axes, so choosing the first free row suffices.
    for x in combinations(range(n),2):
        for y in combinations(range(n),2):
            rect=frozenset(product(x,y))
            group=set()
            for _ in range(4):
                group.add(rect)
                rect=frozenset(rotate(rect,n))
            if tuple(product(x,y))!=min(tuple(sorted(t)) for t in group):
                continue
            pts=set().union(*group)
            indices={a for a,b in pts}
            if len(indices)!=2*len(group):
                continue
            if any(straight(*triple) for triple in combinations(pts,3)):
                continue
            yield indices,pts


def search(n,part=0,parts=1):
    if n<2 or n%2 or not 0<=part<parts:
        raise ValueError("Use even n and 0 <= part < parts")
    def bit(x,y):
        return 1 << (x*n+y)

    @lru_cache(maxsize=200000)
    def line(a,b):
        dx,dy=b[0]-a[0],b[1]-a[1]
        step=gcd(dx,dy)
        dx,dy=dx//step,dy//step
        x,y=a
        while 0<=x-dx<n and 0<=y-dy<n:
            x,y=x-dx,y-dy
        mask=0
        while 0<=x<n and 0<=y<n:
            mask |= bit(x,y)
            x,y=x+dx,y+dy
        return mask

    def blocked(pairs):
        mask=0
        for a,b in pairs:
            mask |= line(a,b)
        return mask

    starts=[[] for _ in range(n)]
    for indices,pts in orbits(n):
        starts[min(indices)].append((indices,pts,sum(bit(*p) for p in pts),
                                      blocked(combinations(sorted(pts),2))))
    found=set()
    def visit(free,chosen,used,forbidden):
        if not free:
            item=dict(n=n,points=[list(t) for t in chosen])
            found.add(verify(item))
            return
        for i,(indices,pts,mask,banned) in enumerate(starts[min(free)]):
            if not chosen and i%parts!=part:
                continue
            if forbidden & mask or used & banned or not indices<=free:
                continue
            # A new triple uses two old points or two new ones. Remember
            # cross-pair lines for future steps, once both checks pass.
            more=blocked(product(chosen,pts)) if len(free)>len(indices) else 0
            visit(free-indices,chosen|pts,used|mask,forbidden|banned|more)
    visit(set(range(n)),set(),0,0)
    return sorted(found)


if __name__=="__main__":
    p=argparse.ArgumentParser()
    group=p.add_mutually_exclusive_group()
    group.add_argument("--check",type=Path)
    group.add_argument("--search",type=int)
    p.add_argument("--part",type=int,default=0)
    p.add_argument("--parts",type=int,default=1)
    args=p.parse_args()
    try:
        known=catalog()
        if args.check:
            result=verify(json.loads(args.check.read_text()))
            print("Known pattern" if result in known else "Valid candidate outside the 15. Independent review required.")
        elif args.search is not None:
            hits=search(args.search,args.part,args.parts)
            print(json.dumps(dict(n=args.search,part=args.part,parts=args.parts,
                restriction="quarter-turn",classes=len(hits),candidates=[
                dict(n=args.search,points=k) for k in hits if k not in known])))
        else:
            print(f"Checked {len(known)} distinct reference patterns")
    except (ValueError,KeyError,TypeError,OSError) as e:
        p.error(str(e))
