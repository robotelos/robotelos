#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Every page and fragment of the former architecture site must exist in the built
// site, or have a reviewed entry with a reason in the mapping.
//
//   node scripts/legacy-architecture-check.mjs [buildDir] [inventory.tsv] [mapping.tsv] [additions.tsv]
//
// architecture/legacy-public-additions.tsv names pages that the former site published later.
// architecture/legacy-public-inventory.tsv is the baseline and is not edited.
// architecture/legacy-route-mapping.tsv lists the differences. An entry that no
// longer describes a difference fails, so the mapping cannot go stale.
import { existsSync, readFileSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { startTags } from "./lib/html-tags.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const architecture = join(here, "..", "..", "architecture");
const build = resolve(process.argv[2] || join(here, "..", "public"));
const inventoryPath = resolve(process.argv[3] || join(architecture, "legacy-public-inventory.tsv"));
const mappingPath = resolve(process.argv[4] || join(architecture, "legacy-route-mapping.tsv"));

const additionsPath = process.argv[3] ? process.argv[5] : join(architecture, "legacy-public-additions.tsv");

const PAGE = "<page>";
const NONE = "<none>";

function readTSV(path, required) {
  const [header, ...lines] = readFileSync(path, "utf8").trimEnd().split(/\r?\n/);
  const columns = header.split("\t");
  for (const name of required) {
    if (!columns.includes(name)) throw new Error(`${path}: missing column ${name}`);
  }
  return lines.map((line, index) => {
    const cells = line.split("\t");
    if (cells.length !== columns.length) throw new Error(`${path}:${index + 2}: expected ${columns.length} columns`);
    return Object.fromEntries(columns.map((name, i) => [name, cells[i]]));
  });
}

const isFile = (path) => existsSync(path) && statSync(path).isFile();
const pageFile = (route) => join(build, route.replace(/^\//, ""), "index.html");
const matches = (pattern, route) => (pattern.endsWith("*") ? route.startsWith(pattern.slice(0, -1)) : pattern === route);

function idsOf(html) {
  return new Set(startTags(html).flatMap((tag) => tag.attributes.get("id") ?? []));
}

const failures = [];
const columns = ["public_route_custom_domain", "artifact_path", "file_kind", "fragment_ids"];
const pages = [...readTSV(inventoryPath, columns), ...(additionsPath ? readTSV(additionsPath, [...columns, "evidence"]) : [])].filter(
  (row) => row.file_kind === "html",
);
if (pages.length === 0) throw new Error(`${inventoryPath}: no HTML pages`);
const mapping = readTSV(mappingPath, ["legacy_route", "fragment", "disposition", "target", "reason"]);
const used = new Set();
const seen = new Set();

for (const entry of mapping) {
  const { legacy_route: route, fragment, disposition, target, reason } = entry;
  const label = `mapping ${route} ${fragment}`;
  if (seen.has(`${route}\t${fragment}`)) failures.push(`${label}: duplicate entry`);
  seen.add(`${route}\t${fragment}`);
  if (!reason.trim()) failures.push(`${label}: no reason`);
  const allowed = fragment === PAGE ? ["redirect", "excluded"] : ["retired"];
  if (!allowed.includes(disposition)) failures.push(`${label}: disposition ${disposition} is not one of ${allowed.join(", ")}`);
  if (fragment === PAGE && route.includes("*")) failures.push(`${label}: a page entry must name one route`);
  if (disposition !== "redirect") {
    if (target !== NONE) failures.push(`${label}: only a redirect has a target`);
  } else if (target.startsWith("/")) {
    if (!isFile(pageFile(target))) failures.push(`${label}: target ${target} does not exist`);
  } else if (!target.startsWith("https://github.com/robotelos/robotelos/")) {
    failures.push(`${label}: target ${target} is neither a page of this site nor of the repository`);
  }
}

const findEntry = (route, fragment) =>
  mapping.find((entry) => entry.fragment === fragment && matches(entry.legacy_route, route));

let present = 0;
for (const page of pages) {
  const route = page.public_route_custom_domain;
  const file = join(build, page.artifact_path);
  if (!isFile(file)) {
    const entry = findEntry(route, PAGE);
    if (entry) used.add(entry);
    else failures.push(`${route}: no page and no mapping entry`);
    continue;
  }
  present++;
  const ids = idsOf(readFileSync(file, "utf8"));
  for (const fragment of page.fragment_ids.split(";")) {
    if (fragment === "<empty>" || ids.has(fragment)) continue;
    const entry = findEntry(route, fragment);
    if (entry) used.add(entry);
    else failures.push(`${route}#${fragment}: no element and no mapping entry`);
  }
}
for (const entry of mapping) {
  if (!used.has(entry)) failures.push(`mapping ${entry.legacy_route} ${entry.fragment}: describes no difference; remove it`);
}

const count = (disposition) => mapping.filter((entry) => entry.disposition === disposition).length;
console.log(
  `${pages.length} legacy pages: ${present} present, ${count("redirect")} mapped to a redirect, ${count("excluded")} excluded; ${failures.length} failing`,
);
for (const failure of failures) console.log(`  ${failure}`);
process.exit(failures.length ? 1 : 0);
