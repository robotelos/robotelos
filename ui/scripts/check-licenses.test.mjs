// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Tests of check-licenses.mjs (issue #660). Run: node --test scripts/check-licenses.test.mjs
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import { fileURLToPath } from "node:url";

import { check } from "./check-licenses.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));

const root = mkdtempSync(path.join(tmpdir(), "check-licenses-packages-"));
after(() => rmSync(root, { recursive: true, force: true }));
let folders = 0;

/** Installs one package folder with the given package.json text or object and returns its path; undefined writes none. */
function install(manifest) {
  const dir = path.join(root, String(folders++));
  mkdirSync(dir);
  if (manifest !== undefined) writeFileSync(path.join(dir, "package.json"), typeof manifest === "string" ? manifest : JSON.stringify(manifest));
  return dir;
}

/** One package as pnpm lists it, installed once per version with the same licence in its package.json. */
function pkg(name, license, versions = ["1.0.0"]) {
  return { name, versions, paths: versions.map((v) => install({ name, version: v ?? "0.1.0", license })), license };
}

/** A package that pnpm reports as MIT 1.0.0, with the given package.json fields next to name and version. */
function reportedMit(fields) {
  return { name: "a", versions: ["1.0.0"], paths: [install({ name: "a", version: "1.0.0", ...fields })], license: "MIT" };
}

/** Runs the command on a file with the given text. */
function run(text, args = []) {
  const dir = mkdtempSync(path.join(tmpdir(), "check-licenses-"));
  try {
    const input = path.join(dir, "list.json");
    writeFileSync(input, text);
    return spawnSync(process.execPath, [path.join(here, "check-licenses.mjs"), input, ...args], { encoding: "utf8" });
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test("packages under allowed licences pass and are counted", () => {
  const { checked, problems } = check({
    MIT: [pkg("a", "MIT"), pkg("b", "MIT", ["1.0.0", "2.0.0"])],
    "Apache-2.0": [pkg("@robotelos/control-api", "Apache-2.0", [null])],
  });
  assert.deepEqual(problems, []);
  assert.equal(checked, 3);
});

for (const license of ["LGPL-3.0-or-later", "MPL-2.0", "CC-BY-4.0", "Unknown", "SEE LICENSE IN LICENSE", "MIT OR GPL-3.0", "mit"]) {
  test(`a package under ${license} is refused by name, version and licence`, () => {
    const { problems } = check({ MIT: [pkg("ok", "MIT")], [license]: [pkg("bad", license, ["3.1.4"])] });
    assert.equal(problems.length, 1);
    assert.ok(problems[0].includes("bad@3.1.4") && problems[0].includes(license), problems[0]);
  });
}

test("caniuse-lite passes with exactly CC-BY-4.0", () => {
  assert.deepEqual(check({ "CC-BY-4.0": [pkg("caniuse-lite", "CC-BY-4.0")] }).problems, []);
});

test("the caniuse-lite exception covers no other licence and no other package", () => {
  for (const [name, license] of [["caniuse-lite", "CC-BY-SA-4.0"], ["caniuse-lite", "CC-BY-3.0"], ["caniuse-db", "CC-BY-4.0"], ["@x/caniuse-lite", "CC-BY-4.0"]]) {
    assert.equal(check({ [license]: [pkg(name, license)] }).problems.length, 1, `${name} ${license}`);
  }
});

test("a missing or empty licence is refused, also inside an allowed group", () => {
  for (const license of [undefined, null, "", 7]) {
    assert.equal(check({ MIT: [pkg("a", license)] }).problems.length, 1, JSON.stringify(license));
  }
});

test("a package whose licence differs from its group is refused", () => {
  assert.match(check({ "GPL-3.0": [pkg("a", "MIT")] }).problems.join("\n"), /group/);
});

// pnpm guesses: it takes the licence from the text of the licence file, and `licenses` overrides `license`.
test("a commercial package whose LICENSE mentions MIT is refused although pnpm reports MIT", () => {
  const bad = reportedMit({ license: "SEE LICENSE IN LICENSE" });
  writeFileSync(path.join(bad.paths[0], "LICENSE"), "Commercial licence. Parts are under the MIT License.\n");
  const { problems } = check({ MIT: [bad] });
  assert.equal(problems.length, 1);
  assert.match(problems[0], /^a@1\.0\.0: .*SEE LICENSE IN LICENSE/);
});

test("GPL-3.0-only with licenses [MIT] is refused although pnpm reports MIT", () => {
  assert.match(check({ MIT: [reportedMit({ license: "GPL-3.0-only", licenses: ["MIT"] })] }).problems.join("\n"), /licenses/);
});

test("any licenses field is refused, also next to an allowed license", () => {
  for (const licenses of [["MIT"], [{ type: "MIT" }], "MIT", [], null]) {
    assert.match(check({ MIT: [reportedMit({ license: "MIT", licenses })] }).problems.join("\n"), /licenses/, JSON.stringify(licenses));
  }
});

test("a package.json whose license is missing, no string or not the reported one is refused", () => {
  for (const license of [undefined, null, "", ["MIT"], { type: "MIT" }, "UNLICENSED", "ISC", "MIT OR GPL-3.0-only"]) {
    assert.equal(check({ MIT: [reportedMit({ license })] }).problems.length, 1, JSON.stringify(license));
  }
});

test("a package.json that is missing, not JSON or no object is refused", () => {
  for (const manifest of [undefined, "", "{", "null", "[]", '"MIT"']) {
    const bad = { name: "a", versions: ["1.0.0"], paths: [install(manifest)], license: "MIT" };
    assert.match(check({ MIT: [bad] }).problems.join("\n"), /package\.json/, JSON.stringify(manifest));
  }
});

test("every path is checked, not only the first", () => {
  const two = pkg("a", "MIT", ["1.0.0", "2.0.0"]);
  two.paths[1] = install({ name: "a", version: "2.0.0", license: "GPL-3.0-only" });
  const { problems } = check({ MIT: [two] });
  assert.equal(problems.length, 1);
  assert.match(problems[0], /^a@2\.0\.0: .*GPL-3\.0-only/);
});

test("a listed version without an installed path is refused", () => {
  for (const paths of [undefined, null, [], "x", [7]]) {
    assert.notEqual(check({ MIT: [{ ...pkg("a", "MIT"), paths }] }).problems.length, 0, JSON.stringify(paths));
  }
  const missing = { ...pkg("a", "MIT"), versions: ["1.0.0", "2.0.0"] };
  assert.match(check({ MIT: [missing] }).problems.join("\n"), /a@2\.0\.0: listed without an installed path/);
});

test("a package.json without a version covers no listed version", () => {
  for (const [name, versions] of [["a", ["1.0.0"]], ["@robotelos/control-api", [null]]]) {
    const bad = { name, versions, paths: [install({ name, license: "MIT" })], license: "MIT" };
    assert.match(check({ MIT: [bad] }).problems.join("\n"), /listed without an installed path/, name);
  }
});

test("version null, as pnpm lists a file: dependency, needs a readable path", () => {
  const local = pkg("@robotelos/control-api", "Apache-2.0", [null]);
  assert.deepEqual(check({ "Apache-2.0": [local] }).problems, []);
  assert.notEqual(check({ "Apache-2.0": [{ ...local, paths: [] }] }).problems.length, 0);
  assert.notEqual(check({ "Apache-2.0": [{ ...local, paths: [install(undefined)] }] }).problems.length, 0);
});

test("an empty or malformed list is refused", () => {
  for (const list of [{}, { MIT: [] }, null, [], "MIT", 1, { MIT: {} }, { MIT: null }, { MIT: [null] }, { MIT: [{ license: "MIT", versions: ["1.0.0"] }] }, { MIT: [pkg("a", "MIT", [])] }]) {
    assert.notEqual(check(list).problems.length, 0, JSON.stringify(list));
  }
});

test("an empty group next to a filled one is refused", () => {
  assert.notEqual(check({ MIT: [pkg("a", "MIT")], ISC: [] }).problems.length, 0);
});

test("the command exits 0 on an allowed list", () => {
  const r = run(JSON.stringify({ MIT: [pkg("a", "MIT")] }));
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /1 package/);
});

test("the command exits 1 on a refused licence, an empty list, an empty file and text that is not JSON", () => {
  for (const text of [JSON.stringify({ "GPL-3.0": [pkg("a", "GPL-3.0")] }), "{}", "", "No licenses in packages found"]) {
    const r = run(text);
    assert.equal(r.status, 1, `${JSON.stringify(text)}: ${r.stderr}`);
    assert.match(r.stderr, /^check-licenses: /);
  }
});

test("the command exits non-zero without exactly one existing file", () => {
  const script = path.join(here, "check-licenses.mjs");
  assert.equal(spawnSync(process.execPath, [script]).status, 2);
  assert.equal(run("{}", ["second.json"]).status, 2);
  assert.equal(spawnSync(process.execPath, [script, path.join(here, "does-not-exist.json")]).status, 1);
});
