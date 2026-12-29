import json
import unittest
from itertools import combinations
from rectangles import DATA,catalog,verify,search,rotate,straight

class Rectangles(unittest.TestCase):
    def test_catalog(self):
        known=catalog()
        for pts in known:
            n=len(pts)//2
            self.assertFalse(any(straight(*t) for t in combinations(pts,3)))
            self.assertIn(verify(dict(n=n,points=[[y,x] for x,y in pts])),known)

    def test_search(self):
        known=catalog()
        for n in range(2,13,2):
            expected={p for p in known if len(p)==2*n and set(p)==rotate(p,n)}
            self.assertEqual(set(search(n)),expected)
            self.assertEqual(set(search(n,0,2))|set(search(n,1,2)),expected)

    def test_rejections(self):
        for p in [[[0,0],[1,0],[0,1],[0,1]],[[0,0],[1,0],[0,1],[2,1]]]:
            with self.assertRaises(ValueError):
                verify(dict(n=2,points=p))
        with self.assertRaisesRegex(ValueError,"Collinear"):
            verify(dict(n=4,points=[[x,y] for x in range(4) for y in range(4) if x//2==y//2]))
        with self.assertRaisesRegex(ValueError,"longer"):
            verify(dict(n=4,points=[[x,(x+d)%4] for x in range(4) for d in [0,1]]))
