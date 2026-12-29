import unittest
import json
from order_study import DATA, N, summarize


class OrderStudy(unittest.TestCase):
    def test_replay(self):
        sample=json.loads((DATA/"order-study.json").read_text())
        self.assertEqual(summarize(sample["runs"]),sample["scores"])
        sample["runs"][1][0]["id"]="mismatched"
        with self.assertRaises(ValueError):
            summarize(sample["runs"])

    def test_always_first(self):
        rows=[dict(id=str(i),key=0,picks=[0,1,2,3]) for i in range(N)]
        scores=summarize([rows,rows])
        self.assertEqual(scores["arms"]["rotated"]["approved"],0)
        self.assertEqual(scores["arms"]["shared"]["wrong"],3*N)
        self.assertEqual(scores["interval"],[-75,-75])


class ThirdVoter(unittest.TestCase):
    def test_replay_and_menu_check(self):
        from reviewers import evaluate
        data=json.loads((DATA/"reviewers.json").read_text())
        self.assertEqual(evaluate(data["runs"]),data["result"])
        data["runs"][1][0]["shift"]+=1
        with self.assertRaises(ValueError):
            evaluate(data["runs"])

    def test_tie_and_override(self):
        from reviewers import evaluate
        runs=json.loads((DATA/"reviewers.json").read_text())["runs"]
        for k,run in enumerate(runs):
            for row in run:
                row.update(key=0,pick=k)
        runs[2][0]["pick"]=1
        result=evaluate(runs)
        self.assertEqual((result["ties"],result["broken"],result["fixed"]),(99,1,0))
        self.assertEqual(result["scores"]["Majority"]["right"],99)
        self.assertEqual(result["scores"]["Unanimous"]["deferred"],100)
