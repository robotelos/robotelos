#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
usage="usage: ims-lab-test [cx|register|access|isc|speech] [name of the run]
       ims-lab-test go [name of the run] [-run <pattern of go test>]"
mode=${1:-cx}
(( $# == 0 )) || shift
case "$mode" in
  cx|register|access|isc|go) ;;
  # The services that read its files are only in compose.speech.yaml.
  speech) [[ -n "${IMS_LAB_READY_FILE:-}" ]] || { echo "this lab was started without compose.speech.yaml" >&2; exit 2; } ;;
  *) echo "$usage" >&2; exit 2 ;;
esac
name=$(date -u +%Y%m%dT%H%M%SZ)-$mode
if (( $# > 0 )) && [[ "$1" != -* ]]; then
  name=$1
  shift
fi
pattern='^(TestCalls|TestRegistrationThroughTheICSCF)$'
if [[ "$mode" == go && $# == 2 && "$1" == -run ]]; then
  pattern=$2
  shift 2
fi
if (( $# > 0 )); then
  echo "$usage" >&2
  exit 2
fi
tests=/opt/robotelos-tests
if [[ ! "$name" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
  echo "'$name' cannot be the name of a run: use letters, digits, dot, underscore and hyphen" >&2
  exit 1
fi
run=/results/$name
# An old file must not pass as evidence of a new run.
if [[ -e "$run" ]]; then
  echo "$run exists already: every run needs a directory of its own" >&2
  exit 1
fi
mkdir "$run"
echo "evidence of this run: $run"
# In these commands pipefail keeps the exit status of the program.
if [[ "$mode" == go ]]; then
  # The core repeats the INVITE of a failed call, and that could satisfy the next case. So the first failure ends the run.
  IMS_LAB_RUN=$run ims-lab-calls -test.v -test.failfast -test.run "$pattern" 2>&1 | tee "$run/proof.log"
  exit
fi
if [[ "$mode" == speech ]]; then
  IMS_LAB_RUN=$run ims-lab-prepare 2>&1 | tee "$run/proof.log"
  exit
fi
# The Diameter codec of PyHSS opens ../config.yaml.
cd /pyhss/services
python3 -B "$tests/test-ims-cx-profiles.py" /opt/ims-lab/CxDataType_Rel7.xsd "$run" "$mode" 2>&1 | tee "$run/proof.log"
