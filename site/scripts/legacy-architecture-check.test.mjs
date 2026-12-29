// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const checker = join(dirname(fileURLToPath(import.meta.url)), "legacy-architecture-check.mjs");
const mappingHeader = "legacy_route\tfragment\tdisposition\ttarget\treason";
const validMapping = [
  "/help/\t<page>\tredirect\t/goals/\tInterface help.",
  "/source/SRC-001/\t<page>\texcluded\t<none>\tRaw source.",
  "*\tmenu\tretired\t<none>\tPage frame.",
];

function check(mapping, goalsHTML = "<ul><li><span id=GOAL-001></span>Goal</li></ul>") {
  const root = mkdtempSync(join(tmpdir(), "robotelos-legacy-architecture-"));
  try {
    mkdirSync(join(root, "public", "goals"), { recursive: true });
    writeFileSync(join(root, "public", "goals", "index.html"), goalsHTML);
    writeFileSync(
      join(root, "inventory.tsv"),
      [
        "public_route_custom_domain\tartifact_path\tfile_kind\tfragment_ids",
        "/CNAME\tCNAME\textensionless\t<empty>",
        "/goals/\tgoals/index.html\thtml\tGOAL-001;menu",
        "/help/\thelp/index.html\thtml\tmenu",
        "/source/SRC-001/\tsource/SRC-001/index.html\thtml\tmenu",
      ].join("\n"),
    );
    writeFileSync(join(root, "mapping.tsv"), [mappingHeader, ...mapping].join("\n") + "\n");
    const result = spawnSync(
      process.execPath,
      [checker, join(root, "public"), join(root, "inventory.tsv"), join(root, "mapping.tsv")],
      { encoding: "utf8" },
    );
    return { status: result.status, output: result.stdout + result.stderr };
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test("a site whose differences are all mapped passes", () => {
  const { status, output } = check(validMapping);
  assert.equal(status, 0, output);
  assert.match(output, /3 legacy pages: 1 present, 1 mapped to a redirect, 1 excluded; 0 failing/);
});

for (const [name, mapping, expected, html] of [
  ["an unmapped missing page", validMapping.slice(1), /\/help\/: no page and no mapping entry/],
  ["an unmapped missing fragment", validMapping, /\/goals\/#GOAL-001: no element and no mapping entry/, "<p>GOAL-001</p>"],
  ["a redirect to a missing page", [validMapping[0].replace("/goals/", "/gone/"), ...validMapping.slice(1)], /target \/gone\/ does not exist/],
  ["a redirect to another host", [validMapping[0].replace("/goals/", "https://example.test/"), ...validMapping.slice(1)], /neither a page of this site/],
  ["a mapping entry for a page that exists", [...validMapping, "/goals/\t<page>\texcluded\t<none>\tStale."], /mapping \/goals\/ <page>: describes no difference/],
  ["an entry without a reason", [validMapping[0].replace("Interface help.", ""), ...validMapping.slice(1)], /no reason/],
  ["a wildcard page entry", [...validMapping, "/source/*\t<page>\texcluded\t<none>\tAll."], /must name one route/],
  ["a duplicate entry", [...validMapping, validMapping[2]], /duplicate entry/],
]) {
  test(`${name} fails`, () => {
    const { status, output } = check(mapping, html);
    assert.equal(status, 1, output);
    assert.match(output, expected);
  });
}
