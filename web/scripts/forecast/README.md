# PatientFlowBench 1 · Québec queue forecast

Predict the number waiting four hours after a recorded snapshot. These are aggregate counts. The publication delay is unknown for individual snapshots, so the usable lead time could be shorter. This is a retrospective forecasting exercise, not a test of clinical care or of routing interventions.

## Run offline

Use Python 3.9 or newer. No dependencies or network access are needed after unzipping.

    python3 forecast.py > replay.json
    python3 forecast.py weights.json > candidate.json
    python3 -m unittest test_forecast

Compare mae.candidate with mae.fixed. Smaller is better. bySite contains hospital-level errors. Edit weights.json to supply 24 numbers in [0,1] indexed by local forecast origin hour, starting at midnight. The starter file repeats the fitted constant. The grader accepts only data. It recomputes the scores and checks the original CSV hash. Submit the weights, development method, per-site changes and limitations. The test is public and exploratory. Freeze the model before inspecting test errors and disclose any tuning on those errors. Independent validation needs fresh data.

## Split and target

Sort the 109 facility IDs with any nonmissing waiting value by SHA-256 of the UTF-8 ID. Reserve indices 0,5,10,... for evaluation. Fit on the other facilities with targets before December 2026. Skip origin hours from Oct 31 at 20:00 through Nov 8 inclusive to avoid the local clock change and lookback ambiguity. Test on reserved hospitals with both origin and target in December 1–25 inclusive. Test hospitals provide historical features, never training examples. The earlier full-panel pilot included these dates. This split tests transfer, not blind validation.

Use exact local timestamp matches. Require observed current, target and previous-week target counts, and at least five of seven preceding days with both matching clock hours. Never fill gaps with zero. Test origins span 07:00–19:00 on 23 dates. Missingness limits generalization. All methods use the same eligible rows.

## Reference models

A and B are each site's means at the current and target hours on those paired days. Predict max(0, B + w × (current − A)). Fit w by pooled least squares through zero on training residuals and clip to [0,1]. Hourly fits a separate w for each origin hour. This is a simple seasonal residual model, with no claim of algorithmic novelty.

Current repeats the current count. Week repeats the target hour seven days ago. Blend averages current and week. Daily predicts B. RecentBlend averages current and B. Compute mean absolute error at each hospital, then average hospitals equally. Intervals use 5,000 paired bootstrap draws of hospitals with replacement and seed 42. They describe variation across hospitals conditional on these dates. Shared shocks and temporal uncertainty are not captured.

## Data credit

Source — Québec Ministère de la Santé et des Services sociaux, [hourly emergency data](https://www.donneesquebec.ca/recherche/dataset/fichier-horaire-des-donnees-de-la-situation-a-l-urgence), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
Hourly snapshots assembled and reformatted by [Arephan and Boussole Santé](https://github.com/Arephan/quebec-er-wait-times/tree/72217bbcae28008921ced10d7b5cc9777133e627). The file er-hourly.csv is unchanged from that revision. Open Swarm computed the split and analyses. No endorsement is implied.
