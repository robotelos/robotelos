#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

public_dir=${1:-public}
if [[ -L "$public_dir" || ! -d "$public_dir" ]]; then
	printf 'Hugo output directory not found: %s\n' "$public_dir" >&2
	exit 1
fi

while IFS= read -r -d '' emitted_path; do
	relative_path=${emitted_path#"$public_dir"/}
	if [[ -L "$emitted_path" || "/$relative_path/" == *"/raw/"* || "/$relative_path/" == *"/_system/"* || "/$relative_path/" == *"/.agents/"* || "/$relative_path/" == *"/.claude/"* || "/$relative_path/" == *"/.obsidian/"* || "/$relative_path/" == *"/architecture/arc/"* || "${relative_path##*/}" == "AGENTS.md" || "$relative_path" =~ (^|/)SRC-[0-9]{3}(-|/|\.|$) ]]; then
		printf 'private architecture source appeared in public output: %s\n' "$relative_path" >&2
		exit 1
	fi
done < <(find "$public_dir" -mindepth 1 -print0)

if [[ ! -d "$public_dir/page/goals" || -z "$(find "$public_dir/page/goals" -type f -name index.html -print -quit)" || ! -d "$public_dir/functional-requirements" || -z "$(find "$public_dir/functional-requirements" -type f -name index.html -print -quit)" ]]; then
	printf 'public goal and functional-requirement pages are missing from %s\n' "$public_dir" >&2
	exit 1
fi
if [[ ! -s "$public_dir/req42/index.html" ]]; then
	printf 'Requirements landing page is missing from %s\n' "$public_dir" >&2
	exit 1
fi

printf 'architecture publication allowlist passed for %s\n' "$public_dir"
