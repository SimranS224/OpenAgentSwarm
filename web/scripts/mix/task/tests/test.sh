#!/bin/bash
set -eu
mkdir -p /logs/verifier
python3 -I /tests/check.py > /logs/verifier/reward.txt
