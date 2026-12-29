# Which Montréal ER queue grew most?

This kit records a retrospective forced-choice experiment on 19 December 2026 dates, with 17 eligible sites. It is a small public benchmark. It cannot establish real-time performance, safety, or general model ability.

## Replay the results

Unzip and run with Python 3.9 or later. No internet or weights required for scoring.

    python3 grade_noon.py recordings montreal.csv > replay.json

Compare replay.json with scores.json. Each day's picks and winners are zero-based indices in the SITES list in noon_models.py. A null answer is a deferral. A day scores one point for any site tied for the biggest increase. The baseline always chooses the site with the largest mean increase across the 85 training dates. December 12 was excluded because all 17 counts were unchanged. All other complete December dates in the snapshot were used.

## What the models saw

Every call was independent, with tools and retrieval disabled. The morning arm presents names, the date and 8 am counts, sorted from largest queue to smallest with facility ID breaking ties. The history arm also provides each hospital's mean increase from September through November, rounded to two decimals. The shuffled arm permutes those same history rows by date, using a common order across models. Only training rows supply noon information to the prompts. All prompts, choice orders and completion letters are included. The benchmark was already public, and there is no guarantee of a contamination-free evaluation.

Each model answered with one letter, A–Q. The first swarm takes a majority vote, falling back to Qwen on a three-way split, following the prior Open Swarm study. For review, each model sees the corresponding first-round votes as sorted anonymous letters including its own, then votes once more. The same majority rule is applied. There is no exchange of rationales. Pairs and unanimous panels skip days when they disagree. We report their coverage separately. These are local inference and voting experiments, not distributed deployments.

## Repeat inference

Use llama.cpp build 7070 (4dca015b7) and the matching Q4_K_M files named qwen.gguf, smol.gguf, llama.gguf. SHA-256 hashes are in the recording files. This run used Apple M4 Metal, temperature zero, seed 41, one generated token, 2048 context, one slot. Other backends may produce different choices. Model weights are not redistributed.

    python3 noon_models.py /path/to/llama-server /path/to/weights new-recordings
    python3 noon_models.py /path/to/llama-server /path/to/weights new-recordings --review
    python3 grade_noon.py new-recordings montreal.csv > new-scores.json

Data credit — Québec MSSS via https://github.com/Arephan/quebec-er-wait-times/tree/72217bbcae28008921ced10d7b5cc9777133e627 under CC BY 4.0 https://creativecommons.org/licenses/by/4.0/. Open Swarm filtered and paired the records. The CSV groups facility IDs by calendar date and matched local hours. This is a prediction of the change in queue length, not an estimate of individual waiting time.
