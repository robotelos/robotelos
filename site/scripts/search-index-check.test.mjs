// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const scripts = dirname(fileURLToPath(import.meta.url));
const checker = join(scripts, "search-index-check.mjs");

test("search index checker rejects duplicate and encoded-alias routes that hide missing pages", () => {
  const root = mkdtempSync(join(tmpdir(), "robotelos-search-index-"));
  try {
    const goalRefs = Array.from({ length: 25 }, (_, i) => `/page/goals/GOAL-${String(i + 1).padStart(3, "0")}/`);
    const requirementRefs = Array.from({ length: 150 }, (_, i) => `/functional-requirements/FR-${String(i + 1).padStart(3, "0")}/`);
    const uniqueEntries = [...goalRefs, ...requirementRefs].map((ref) => ({ ref }));
    const inventory = join(root, "legacy-public-inventory.tsv");
    writeFileSync(inventory, [
      "public_route_custom_domain\tartifact_path",
      ...goalRefs.map((ref) => `${ref}\t${ref.slice(1)}index.html`),
      ...requirementRefs.map((ref) => `${ref}\t${ref.slice(1)}index.html`),
    ].join("\n"));
    for (const ref of [...goalRefs, ...requirementRefs]) {
      const page = join(root, ref.slice(1));
      mkdirSync(page, { recursive: true });
      writeFileSync(join(page, "index.html"), "<html></html>");
    }
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/"><input data-offline-search-index-json-src="/offline-search-index.test.json">');
    const index = join(root, "offline-search-index.test.json");
    writeFileSync(index, JSON.stringify(uniqueEntries));

    const valid = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.equal(valid.status, 0, valid.stderr || valid.stdout);

    const duplicateEntries = [
      ...Array.from({ length: 25 }, () => ({ ref: goalRefs[0] })),
      ...Array.from({ length: 150 }, () => ({ ref: requirementRefs[0] })),
    ];
    writeFileSync(index, JSON.stringify(duplicateEntries));
    const duplicate = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(duplicate.status, 0, "duplicate-only architecture entries must fail");
    assert.match(duplicate.stderr, /24 goals missing, 0 goals unreviewed, 149 functional requirements missing, 0 functional requirements unreviewed/);

    const encodedAliases = [
      ...goalRefs.slice(0, 24).map((ref) => ({ ref })),
      { ref: goalRefs[0].replace("GOAL-001", "G%4fAL-001") },
      ...requirementRefs.slice(0, 149).map((ref) => ({ ref })),
      { ref: requirementRefs[0].replace("FR-001", "F%52-001") },
    ];
    writeFileSync(index, JSON.stringify(encodedAliases));
    const encoded = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(encoded.status, 0, "percent-encoded aliases must not satisfy unique route counts");
    assert.match(encoded.stderr, /1 goals missing, 0 goals unreviewed, 1 functional requirements missing, 0 functional requirements unreviewed/);

    const extraGoal = "/page/goals/GOAL-999/";
    mkdirSync(join(root, extraGoal.slice(1)), { recursive: true });
    writeFileSync(join(root, extraGoal.slice(1), "index.html"), "<html></html>");
    writeFileSync(index, JSON.stringify([...uniqueEntries.slice(1), { ref: extraGoal }]));
    const unreviewed = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(unreviewed.status, 0, "an unreviewed goal route must fail even when a reviewed route is replaced");
    assert.match(unreviewed.stderr, /1 goals missing, 1 goals unreviewed/);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("search index checker matches the reviewed route set under a repository subpath", () => {
  const root = mkdtempSync(join(tmpdir(), "robotelos-search-subpath-"));
  try {
    const inventory = join(root, "legacy-public-inventory.tsv");
    const refs = ["/page/goals/GOAL-001/", "/functional-requirements/FR-001/"];
    writeFileSync(inventory, ["public_route_custom_domain\tartifact_path", ...refs.map((ref) => `${ref}\t${ref.slice(1)}index.html`)].join("\n"));
    for (const ref of refs) {
      const page = join(root, ref.slice(1));
      mkdirSync(page, { recursive: true });
      writeFileSync(join(page, "index.html"), "<html></html>");
    }
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/robotelos/offline-search-index.test.json">');
    const index = join(root, "offline-search-index.test.json");
    writeFileSync(index, JSON.stringify(refs.map((ref) => ({ ref: `/robotelos${ref}` }))));
    const valid = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.equal(valid.status, 0, valid.stderr || valid.stdout);
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/offline-search-index.test.json">');
    const rootIndexURL = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(rootIndexURL.status, 0, "search index URL outside the repository mount must fail");
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/robotelos/offline-search-index.test.json">');
    writeFileSync(index, JSON.stringify(refs.map((ref) => ({ ref }))));
    const rootDocumentURLs = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(rootDocumentURLs.status, 0, "search document URLs outside the repository mount must fail");
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/robotelos/%2e%2e%2Foffline-search-index.test.json">');
    const encodedIndexTraversal = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(encodedIndexTraversal.status, 0, "encoded traversal in the search index URL must fail");
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/robotelos/offline-search-index.test.json">');
    writeFileSync(index, JSON.stringify(refs.map((ref) => ({ ref: `/robotelos/%2e%2e%2F${ref.slice(1)}` }))));
    const encodedDocumentTraversal = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(encodedDocumentTraversal.status, 0, "encoded traversal in a search document URL must fail");
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/robotelos%2Foffline-search-index.test.json">');
    const encodedIndexMountSeparator = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(encodedIndexMountSeparator.status, 0, "encoded mount separator in the search index URL must fail");
    writeFileSync(join(root, "index.html"), '<link rel=canonical href="https://docs.example.test/robotelos/"><input data-offline-search-index-json-src="/robotelos/offline-search-index.test.json">');
    writeFileSync(index, JSON.stringify(refs.map((ref) => ({ ref: `/robotelos%2F${ref.slice(1)}` }))));
    const encodedDocumentMountSeparator = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(encodedDocumentMountSeparator.status, 0, "encoded mount separator in a search document URL must fail");
    writeFileSync(index, JSON.stringify([...refs.slice(1), "/page/goals/GOAL-999/"].map((ref) => ({ ref: `/robotelos${ref}` }))));
    const unreviewed = spawnSync(process.execPath, [checker, root, inventory], { encoding: "utf8" });
    assert.notEqual(unreviewed.status, 0, "an unreviewed subpath route must fail");
    assert.match(unreviewed.stderr, /1 goals missing, 1 goals unreviewed/);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
