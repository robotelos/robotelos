#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

base_path=${1:?usage: assert-architecture-navigation.sh /base-path/ [output]}
if [[ $base_path != /*/ ]]; then
  printf 'base path must begin and end with /: %s\n' "$base_path" >&2
  exit 2
fi

output=${2:-public}
page="$output/docs/index.html"
for route in architecture/ req42/functional-requirements/ arc42/; do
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

# The architecture pages exist in English only, and each translated menu says so.
for language in 'de:(Englisch)' 'ja:（英語）' 'zh:（英文）'; do
  page="$output/${language%%:*}/index.html"
  for route in architecture/ req42/functional-requirements/ arc42/; do
    if ! grep -Eo "href=${base_path}${route}><span[^>]*>[^<]*</span><span[^>]*>[^<]*</span>" "$page" | grep -Fq -- "${language#*:}"; then
      printf 'menu link %s in %s does not name its language\n' "$route" "$page" >&2
      exit 1
    fi
  done
done

page="$output/commons/index.html"
for anchor in tile-c1 tile-c2 tile-c3 tile-c4 tile-c5 tile-c6 tile-c7; do
  if ! grep -Eq -- "id=\"?$anchor(\"|[[:space:]]|>)" "$page"; then
    printf 'legacy anchor %s is missing from %s\n' "$anchor" "$page" >&2
    exit 1
  fi
done

page="$output/req42/index.html"
for anchor in tile-r1 tile-r2 tile-r3 tile-r4 tile-r5; do
	if ! grep -Eq -- "id=\"?$anchor(\"|[[:space:]]|>)" "$page"; then
		printf 'legacy anchor %s is missing from %s\n' "$anchor" "$page" >&2
		exit 1
	fi
done
for route in goals/ req42/functional-requirements/ req42/models/ section/R4/ section/R5/; do
	expected="href=${base_path}${route}"
	if ! grep -Fq -- "$expected" "$page"; then
		printf 'requirements section link %s is missing from %s\n' "$expected" "$page" >&2
		exit 1
	fi
done
node - "$page" "$base_path" <<'NODE'
const fs = require('node:fs');
const [page, basePath] = process.argv.slice(2);
const html = fs.readFileSync(page, 'utf8');
const pairs = [
  ['tile-r1', 'goals/'],
  ['tile-r2', 'req42/functional-requirements/'],
  ['tile-r3', 'req42/models/'],
  ['tile-r4', 'section/R4/'],
  ['tile-r5', 'section/R5/'],
];
for (const [anchor, route] of pairs) {
  const heading = html.match(new RegExp(`<h2\\s+id=[\"']?${anchor}[\"']?[^>]*>.*?<\\/h2>`, 's'))?.[0];
  const link = heading?.match(/<a\s+href=[\"']?([^\"'\s>]+)/)?.[1];
  if (link !== `${basePath}${route}`) {
    process.stderr.write(`Requirements anchor ${anchor} does not link to ${basePath}${route} in ${page}\n`);
    process.exit(1);
  }
}
NODE

page="$output/arc42/index.html"
for anchor in tile-a1 tile-a2 tile-a3 tile-a4 tile-a5; do
  if ! grep -Eq -- "id=\"?$anchor(\"|[[:space:]]|>)" "$page"; then
    printf 'legacy anchor %s is missing from %s\n' "$anchor" "$page" >&2
    exit 1
  fi
done

page="$output/decisions/index.html"
if ! grep -Eq -- 'id="?decisions-table("|[[:space:]]|>)' "$page"; then
  printf 'legacy anchor decisions-table is missing from %s\n' "$page" >&2
  exit 1
fi

page="$output/domain-terms/index.html"
if ! grep -Eq -- 'id="?glossary-body("|[[:space:]]|>)' "$page"; then
  printf 'legacy anchor glossary-body is missing from %s\n' "$page" >&2
  exit 1
fi

page="$output/issues/index.html"
if ! grep -Eq -- 'id="?issues-table("|[[:space:]]|>)' "$page"; then
  printf 'legacy anchor issues-table is missing from %s\n' "$page" >&2
  exit 1
fi

page="$output/section/R5/index.html"
for route in req42/story-map-by-release/ req42/backlog-ranking/; do
  expected="href=${base_path}${route}"
  if ! grep -Fq -- "$expected" "$page"; then
    printf 'roadmap link %s is missing from %s\n' "$expected" "$page" >&2
    exit 1
  fi
done

page="$output/section/R4/index.html"
if [[ ! -s $page ]] || ! grep -Fq -- 'Resources' "$page"; then
  printf 'legacy resources route is missing from %s\n' "$page" >&2
  exit 1
fi

page="$output/metamodel/index.html"
for anchor in type-goal rel-drivers proj-context-diagram stereotype-goal-objective rule-related-reciprocal fw-req42 anchor-req42; do
  if ! grep -Eq -- "id=\"?$anchor(\"|[[:space:]]|>)" "$page"; then
    printf 'metamodel anchor %s is missing from %s\n' "$anchor" "$page" >&2
    exit 1
  fi
done
