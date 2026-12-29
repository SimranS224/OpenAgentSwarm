# PatientFlowBench · Service capacity experiment

The JSON contains two arrays of results indexed by layout code, first for simultaneous arrivals, then for five-minute spacing. Each digit gives parallel service slots at reception, triage, doctor and X-ray respectively. Each row is one patient's service start minutes in the same station order. Patient IDs follow the original CSV order 1, 6, 7, 8, 5, 4, 2, 3, 9. Service durations are 5, 3, 10, 1. Subtract arrival time and 19 from X-ray completion to obtain each wait.

Use an isolated Python environment with Flask and numpy. Check out ER-Visualizer/Visualizer at revision 7aa0f88b91dce04b3811e4fe8d6cfa5004579c77. Run the following beside the included scripts.

    python3 visualizer-study.py /path/to/Visualizer > replay.json

The script launches each configuration in a fresh process, uses development mode, checks every service duration, and reconciles total waiting with the queue integral. The serial route removes the direct triage to X-ray edge. To recreate the original branching replay instead, run visualizer-replay.py with only the checkout path.

The scenarios are illustrative. Identical service durations, tie ordering, and abstract capacity units do not represent real staffing constraints. These results do not support clinical decisions. The underlying sample and engine are from https://github.com/ER-Visualizer/Visualizer under the included MIT license.
