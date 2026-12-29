import csv
from pathlib import Path


def expected(source):
    data = {}
    with source.open() as f:
        for r in csv.DictReader(f):
            data.setdefault(r["case"], {}).setdefault(r["hospital"], []).append(
                (int(r["over4h"]), int(r["total"]))
            )

    def points(pair):
        (w, n), (v, m) = pair
        value, rem = divmod(5000 * (w * m + v * n), n * m)
        if rem:
            raise ValueError("Bad fixture")
        return value

    for k, h in data.items():
        a, b = points(h["A"]), points(h["B"])
        yield k, (a, b, ("tie", "A", "B")[(a < b) + 2 * (a > b)])


def verify(source, submission):
    remaining = dict(expected(source))
    if (
        not submission.is_file()
        or submission.is_symlink()
        or submission.stat().st_size >= 65536
    ):
        return False
    try:
        with submission.open(encoding="utf8", newline="") as f:
            rows = csv.reader(f, strict=True)
            if next(rows, None) != ["case", "A", "B", "winner"]:
                return False
            for k, a, b, w in rows:
                if (
                    not a.isdecimal()
                    or not b.isdecimal()
                    or remaining.pop(k, None) != (int(a), int(b), w)
                ):
                    return False
        return not remaining
    except (csv.Error, ValueError, OSError):
        return False


if __name__ == "__main__":
    print(int(verify(Path("/app/waits.csv"), Path("/logs/artifacts/result.csv"))))
