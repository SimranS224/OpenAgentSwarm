# Which hospital has fewer long waits at the same case mix?

Each case in /app/waits.csv is a separate synthetic comparison. For each hospital,
estimate the percentage waiting over four hours if both groups were equally common.
Use the observed over4h / total within each group. Report the mean of the two
rates in integer basis points (10000 means 100%). All results are exact integers.

Write /logs/artifacts/result.csv in UTF-8 with header case,A,B,winner and one
row per case, in any order. Keep the case ID unchanged. Give A and B as integer
basis points and winner as A or B for the lower rate, or tie for equal rates.
All 224 rows must match. No extra rows or columns. Keep the file below 64 KiB.
