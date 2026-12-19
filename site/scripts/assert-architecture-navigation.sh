#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

base_path=${1:?usage: assert-architecture-navigation.sh /base-path/}
if [[ $base_path != /*/ ]]; then
  printf 'base path must begin and end with /: %s\n' "$base_path" >&2
  exit 2
fi

page=public/docs/index.html
for route in goals/ req42/functional-requirements/; do
  expected="href=${base_path}${route}"
  if ! grep -Fq -- "$expected" "$page"; then
    printf 'navigation link %s is missing from %s\n' "$expected" "$page" >&2
    exit 1
  fi
  duplicated="href=${base_path%/}${base_path}${route}"
  if grep -Fq -- "$duplicated" "$page"; then
    printf 'navigation link has a duplicated base path: %s\n' "$duplicated" >&2
    exit 1
  fi
done
