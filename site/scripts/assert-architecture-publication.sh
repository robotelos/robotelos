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
metamodel_page="$public_dir/metamodel/index.html"
if [[ ! -s "$metamodel_page" ]]; then
	printf 'Metamodel reference is missing from %s\n' "$public_dir" >&2
	exit 1
fi
for required in 'CC BY-SA 4.0' 'Adapted for Robotelos' '0.7'; do
	if ! grep -Fq "$required" "$metamodel_page"; then
		printf 'Metamodel reference is missing %q in %s\n' "$required" "$metamodel_page" >&2
		exit 1
	fi
done
for anchor in type-goal rel-drivers proj-context-diagram stereotype-goal-objective rule-related-reciprocal fw-req42 anchor-req42; do
	if ! grep -Eq "id=\"?$anchor(\"|[[:space:]]|>)" "$metamodel_page"; then
		printf 'Metamodel reference is missing anchor %s in %s\n' "$anchor" "$metamodel_page" >&2
		exit 1
	fi
done
node - "$metamodel_page" <<'NODE'
const fs = require('node:fs');
const html = fs.readFileSync(process.argv[2], 'utf8');
const ids = [...html.matchAll(/\bid=(?:"([^"]+)"|'([^']+)'|([^\s>]+))/g)]
  .map((match) => match[1] || match[2] || match[3])
  .filter((id) => /^(?:type-|rel-|proj-|stereotype-|rule-|fw-|anchor-)/.test(id));
if (ids.length !== 87 || new Set(ids).size !== 87) {
  throw new Error(`metamodel HTML has ${ids.length} construct anchors and ${new Set(ids).size} unique; expected exactly 87`);
}
NODE

printf 'architecture publication allowlist passed for %s\n' "$public_dir"
