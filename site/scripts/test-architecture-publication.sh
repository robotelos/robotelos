#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
check_script="$script_dir/assert-architecture-publication.sh"
fixture_root=$(mktemp -d)
trap 'rm -rf "$fixture_root"' EXIT
inventory="$fixture_root/legacy-public-inventory.tsv"
cat > "$inventory" <<'TSV'
public_route_custom_domain	artifact_path
/page/goals/goal-example/	page/goals/goal-example/index.html
/functional-requirements/fr-example/	functional-requirements/fr-example/index.html
TSV

add_metamodel_fixture() {
	local page="$1/metamodel/index.html"
	mkdir -p "$(dirname -- "$page")"
	cat > "$page" <<'HTML'
Systems42 metamodel 0.7. CC BY-SA 4.0. Adapted for Robotelos.
id="type-goal" id="rel-drivers" id="proj-context-diagram"
id="stereotype-goal-objective" id="rule-related-reciprocal"
id="fw-req42" id="anchor-req42"
HTML
	for index in $(seq 1 80); do
		printf 'id="type-fixture-%s"\n' "$index" >> "$page"
	done
}

allowed="$fixture_root/allowed"
mkdir -p "$allowed/page/goals" "$allowed/functional-requirements" "$allowed/req42"
mkdir -p "$allowed/page/goals/goal-example" "$allowed/functional-requirements/fr-example"
printf 'goals' > "$allowed/page/goals/goal-example/index.html"
printf 'requirements' > "$allowed/functional-requirements/fr-example/index.html"
printf 'req42' > "$allowed/req42/index.html"
add_metamodel_fixture "$allowed"
bash "$check_script" "$allowed" "$inventory"

new_page="$fixture_root/new-page"
cp -a "$allowed" "$new_page"
mkdir -p "$new_page/functional-requirements/FR-999-written-here" "$fixture_root/wiki/functional-requirements"
printf 'requirements' > "$new_page/functional-requirements/FR-999-written-here/index.html"
if bash "$check_script" "$new_page" "$inventory" "$fixture_root/wiki" >/dev/null 2>&1; then
	printf 'publication check accepted a route without a wiki page\n' >&2
	exit 1
fi
touch "$fixture_root/wiki/functional-requirements/FR-999-written-here.md"
bash "$check_script" "$new_page" "$inventory" "$fixture_root/wiki"

unreviewed_route="$fixture_root/unreviewed-route"
cp -a "$allowed" "$unreviewed_route"
mkdir -p "$unreviewed_route/page/goals/unreviewed-goal"
printf 'unreviewed' > "$unreviewed_route/page/goals/unreviewed-goal/index.html"
if bash "$check_script" "$unreviewed_route" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted an unreviewed goal route\n' >&2
	exit 1
fi

standalone_html="$fixture_root/standalone-unreviewed-html"
cp -a "$allowed" "$standalone_html"
printf 'unreviewed page' > "$standalone_html/page/goals/GOAL-999-unreviewed.html"
if bash "$check_script" "$standalone_html" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted a standalone unreviewed HTML file\n' >&2
	exit 1
fi

nested_html="$fixture_root/nested-unreviewed-html"
cp -a "$allowed" "$nested_html"
mkdir -p "$nested_html/functional-requirements/private-detail/nested"
printf 'unreviewed page' > "$nested_html/functional-requirements/private-detail/nested/index.html"
if bash "$check_script" "$nested_html" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted a nested unreviewed HTML file\n' >&2
	exit 1
fi

alternate_html="$fixture_root/alternate-html-suffixes"
cp -a "$allowed" "$alternate_html"
printf 'unreviewed page' > "$alternate_html/page/goals/GOAL-999-unreviewed.HTML"
printf 'unreviewed page' > "$alternate_html/functional-requirements/FR-999-unreviewed.htm"
if bash "$check_script" "$alternate_html" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted unreviewed alternate HTML suffixes\n' >&2
	exit 1
fi

missing_reviewed_route="$fixture_root/missing-reviewed-route"
cp -a "$allowed" "$missing_reviewed_route"
rm -rf "$missing_reviewed_route/functional-requirements/fr-example"
if bash "$check_script" "$missing_reviewed_route" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted a missing reviewed requirement route\n' >&2
	exit 1
fi

for private_path in raw _system .agents .claude architecture/arc .obsidian docs/.obsidian/plugins/terminal/main.js; do
	fixture="$fixture_root/fixture-${private_path//\//-}"
	mkdir -p "$fixture/page/goals" "$fixture/functional-requirements" "$fixture/req42" "$(dirname -- "$fixture/$private_path")"
	mkdir -p "$fixture/page/goals/goal-example" "$fixture/functional-requirements/fr-example"
	printf 'goals' > "$fixture/page/goals/goal-example/index.html"
	printf 'requirements' > "$fixture/functional-requirements/fr-example/index.html"
	printf 'req42' > "$fixture/req42/index.html"
	add_metamodel_fixture "$fixture"
	touch "$fixture/$private_path"
	if bash "$check_script" "$fixture" "$inventory" >/dev/null 2>&1; then
		printf 'publication check accepted forbidden path: %s\n' "$private_path" >&2
		exit 1
	fi
done

nested_leak="$fixture_root/nested-leak"
mkdir -p "$nested_leak/page/goals/goal-example" "$nested_leak/functional-requirements/fr-example" "$nested_leak/req42" "$nested_leak/docs/architecture/arc/raw/sources"
printf 'goals' > "$nested_leak/page/goals/goal-example/index.html"
printf 'requirements' > "$nested_leak/functional-requirements/fr-example/index.html"
printf 'req42' > "$nested_leak/req42/index.html"
add_metamodel_fixture "$nested_leak"
touch "$nested_leak/docs/architecture/arc/raw/sources/SRC-001-secret.md" "$nested_leak/docs/AGENTS.md"
if bash "$check_script" "$nested_leak" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted nested private sources or AGENTS.md\n' >&2
	exit 1
fi

symlink_leak="$fixture_root/symlink-leak"
mkdir -p "$symlink_leak/page/goals/goal-example" "$symlink_leak/functional-requirements/fr-example" "$symlink_leak/req42"
printf 'goals' > "$symlink_leak/page/goals/goal-example/index.html"
printf 'requirements' > "$symlink_leak/functional-requirements/fr-example/index.html"
printf 'req42' > "$symlink_leak/req42/index.html"
add_metamodel_fixture "$symlink_leak"
ln -s "$nested_leak/docs/architecture/arc/raw/sources/SRC-001-secret.md" "$symlink_leak/source-link"
if bash "$check_script" "$symlink_leak" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted an output symlink\n' >&2
	exit 1
fi

renamed_source="$fixture_root/renamed-source"
mkdir -p "$renamed_source/page/goals/goal-example" "$renamed_source/functional-requirements/fr-example" "$renamed_source/req42" "$renamed_source/source/SRC-001-private-origin"
printf 'goals' > "$renamed_source/page/goals/goal-example/index.html"
printf 'requirements' > "$renamed_source/functional-requirements/fr-example/index.html"
printf 'req42' > "$renamed_source/req42/index.html"
add_metamodel_fixture "$renamed_source"
printf 'private source' > "$renamed_source/source/SRC-001-private-origin/index.html"
if bash "$check_script" "$renamed_source" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted a renamed raw-source route\n' >&2
	exit 1
fi

root_symlink="$fixture_root/root-symlink"
ln -s "$nested_leak" "$root_symlink"
if bash "$check_script" "$root_symlink" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted a symlinked public root\n' >&2
	exit 1
fi

missing_routes="$fixture_root/missing-routes"
mkdir -p "$missing_routes/page/goals"
if bash "$check_script" "$missing_routes" "$inventory" >/dev/null 2>&1; then
	printf 'publication check accepted missing functional-requirement routes\n' >&2
	exit 1
fi

printf 'architecture publication checks rejected forbidden output fixtures\n'
