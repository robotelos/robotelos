// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Tests of collect-licenses.mjs (issue #660). Run: node --test scripts/collect-licenses.test.mjs
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { collect, exceptions, holderOf } from "./collect-licenses.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));

/** A package folder with a package.json and the given files. */
function pkgDir(root, rel, meta, files = {}) {
  const dir = path.join(root, rel);
  mkdirSync(dir, { recursive: true });
  writeFileSync(path.join(dir, "package.json"), JSON.stringify(meta));
  for (const [f, text] of Object.entries(files)) writeFileSync(path.join(dir, f), text);
  return dir;
}

function tmp() {
  return mkdtempSync(path.join(tmpdir(), "collect-licenses-"));
}

function entry(name, versions, paths, license = "MIT") {
  return { MIT: [{ name, versions, paths, license }] };
}

test("a package without a licence file and without an exception is reported, not thrown", () => {
  const root = tmp();
  const dir = pkgDir(root, "a", { name: "a", version: "1.0.0", license: "MIT" });
  const { copied, problems } = collect(entry("a", ["1.0.0"], [dir]), path.join(root, "out"), { exceptions: new Map() });
  assert.equal(copied, 0);
  assert.equal(problems.length, 1);
  assert.match(problems[0], /a@1\.0\.0/);
});

test("licence files are copied to <name>@<version>", () => {
  const root = tmp();
  const dir = pkgDir(root, "b", { name: "b", version: "2.0.0", license: "MIT" }, { LICENSE: "the text", "notice.md": "n" });
  const out = path.join(root, "out");
  const { copied, problems } = collect(entry("b", ["2.0.0"], [dir]), out, { exceptions: new Map() });
  assert.deepEqual(problems, []);
  assert.equal(copied, 1);
  assert.deepEqual(readdirSync(path.join(out, "b@2.0.0")), ["LICENSE", "notice.md"]);
});

test("an exception with a holder writes a notice naming the holder and its source", () => {
  const root = tmp();
  const dir = pkgDir(root, "c", { name: "c", version: "1.0.0", license: "MIT", author: { name: "Jane Roe", email: "j@example.org" } });
  const out = path.join(root, "out");
  const exc = new Map([["c@1.0.0", { holder: "Jane Roe <j@example.org>", source: "author" }]]);
  const { copied, problems } = collect(entry("c", ["1.0.0"], [dir]), out, { exceptions: exc });
  assert.deepEqual(problems, []);
  assert.equal(copied, 1);
  const text = readFileSync(path.join(out, "c@1.0.0", "LICENSE"), "utf8");
  assert.match(text, /Jane Roe <j@example\.org>/);
  assert.match(text, /"author" field of its package\.json/);
  assert.match(text, /Permission is hereby granted, free of charge/);
});

test("an exception without a holder says so and invents no copyright line", () => {
  const root = tmp();
  const dir = pkgDir(root, "d", { name: "d", version: "0.0.1", license: "MIT" });
  const out = path.join(root, "out");
  const exc = new Map([["d@0.0.1", { holder: null, source: "author" }]]);
  const { problems } = collect(entry("d", ["0.0.1"], [dir]), out, { exceptions: exc });
  assert.deepEqual(problems, []);
  const text = readFileSync(path.join(out, "d@0.0.1", "LICENSE"), "utf8");
  assert.match(text, /the package declares MIT and names no copyright holder/);
  assert.match(text, /Package: d\nVersion: 0\.0\.1/);
  assert.match(text, /Permission is hereby granted, free of charge/);
  assert.doesNotMatch(text, /Copyright \(c\)/i);
});

test("an exception fails when package.json does not declare MIT", () => {
  const root = tmp();
  const dir = pkgDir(root, "e", { name: "e", version: "1.0.0", license: "ISC" });
  const exc = new Map([["e@1.0.0", { holder: null, source: "author" }]]);
  const { problems } = collect(entry("e", ["1.0.0"], [dir], "ISC"), path.join(root, "out"), { exceptions: exc });
  assert.equal(problems.length, 1);
  assert.match(problems[0], /e@1\.0\.0.*MIT/);
});

test("an exception fails when the metadata does not name the recorded holder", () => {
  const root = tmp();
  const named = pkgDir(root, "f", { name: "f", version: "1.0.0", license: "MIT", author: "Someone Else" });
  const unnamed = pkgDir(root, "g", { name: "g", version: "1.0.0", license: "MIT", author: "Has One" });
  const exc = new Map([
    ["f@1.0.0", { holder: "Jane Roe", source: "author" }],
    ["g@1.0.0", { holder: null, source: "author" }],
  ]);
  const list = { MIT: [...entry("f", ["1.0.0"], [named]).MIT, ...entry("g", ["1.0.0"], [unnamed]).MIT] };
  const { problems } = collect(list, path.join(root, "out"), { exceptions: exc });
  assert.equal(problems.length, 2);
  assert.match(problems[0], /f@1\.0\.0/);
  assert.match(problems[1], /g@1\.0\.0/);
});

test("every path of a package is collected under the version its package.json names", () => {
  const root = tmp();
  const v1 = pkgDir(root, "h1", { name: "h", version: "1.0.0", license: "MIT" }, { LICENSE: "v1" });
  const v2 = pkgDir(root, "h2", { name: "h", version: "2.0.0", license: "MIT" }, { "LICENSE.md": "v2" });
  const v2again = pkgDir(root, "h2b", { name: "h", version: "2.0.0", license: "MIT" }, { "LICENSE.md": "v2" });
  const out = path.join(root, "out");
  // pnpm lists one version per distinct version but one path per installation: the indexes need not line up.
  const { copied, problems } = collect(entry("h", ["1.0.0", "2.0.0"], [v2, v2again, v1]), out, { exceptions: new Map() });
  assert.deepEqual(problems, []);
  assert.equal(copied, 2);
  assert.equal(readFileSync(path.join(out, "h@1.0.0", "LICENSE"), "utf8"), "v1");
  assert.equal(readFileSync(path.join(out, "h@2.0.0", "LICENSE.md"), "utf8"), "v2");
});

test("a listed version without a path is reported", () => {
  const root = tmp();
  const v1 = pkgDir(root, "i1", { name: "i", version: "1.0.0", license: "MIT" }, { LICENSE: "v1" });
  const { problems } = collect(entry("i", ["1.0.0", "3.0.0"], [v1]), path.join(root, "out"), { exceptions: new Map() });
  assert.equal(problems.length, 1);
  assert.match(problems[0], /i@3\.0\.0/);
});

test("a file: dependency, which pnpm lists with version null, is collected under its package.json version", () => {
  const root = tmp();
  const dir = pkgDir(root, "k", { name: "@x/k", version: "0.1.0", license: "Apache-2.0" }, { LICENSE: "k" });
  const out = path.join(root, "out");
  const { copied, problems } = collect(entry("@x/k", [null], [dir], "Apache-2.0"), out, { exceptions: new Map() });
  assert.deepEqual(problems, []);
  assert.equal(copied, 1);
  assert.equal(readFileSync(path.join(out, "@x/k@0.1.0", "LICENSE"), "utf8"), "k");
});

test("a version null without any path is reported", () => {
  const root = tmp();
  const { problems } = collect(entry("@x/l", [null], []), path.join(root, "out"), { exceptions: new Map() });
  assert.equal(problems.length, 1);
  assert.match(problems[0], /@x\/l/);
});

test("an empty list is refused", () => {
  const root = tmp();
  assert.match(collect({}, path.join(root, "out")).problems.join("\n"), /names no package/);
  assert.match(collect({ MIT: [] }, path.join(root, "out")).problems.join("\n"), /names no package/);
});

test("the command exits non-zero on an empty list", () => {
  const root = tmp();
  const input = path.join(root, "list.json");
  writeFileSync(input, "{}");
  const r = spawnSync(process.execPath, [path.join(here, "collect-licenses.mjs"), input, path.join(root, "out")], { encoding: "utf8" });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /names no package/);
});

test("the command exits non-zero on a package without a licence file", () => {
  const root = tmp();
  const dir = pkgDir(root, "j", { name: "j", version: "1.0.0", license: "MIT" });
  const input = path.join(root, "list.json");
  writeFileSync(input, JSON.stringify(entry("j", ["1.0.0"], [dir])));
  const r = spawnSync(process.execPath, [path.join(here, "collect-licenses.mjs"), input, path.join(root, "out")], { encoding: "utf8" });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /j@1\.0\.0/);
});

// The recorded exceptions match the installed packages' metadata: MIT, no licence file, and the holder is the one the
// named field of package.json gives (or none). Needs the installed ui/node_modules.
test("every recorded exception is verifiable in node_modules", (t) => {
  const store = path.join(here, "..", "node_modules", ".pnpm");
  if (!existsSync(store)) {
    t.skip("ui/node_modules is not installed");
    return;
  }
  const found = new Map();
  for (const entryDir of readdirSync(store)) {
    const nm = path.join(store, entryDir, "node_modules");
    if (!existsSync(nm)) continue;
    for (const top of readdirSync(nm)) {
      const dirs = top.startsWith("@") ? readdirSync(path.join(nm, top)).map((s) => path.join(nm, top, s)) : [path.join(nm, top)];
      for (const dir of dirs) {
        const pj = path.join(dir, "package.json");
        if (!existsSync(pj)) continue;
        const meta = JSON.parse(readFileSync(pj, "utf8"));
        const id = `${meta.name}@${meta.version}`;
        if (exceptions.has(id) && !found.has(id)) found.set(id, meta);
      }
    }
  }
  for (const [id, exc] of exceptions) {
    const meta = found.get(id);
    assert.ok(meta, `${id} is not installed`);
    assert.equal(meta.license, "MIT", `${id} license`);
    assert.equal(holderOf(meta, exc.source), exc.holder, `${id} holder from ${exc.source}`);
  }
});
