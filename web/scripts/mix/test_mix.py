import csv
import subprocess
import tempfile
import unittest
from pathlib import Path

from workers import combine, compute, source, verify


class Ballots(unittest.TestCase):
    def test_guard(self):
        from audit import guarded

        self.assertIsNone(guarded("BBA", "BBA"))
        self.assertEqual(guarded("ABA", "BAB"), "A")
        with self.assertRaises(ValueError):
            guarded("ABA", "BA")
        with self.assertRaises(ValueError):
            guarded("ABB", "ACC")

    def test_reversals(self):
        from audit import truth
        from experiment import cases

        self.assertEqual(len(list(cases())), 192)
        for k, rows in cases():
            pooled = min("AB", key=lambda h: sum(w for a, g, n, w in rows if h == a))
            self.assertEqual(pooled == truth(rows), "balanced" in k)
            self.assertEqual(truth(rows), "AB"[int(k[-1])])


class Mix(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.out = self.base / "result.csv"
        self.x, self.y = [self.base / g for g in ("routine", "complex")]
        compute("routine", self.x)
        compute("complex", self.y)

    def test_gate(self):
        self.x.write_text(self.x.read_text().splitlines()[0])
        with self.assertRaises(ValueError):
            combine(self.x, self.y, self.out)
        self.assertFalse(self.out.exists())

    def test_controls(self):
        self.assertFalse(verify(source, self.out))
        combine(self.x, self.y, self.out)
        self.assertTrue(verify(source, self.out))
        lines = self.out.read_text().splitlines()
        self.assertEqual(len(lines), 225)
        for text in [
            "",
            "\n".join(lines[:-1]),
            "\n".join(lines + [lines[1]]),
            "\n".join(lines).replace(lines[1], "0,0,0,tie"),
            "\n".join(lines).replace(",tie", ",A"),
        ]:
            self.out.write_text(text)
            self.assertFalse(verify(source, self.out))
        data = {}
        with source.open() as f:
            for k, h, g, n, w in list(csv.reader(f))[1:]:
                v = data.setdefault((k, h), [0, 0])
                v[0] += int(w)
                v[1] += int(n)
        with self.out.open("w") as f:
            print(lines[0], file=f)
            for line in lines[1:]:
                k, _a, _b, w = line.split(",")
                values = [round(10000 * u / n) for u, n in [data[k, "A"], data[k, "B"]]]
                print(k, *values, w, sep=",", file=f)
        self.assertFalse(verify(source, self.out))

    def test_harbor_paths(self):
        # Exercise shipped scripts using temporary paths, without a container.
        task = source.parents[1]
        for d in ["app", "tests", "logs"]:
            (self.base / d).mkdir()
        (self.base / "app/waits.csv").write_bytes(source.read_bytes())

        def local(file):
            text = (task / file).read_text()
            for d in ["app", "tests", "logs"]:
                text = text.replace("/" + d + "/", str(self.base / d) + "/")
            return text

        (self.base / "tests/check.py").write_text(local("tests/check.py"))

        def run(file):
            subprocess.run(["bash", "-c", local(file)], check=True)

        reward = self.base / "logs/verifier/reward.txt"
        run("tests/test.sh")
        self.assertEqual(reward.read_text().strip(), "0")
        run("solution/solve.sh")
        for _ in range(5):
            run("tests/test.sh")
            self.assertEqual(reward.read_text().strip(), "1")


if __name__ == "__main__":
    unittest.main()
