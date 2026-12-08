#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/coverage-shard.sh. Run: make coverage-shard-test
set -uo pipefail
script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/coverage-shard.sh"
fail=0
check() { if [ "$2" != "$3" ]; then echo "FAIL: $1: got [$2], want [$3]"; fail=1; fi; }

pkgs=$'m/a\nm/b\nm/heavy\nm/c\nm/d\nm/e'

# The package named alone is shard 1, the rest are dealt round-robin over shards 2 to 3.
check "alone" "$(bash "$script" 1 3 m/heavy <<<"$pkgs")" "m/heavy"
check "second shard" "$(bash "$script" 2 3 m/heavy <<<"$pkgs" | paste -sd' ')" "m/a m/c m/e"
check "third shard" "$(bash "$script" 3 3 m/heavy <<<"$pkgs" | paste -sd' ')" "m/b m/d"

# Every package is in exactly one shard, for any number of shards.
for n in 2 3 4 5; do
  all="$(for s in $(seq 1 "$n"); do bash "$script" "$s" "$n" m/heavy <<<"$pkgs"; done | sort)"
  check "union of $n shards" "$all" "$(sort <<<"$pkgs")"
done

# Without packages that run alone, all shards share the packages.
check "no alone" "$(bash "$script" 1 2 <<<"$pkgs" | paste -sd' ')" "m/a m/heavy m/d"

# Wrong arguments are refused.
bash "$script" 0 3 </dev/null 2>/dev/null; check "shard 0" "$?" "2"
bash "$script" 4 3 </dev/null 2>/dev/null; check "shard above shards" "$?" "2"
bash "$script" 1 1 m/heavy </dev/null 2>/dev/null; check "too few shards" "$?" "2"

if [ "$fail" -ne 0 ]; then exit 1; fi
echo "coverage-shard: ok"
