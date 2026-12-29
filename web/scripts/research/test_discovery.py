import json
import unittest
from discovery import DATA, TARGET, graph, grade, replay, tally


class DiscoveryTests(unittest.TestCase):
    def test_cutoff(self):
        raw = (DATA / "discovery/rediscovery.json").read_text()
        packet = json.loads(raw)
        self.assertNotIn(TARGET, raw)
        self.assertNotIn("nowak", raw.lower())
        self.assertTrue(all(p["year"] <= int(packet["cutoff"][:4]) for p in packet["premises"]))

    def test_grading(self):
        report = grade("rediscovery", dict(variance="lower", mean="unchanged", reason="example", test="example"))
        self.assertEqual(report["matched"], ["variance"])
        with self.assertRaises(ValueError):
            grade("discovery", {})
        with self.assertRaises(ValueError):
            grade("discovery", dict(wrong_share="maybe", reason="x", alternative="x", test="x"))

    def test_graph(self):
        evidence = graph()
        self.assertEqual(evidence, json.loads((DATA / "discovery/graph.json").read_text()))
        nodes = {node["id"]:node for node in evidence["nodes"]}
        for start, _, end in evidence["edges"]:
            self.assertIn(start, nodes)
            self.assertIn(end, nodes)
        self.assertLess(nodes["sensitivity"]["omitted_figure_delta_pp"]["839"], 0)

    def test_votes(self):
        rows = replay()
        self.assertEqual(rows, json.loads((DATA / "discovery/results.json").read_text()))
        self.assertEqual([(r["wrong"], r["approved"]) for r in rows],
                         [(160,230),(210,300),(155,220),(61,86),(10,14)])
        data = json.loads((DATA / "consensus/order.json").read_text())["data"]
        data["decisions"]["index"].reverse()
        self.assertEqual(tally(data), rows)
        data["decisions"]["index"].pop()
        with self.assertRaises(ValueError):
            tally(data)
