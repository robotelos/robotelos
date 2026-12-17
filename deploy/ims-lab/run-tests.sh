#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
usage="usage: ims-lab-test [cx|register|access|isc|speech] [name of the run]"
mode=${1:-cx}
case "$mode" in
  cx|register|access|isc) ;;
  # The services that read its files are only in compose.speech.yaml.
  speech) [[ -n "${IMS_LAB_READY_FILE:-}" ]] || { echo "this lab was started without compose.speech.yaml" >&2; exit 2; } ;;
  *) echo "$usage" >&2; exit 2 ;;
esac
if (( $# > 2 )); then
  echo "$usage" >&2
  exit 2
fi
tests=/opt/robotelos-tests
run=$(python3 -B "$tests/robotelos_ims_lab_proof.py" /results "${2:-$(date -u +%Y%m%dT%H%M%SZ)-$mode}")
echo "evidence of this run: $run"
# The Diameter codec of PyHSS opens ../config.yaml.
cd /pyhss/services
# pipefail keeps the exit status of the proof.
python3 -B "$tests/test-ims-cx-profiles.py" /opt/ims-lab/CxDataType_Rel7.xsd "$run" "$mode" 2>&1 | tee "$run/proof.log"
