#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Prints the packages of one coverage shard, one per line. The package list comes on standard input (go list
# output); usage: go list ./... | scripts/coverage-shard.sh SHARD SHARDS [ALONE...]
#
# CI runs the coverage tests in SHARDS parallel jobs (ci.yml, job coverage-tests) instead of one: the tests of all
# packages add up to more than an hour of CPU time, and one runner took up to 53 minutes. Each package named in
# ALONE gets a shard of its own, in order, starting with shard 1 (runtime/internal/suites/scenarios, the slowest
# package, runs alone); the other packages are dealt round-robin over the remaining shards, so the split is
# stable and needs no timings. Every package is in exactly one shard (scripts/coverage-shard_test.sh).
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "usage: go list ./... | $0 SHARD SHARDS [ALONE...]" >&2
  exit 2
fi
shard="$1"
shards="$2"
shift 2
alone=("$@")
case "$shard$shards" in *[!0-9]*) echo "SHARD and SHARDS must be whole numbers" >&2; exit 2 ;; esac
if [ "$shard" -lt 1 ] || [ "$shard" -gt "$shards" ]; then
  echo "SHARD must be between 1 and SHARDS" >&2
  exit 2
fi
if [ "${#alone[@]}" -ge "$shards" ]; then
  echo "need more shards than packages that run alone" >&2
  exit 2
fi

rest=$((shards - ${#alone[@]}))
i=0
while IFS= read -r pkg; do
  [ -n "$pkg" ] || continue
  own=0
  for a in ${alone[@]+"${alone[@]}"}; do
    if [ "$pkg" = "$a" ]; then own=1; fi
  done
  if [ "$own" -eq 1 ]; then
    continue
  fi
  if [ $((i % rest + ${#alone[@]} + 1)) -eq "$shard" ]; then
    echo "$pkg"
  fi
  i=$((i + 1))
done
if [ "$shard" -le "${#alone[@]}" ]; then
  echo "${alone[$((shard - 1))]}"
fi
