"""Trusted local arithmetic workers. Only CSV crosses the review boundary."""

import csv
import sys
from fractions import Fraction
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent / "task/tests"))
from check import verify

source = Path(__file__).resolve().parent / "task/environment/waits.csv"


def compute(group, dest):
    with source.open() as f, dest.open("w", newline="") as out:
        writer = csv.writer(out)
        for k, h, g, n, w in list(csv.reader(f))[1:]:
            if g == group:
                writer.writerow([k, h, Fraction(int(w) * 10000, int(n))])


def checked(group, path):
    with source.open() as f:
        required = {
            (k, h): (int(n), int(w))
            for k, h, g, n, w in list(csv.reader(f))[1:]
            if g == group
        }
    result = {}
    with path.open() as f:
        for k, h, p in csv.reader(f):
            n, w = required.pop((k, h))
            if int(p) * n != 10000 * w:
                raise ValueError("Incorrect subgroup rate")
            result[k, h] = int(p)
    if required:
        raise ValueError("Missing subgroup rates")
    return result


def combine(routine, complex_file, path):
    r, c = checked("routine", routine), checked("complex", complex_file)
    with path.open("w", newline="") as f:
        out = csv.writer(f)
        out.writerow(["case", "A", "B", "winner"])
        for k in sorted({i for i, h in r}, key=int):
            a, b = [(r[k, h] + c[k, h]) // 2 for h in "AB"]
            out.writerow([k, a, b, "A" if a < b else "B" if b < a else "tie"])


if __name__ == "__main__":
    op, *args = sys.argv[1:]
    paths = list(map(Path, args))
    if op == "combine":
        combine(*paths)
    elif op == "verify":
        if not verify(source, paths[0]):
            sys.exit("Invalid combined file")
    elif op.startswith("check-"):
        checked(op[6:], paths[0])
    elif op in ("routine", "complex"):
        compute(op, paths[0])
    else:
        sys.exit("Unknown operation")
