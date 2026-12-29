import csv
import random

from experiment import cases

rng = random.Random(973)
rows = [r for _, r in cases()]
# Extra crossover and exact tie controls. Group denominators differ.
for i in range(32):
    a, b = rng.randint(10, 30), rng.randint(40, 65)
    d, e = rng.randint(1, 9), rng.choice([-1, 0, 0, 1])
    group = []
    for h, ps in [("A", [a, b]), ("B", [a + d, b - d + e])]:
        for g, p in zip(["routine", "complex"], ps):
            n = 100 * rng.randint(1, 12)
            group.append((h, g, n, n * p // 100))
    rows.append(group)
rng.shuffle(rows)
data = [(i, *r) for i, table in enumerate(rows) for r in table]
rng.shuffle(data)
with open("task/environment/waits.csv", "w", newline="") as f:
    w = csv.writer(f, lineterminator="\n")
    w.writerow(["case", "hospital", "group", "total", "over4h"])
    w.writerows(data)
