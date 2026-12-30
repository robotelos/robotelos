// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Copies the licence texts of the production npm packages of ui/ (including those of sdk/control-api-ts, which pnpm
// installs as a dependency of the UI) into one folder of the UI image, /licenses/<name>@<version>/ (issue #660).
//
//   pnpm licenses list --prod --json > licenses.json
//   node scripts/collect-licenses.mjs licenses.json <output dir>
//
// Fails when the list is empty, or a listed package has no licence file and is not an exception below. Whether a
// licence is allowed is not decided here: that is the licence check of the release (PR B of #660).
// Tests: node --test scripts/collect-licenses.test.mjs
import { copyFileSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

// Packages whose published tarball carries no licence file. Each must declare "MIT" in its package.json; the image then
// carries a notice with the standard MIT text instead. `holder` is the copyright holder exactly as the package.json field
// `source` names it, or null when that field is absent (then the notice says no holder is named). Never write a holder
// the metadata does not give: collect() checks it against the installed package.json and fails on a mismatch.
export const exceptions = new Map([
  ["@uiw/codemirror-extensions-basic-setup@4.25.14", { holder: "kenny wong <wowohoo@qq.com>", source: "author" }],
  ["@uiw/codemirror-theme-github@4.25.14", { holder: "kenny wong <wowohoo@qq.com>", source: "author" }],
  ["@uiw/codemirror-themes@4.25.14", { holder: "kenny wong <wowohoo@qq.com>", source: "author" }],
  ["@uiw/react-codemirror@4.25.14", { holder: "kenny wong <wowohoo@qq.com>", source: "author" }],
  ["client-only@0.0.1", { holder: null, source: "author" }],
  ["react-remove-scroll-bar@2.3.8", { holder: "Anton Korzunov <thekashey@gmail.com>", source: "author" }],
  ["server-only@0.0.1", { holder: null, source: "author" }],
]);

const mitText = `Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`;

const licenceFile = /^(licen[cs]e|copying|notice|unlicense)(\b|[._-]|$)/i;

/** The licence files at the top of one package folder. */
export function licenceFiles(dir) {
  return readdirSync(dir).filter((f) => licenceFile.test(f) && statSync(path.join(dir, f)).isFile()).sort();
}

/** The holder the package.json field `source` names ("name <email>" for an object), or null when it names none. */
export function holderOf(meta, source) {
  const v = meta[source];
  if (v == null || v === "") return null;
  if (typeof v === "string") return v;
  if (typeof v === "object" && typeof v.name === "string" && v.name !== "") return v.email ? `${v.name} <${v.email}>` : v.name;
  return null;
}

/** The notice written for an exception, from the checked metadata only. */
function notice(meta, exc) {
  const head = exc.holder
    ? `The published package carries no licence file. Its package.json declares MIT and names\n` +
      `${exc.holder} in the "${exc.source}" field of its package.json.\n`
    : `The published package carries no licence file: the package declares MIT and names no copyright holder.\n`;
  return `Package: ${meta.name}\nVersion: ${meta.version}\n${head}\nMIT License\n\n${mitText}`;
}

/**
 * Copies the texts into `out` and returns how many packages were written and the problems found: an empty list, a
 * listed version without an installed path, a package without a licence file that is no exception, and an exception
 * whose package.json does not declare MIT or does not name the recorded holder. It does not throw on these.
 */
export function collect(list, out, { exceptions: allowed = exceptions } = {}) {
  const problems = [];
  const done = new Set();
  let copied = 0;
  let listed = 0;
  for (const packages of Object.values(list ?? {})) {
    for (const pkg of packages ?? []) {
      listed++;
      // pnpm lists each distinct version once but every installation path: read the version from each path.
      const seen = new Set();
      for (const dir of pkg.paths ?? []) {
        const meta = JSON.parse(readFileSync(path.join(dir, "package.json"), "utf8"));
        const id = `${meta.name}@${meta.version}`;
        seen.add(meta.version);
        if (done.has(id)) continue;
        done.add(id);
        const target = path.join(out, id);
        const files = licenceFiles(dir);
        if (files.length > 0) {
          mkdirSync(target, { recursive: true });
          for (const f of files) copyFileSync(path.join(dir, f), path.join(target, f));
          copied++;
          continue;
        }
        const exc = allowed.get(id);
        if (!exc) {
          problems.push(`${id} (${pkg.license}): no licence file and no exception`);
          continue;
        }
        if (meta.license !== "MIT") {
          problems.push(`${id}: an exception needs package.json license "MIT", got ${JSON.stringify(meta.license)}`);
          continue;
        }
        const holder = holderOf(meta, exc.source);
        if (holder !== exc.holder) {
          problems.push(`${id}: the recorded holder ${JSON.stringify(exc.holder)} is not what package.json "${exc.source}" names (${JSON.stringify(holder)})`);
          continue;
        }
        mkdirSync(target, { recursive: true });
        writeFileSync(path.join(target, "LICENSE"), notice(meta, exc));
        copied++;
      }
      for (const v of pkg.versions ?? []) {
        // A file: dependency is listed with version null; its path's package.json gives the version.
        const covered = v === null ? seen.size > 0 : seen.has(v);
        if (!covered) problems.push(`${pkg.name}@${v}: listed without an installed path`);
      }
    }
  }
  if (listed === 0) problems.push("the list names no package");
  return { copied, problems };
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const [input, out] = process.argv.slice(2);
  if (!input || !out) {
    console.error("usage: node scripts/collect-licenses.mjs <pnpm licenses list --prod --json output> <output dir>");
    process.exit(2);
  }
  const { copied, problems } = collect(JSON.parse(readFileSync(input, "utf8")), out);
  if (problems.length > 0) {
    console.error(`collect-licenses: ${problems.length} problem(s):\n  ${problems.join("\n  ")}`);
    process.exit(1);
  }
  console.log(`collect-licenses: ${copied} package(s) to ${out}`);
}
