#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Verify the generated Docsy search index is present, route-correct, and
// contains the public architecture projections without publishing raw sources.

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, posix, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { inferBasePath, stripBasePath } from "./lib/base-path.mjs";
import { startTags } from "./lib/html-tags.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(process.argv[2] || join(here, "..", "public"));
const inventoryPath = resolve(process.argv[3] || join(here, "..", "..", "architecture", "legacy-public-inventory.tsv"));
const wikiRoot = resolve(process.argv[4] || join(here, "..", "..", "architecture", "arc", "wiki"));
// A goal or requirement written after the former site has no inventory row; its wiki page backs the route.
const writtenInWiki = (route) => {
  const [, folder, slug] = route.match(/^\/(?:page\/)?(goals|functional-requirements)\/([^/]+)$/) || [];
  return Boolean(slug) && existsSync(join(wikiRoot, folder, `${slug}.md`));
};
if (!existsSync(join(root, "index.html"))) {
  console.error(`Hugo output root is missing index.html: ${root}`);
  process.exit(1);
}
if (!existsSync(inventoryPath)) {
  console.error(`legacy public route inventory is missing: ${inventoryPath}`);
  process.exit(1);
}
const basePath = inferBasePath(readFileSync(join(root, "index.html"), "utf8"));
const normalizePublicPath = (pathname) => {
  if (!pathname.startsWith("/")) throw new Error(`route is not site-absolute: ${pathname}`);
  if (pathname.includes("\\") || pathname.includes("%")) throw new Error(`route has an ambiguous encoded separator: ${pathname}`);
  if (pathname.split("/").some((segment) => segment === "." || segment === "..")) throw new Error(`route contains a dot segment: ${pathname}`);
  const normalized = posix.normalize(pathname);
  return normalized === "/" ? "/" : normalized.replace(/\/+$/, "");
};
const decodePublicPath = (pathname) => {
  if (/%2f|%5c/i.test(pathname)) throw new Error(`route contains an encoded path separator: ${pathname}`);
  let decoded;
  try {
    decoded = decodeURIComponent(pathname);
  } catch {
    throw new Error(`invalid percent-encoding in route: ${pathname}`);
  }
  if (decoded.includes("%") || decoded.includes("\\") || decoded.split("/").some((segment) => segment === "." || segment === "..")) {
    throw new Error(`route contains an encoded separator or traversal segment: ${pathname}`);
  }
  return decoded;
};
const requireBasePath = (pathname, basePath) => {
  const normalized = normalizePublicPath(decodePublicPath(pathname));
  if (basePath && normalized !== basePath && !normalized.startsWith(`${basePath}/`)) {
    throw new Error(`route is outside the configured site mount ${basePath}: ${pathname}`);
  }
  return stripBasePath(normalized, basePath);
};
const [inventoryHeader, ...inventoryRows] = readFileSync(inventoryPath, "utf8").trimEnd().split(/\r?\n/);
const inventoryColumns = inventoryHeader.split("\t");
const routeColumn = inventoryColumns.indexOf("public_route_custom_domain");
if (routeColumn < 0) {
  console.error(`legacy public route inventory has no public_route_custom_domain column: ${inventoryPath}`);
  process.exit(1);
}
const expectedGoalRoutes = new Set();
const expectedRequirementRoutes = new Set();
for (const row of inventoryRows) {
  const route = row.split("\t")[routeColumn];
  if (route.startsWith("/page/goals/")) expectedGoalRoutes.add(normalizePublicPath(route));
  if (route.startsWith("/functional-requirements/")) expectedRequirementRoutes.add(normalizePublicPath(route));
}
if (expectedGoalRoutes.size === 0 || expectedRequirementRoutes.size === 0) {
  console.error(`legacy public route inventory is missing goal or functional-requirement routes: ${inventoryPath}`);
  process.exit(1);
}
const localFileFor = (pathname) => {
  const normalized = normalizePublicPath(pathname);
  const file = resolve(root, `.${normalized}`);
  const relativePath = relative(root, file);
  if (relativePath === ".." || relativePath.startsWith(`..${sep}`) || relativePath.startsWith(sep)) {
    throw new Error(`route escapes the Hugo output directory: ${pathname}`);
  }
  return file;
};
const htmlFiles = [];
function walk(directory) {
  for (const name of readdirSync(directory)) {
    const path = join(directory, name);
    if (statSync(path).isDirectory()) walk(path);
    else if (name.endsWith(".html")) htmlFiles.push(path);
  }
}
walk(root);

const indexURLs = new Set();
for (const file of htmlFiles) {
  for (const { attributes } of startTags(readFileSync(file, "utf8"))) {
    if (attributes.has("data-offline-search-index-json-src")) indexURLs.add(attributes.get("data-offline-search-index-json-src"));
  }
}
if (indexURLs.size === 0) {
  console.error("no offline search index is linked from the built site");
  process.exit(1);
}

const indexedFiles = new Set();
let indexedPages = 0;
const goalRoutes = new Set();
const requirementRoutes = new Set();
for (const indexURL of indexURLs) {
  let pathname;
  try {
    const url = new URL(indexURL, "https://robotelos.invalid");
    if (url.origin !== "https://robotelos.invalid") throw new Error("external URL");
    pathname = url.pathname;
  } catch {
    console.error(`invalid offline search index URL: ${indexURL}`);
    process.exitCode = 1;
    continue;
  }
  let indexPathname;
  let indexFile;
  try {
    indexPathname = normalizePublicPath(requireBasePath(pathname, basePath));
    indexFile = localFileFor(indexPathname);
  } catch (error) {
    console.error(`invalid offline search index URL ${indexURL}: ${error.message}`);
    process.exitCode = 1;
    continue;
  }
  if (!existsSync(indexFile) || !statSync(indexFile).isFile()) {
    console.error(`offline search index does not exist: ${indexURL}`);
    process.exitCode = 1;
    continue;
  }
  if (indexedFiles.has(indexFile)) continue;
  indexedFiles.add(indexFile);

  let entries;
  try {
    entries = JSON.parse(readFileSync(indexFile, "utf8"));
  } catch (error) {
    console.error(`invalid offline search index ${indexURL}: ${error.message}`);
    process.exitCode = 1;
    continue;
  }
  if (!Array.isArray(entries)) {
    console.error(`offline search index must contain a JSON array: ${indexURL}`);
    process.exitCode = 1;
    continue;
  }

  const indexGoals = new Set();
  const indexRequirements = new Set();
  for (const entry of entries) {
    if (entry === null || typeof entry !== "object" || typeof entry.ref !== "string" || entry.ref === "") {
      console.error(`search entry in ${indexURL} has no route`);
      process.exitCode = 1;
      continue;
    }
    let route;
    try {
      const url = new URL(entry.ref, "https://robotelos.invalid");
      if (url.origin !== "https://robotelos.invalid") throw new Error("external route");
      route = normalizePublicPath(requireBasePath(url.pathname, basePath));
    } catch {
      console.error(`invalid search route: ${entry.ref}`);
      process.exitCode = 1;
      continue;
    }
    if (route.startsWith("/page/goals/") && route !== "/page/goals") {
      goalRoutes.add(route);
      indexGoals.add(route);
    }
    if (route.startsWith("/functional-requirements/") && route !== "/functional-requirements") {
      requirementRoutes.add(route);
      indexRequirements.add(route);
    }
    if (/\/SRC-[0-9]{3}(?:-|\/|\.|$)/i.test(route) || route.toLowerCase().includes("/raw/sources/")) {
      console.error(`raw source route appeared in search: ${entry.ref}`);
      process.exitCode = 1;
      continue;
    }

    let target;
    try {
      target = localFileFor(route);
    } catch (error) {
      console.error(`invalid search route ${entry.ref}: ${error.message}`);
      process.exitCode = 1;
      continue;
    }
    if (existsSync(target) && statSync(target).isDirectory()) target = join(target, "index.html");
    if (!existsSync(target) || !statSync(target).isFile()) {
      console.error(`search route has no published page: ${entry.ref}`);
      process.exitCode = 1;
      continue;
    }
    indexedPages++;
  }
  const missingGoals = [...expectedGoalRoutes].filter((route) => !indexGoals.has(route));
  const extraGoals = [...indexGoals].filter((route) => !expectedGoalRoutes.has(route) && !writtenInWiki(route));
  const missingRequirements = [...expectedRequirementRoutes].filter((route) => !indexRequirements.has(route));
  const extraRequirements = [...indexRequirements].filter((route) => !expectedRequirementRoutes.has(route) && !writtenInWiki(route));
  if (missingGoals.length || extraGoals.length || missingRequirements.length || extraRequirements.length) {
    console.error(`offline search index ${indexURL} differs from reviewed architecture routes: ${missingGoals.length} goals missing, ${extraGoals.length} goals unreviewed, ${missingRequirements.length} functional requirements missing, ${extraRequirements.length} functional requirements unreviewed`);
    process.exitCode = 1;
  }
}

if (process.exitCode) process.exit(1);
console.log(`${indexedFiles.size} search indexes, ${indexedPages} indexed pages, ${goalRoutes.size} unique goals, ${requirementRoutes.size} unique functional requirements; all routes resolve`);
