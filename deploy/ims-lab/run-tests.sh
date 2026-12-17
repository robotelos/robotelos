#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# isc: places the calls of the Go tests in ims/lab. speech: prepares the spoken call (compose.speech.yaml).
set -euo pipefail
usage="usage: ims-lab-test isc [name of the run] [-run <pattern of go test>]
       ims-lab-test speech [name of the run]"
mode=${1:-}
case "$mode" in
  # The core repeats the INVITE of a failed call, and that could satisfy the next case. So the first failure ends the run.
  isc) program=(ims-lab-calls -test.v -test.failfast) ;;
  speech)
    # The services that read its files are only in compose.speech.yaml.
    [[ -n "${IMS_LAB_READY_FILE:-}" ]] || { echo "this lab was started without compose.speech.yaml" >&2; exit 2; }
    program=(ims-lab-prepare)
    ;;
  *) echo "$usage" >&2; exit 2 ;;
esac
shift
name=$(date -u +%Y%m%dT%H%M%SZ)-$mode
if (( $# > 0 )) && [[ "$1" != -* ]]; then
  name=$1
  shift
fi
if [[ "$mode" == isc && $# == 2 && "$1" == -run ]]; then
  program+=(-test.run "$2")
  shift 2
fi
if (( $# > 0 )); then
  echo "$usage" >&2
  exit 2
fi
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
# pipefail keeps the exit status of the program.
IMS_LAB_RUN=$run "${program[@]}" 2>&1 | tee "$run/proof.log"
