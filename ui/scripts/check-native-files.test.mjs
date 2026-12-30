// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Tests of check-native-files.mjs (issue #660). Run: node --test scripts/check-native-files.test.mjs
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { check } from "./check-native-files.mjs";

const script = path.join(path.dirname(fileURLToPath(import.meta.url)), "check-native-files.mjs");
const elf = Buffer.from([0x7f, 0x45, 0x4c, 0x46, 0x02, 0x01]);

/** A folder with the given files (relative path to content), removed after the test. */
function tree(t, files) {
  const root = mkdtempSync(path.join(tmpdir(), "check-native-files-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const [rel, content] of Object.entries(files)) {
    mkdirSync(path.dirname(path.join(root, rel)), { recursive: true });
    writeFileSync(path.join(root, rel), content);
  }
  return root;
}

test("a tree of scripts and data passes and is counted", (t) => {
  const root = tree(t, {
    "ui/server.js": "x",
    "node_modules/a/index.node.js": "x",
    "node_modules/a/also.so.js": "x",
    "node_modules/a/empty": "",
    "node_modules/a/three": Buffer.from([0x7f, 0x45, 0x4c]),
    "node_modules/a/x.wasm": Buffer.from([0, 0x61, 0x73, 0x6d]),
    "node_modules/pkg.node/index.js": "x", // a folder, not an addon
  });
  assert.deepEqual(check(root), { checked: 7, problems: [] });
});

for (const name of ["addon.node", "libvips.so", "libvips.so.42", "libvips-cpp.so.8.17.3"]) {
  test(`${name} is refused by its name, deep in a hidden folder too`, (t) => {
    const { problems } = check(tree(t, { "ui/server.js": "x", [`node_modules/.pnpm/a/${name}`]: "text" }));
    assert.equal(problems.length, 1);
    assert.ok(problems[0].includes(name), problems[0]);
  });
}

test("an ELF file with a harmless name is refused by its first bytes", (t) => {
  const { problems } = check(tree(t, { "ui/server.js": "x", "node_modules/a/bin/tool": elf }));
  assert.equal(problems.length, 1);
  assert.match(problems[0], /tool.*ELF/);
});

test("a link inside the tree passes, a link that leaves it is refused", (t) => {
  const outside = tree(t, { "tool.js": "x" });
  const root = tree(t, { "node_modules/.pnpm/a/index.js": "x" });
  // Junctions on Windows need no privilege; elsewhere the type is ignored.
  symlinkSync(path.join(root, "node_modules/.pnpm/a"), path.join(root, "node_modules/a"), "junction");
  assert.deepEqual(check(root).problems, []);
  symlinkSync(outside, path.join(root, "node_modules/b"), "junction");
  const { problems } = check(root);
  assert.equal(problems.length, 1);
  assert.match(problems[0], /b.*outside/);
});

test("an empty folder is refused", (t) => {
  assert.match(check(tree(t, {})).problems.join("\n"), /no file/);
});

test("the command exits 0 on a clean tree, 1 on a native file or a missing folder, 2 without a folder", (t) => {
  const run = (...args) => spawnSync(process.execPath, [script, ...args], { encoding: "utf8" });
  assert.equal(run(tree(t, { "ui/server.js": "x" })).status, 0);
  const bad = run(tree(t, { "a.node": "x" }));
  assert.equal(bad.status, 1);
  assert.match(bad.stderr, /a\.node/);
  assert.equal(run(path.join(tree(t, {}), "missing")).status, 1);
  assert.equal(run().status, 2);
});
