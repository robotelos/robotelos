#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

public_dir=${1:-public}
inventory=${2:-"$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)/architecture/legacy-public-inventory.tsv"}
if [[ -L "$public_dir" || ! -d "$public_dir" ]]; then
	printf 'Hugo output directory not found: %s\n' "$public_dir" >&2
	exit 1
fi
if [[ ! -f "$inventory" || -L "$inventory" ]]; then
	printf 'legacy public route inventory not found: %s\n' "$inventory" >&2
	exit 1
fi

while IFS= read -r -d '' emitted_path; do
	relative_path=${emitted_path#"$public_dir"/}
	if [[ -L "$emitted_path" || "/$relative_path/" == *"/raw/"* || "/$relative_path/" == *"/_system/"* || "/$relative_path/" == *"/.agents/"* || "/$relative_path/" == *"/.claude/"* || "/$relative_path/" == *"/.obsidian/"* || "/$relative_path/" == *"/architecture/arc/"* || "${relative_path##*/}" == "AGENTS.md" || "$relative_path" =~ (^|/)SRC-[0-9]{3}(-|/|\.|$) ]]; then
		printf 'private architecture source appeared in public output: %s\n' "$relative_path" >&2
		exit 1
	fi
done < <(find "$public_dir" -mindepth 1 -print0)

wiki=${3:-"$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)/architecture/arc/wiki"}
node - "$public_dir" "$inventory" "$wiki" <<'NODE'
const fs = require('node:fs');
const path = require('node:path');
const [root, inventoryPath, wiki] = process.argv.slice(2);
const [header, ...rows] = fs.readFileSync(inventoryPath, 'utf8').trimEnd().split(/\r?\n/);
const columns = header.split('\t');
const routeColumn = columns.indexOf('public_route_custom_domain');
const artifactColumn = columns.indexOf('artifact_path');
if (routeColumn < 0 || artifactColumn < 0) throw new Error('legacy inventory is missing route/artifact columns');
const expected = new Map([['goal', new Map()], ['functional-requirement', new Map()]]);
for (const row of rows) {
  const cells = row.split('\t');
  const route = cells[routeColumn];
  const artifact = cells[artifactColumn];
  const type = route.startsWith('/page/goals/') ? 'goal' : route.startsWith('/functional-requirements/') ? 'functional-requirement' : '';
  if (type) expected.get(type).set(route, artifact);
}
function routesOnDisk(type) {
  const prefix = type === 'goal' ? 'page/goals' : 'functional-requirements';
  const result = new Set();
  const walk = (directory) => {
    if (!fs.existsSync(directory)) return;
    for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
      const file = path.join(directory, entry.name);
      if (entry.isDirectory()) walk(file);
      else if (entry.name === 'index.html') {
        const relative = path.relative(root, path.dirname(file)).split(path.sep).join('/');
        if (relative.startsWith(`${prefix}/`)) result.add(`/${relative}/`);
      }
    }
  };
  walk(path.join(root, prefix));
  return result;
}
function artifactsOnDisk(type) {
  const prefix = type === 'goal' ? 'page/goals' : 'functional-requirements';
  const result = new Set();
  const walk = (directory) => {
    if (!fs.existsSync(directory)) return;
    for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
      const file = path.join(directory, entry.name);
      if (entry.isDirectory()) walk(file);
      else if (entry.isFile()) result.add(path.relative(root, file).split(path.sep).join('/'));
    }
  };
  walk(path.join(root, prefix));
  return result;
}
for (const type of expected.keys()) {
  const routes = expected.get(type);
  // A page written after the former site has no inventory row. Its wiki page is the proof
  // that it belongs to the specification.
  const prefix = type === 'goal' ? 'page/goals' : 'functional-requirements';
  const source = path.join(wiki, type === 'goal' ? 'goals' : 'functional-requirements');
  const actual = routesOnDisk(type);
  for (const route of actual) {
    const slug = route.slice(prefix.length + 2, -1);
    if (!routes.has(route) && !slug.includes('/') && fs.existsSync(path.join(source, `${slug}.md`))) {
      routes.set(route, `${prefix}/${slug}/index.html`);
    }
  }
  const missing = [...routes.keys()].filter((route) => !fs.existsSync(path.join(root, routes.get(route))));
  const extra = [...actual].filter((route) => !routes.has(route));
  if (missing.length || extra.length || actual.size !== routes.size) {
    throw new Error(`${type} route set differs from reviewed inventory: ${missing.length} missing, ${extra.length} unreviewed, ${actual.size}/${routes.size} present`);
  }
  const expectedArtifacts = new Set([...routes.values()]);
  if (type === 'functional-requirement' && fs.existsSync(path.join(root, 'functional-requirements/index.html'))) expectedArtifacts.add('functional-requirements/index.html');
  const actualArtifacts = artifactsOnDisk(type);
  const unreviewedArtifacts = [...actualArtifacts].filter((artifact) => !expectedArtifacts.has(artifact));
  const missingArtifacts = [...expectedArtifacts].filter((artifact) => !actualArtifacts.has(artifact));
  if (unreviewedArtifacts.length || missingArtifacts.length) {
    throw new Error(`${type} artifacts differ from reviewed inventory: ${missingArtifacts.length} missing, ${unreviewedArtifacts.length} unreviewed`);
  }
}
NODE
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
