// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Fails when a production npm package is not under an allowed licence (issue #660, ADR 0008 decision 4).
//
//   pnpm licenses list --prod --json > licenses.json
//   node scripts/check-licenses.mjs licenses.json
//
// Runs in ui/Dockerfile, ci.yml (web-e2e) and license.yml, for ui/ and sdk/control-api-ts/. Anything it cannot judge
// fails: an unknown or missing licence, a licence expression, an empty list, a list of another shape. pnpm guesses a
// licence from the text of the licence file and lets the old field `licenses` override `license`, so its answer counts
// only when the `license` of every installed package.json says the same and there is no `licenses`.
// Tests: node --test scripts/check-licenses.test.mjs
import { readFileSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

// The list of scripts/dependency-licenses.ps1; internal/architecture/npm_licenses_test.go keeps the two equal.
export const allowed = ["Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MIT", "0BSD", "Unlicense", "Zlib"];

// Package name to the one other licence it may have. Approved by the owner on 2026-12-30, recorded in ADR 0008. A new
// entry needs a recorded decision.
export const exceptions = new Map([["caniuse-lite", "CC-BY-4.0"]]);

const isObject = (v) => typeof v === "object" && v !== null && !Array.isArray(v);

/** What is wrong with the package.json in `dir` of a package reported under `license` (null when nothing), and its version. */
function checkManifest(dir, license) {
  let meta;
  try {
    meta = JSON.parse(readFileSync(path.join(dir, "package.json"), "utf8"));
  } catch (err) {
    return { problem: `cannot read package.json in ${JSON.stringify(dir)}: ${err.message}` };
  }
  if (!isObject(meta)) return { problem: `package.json in ${dir} is not an object` };
  const { version } = meta;
  if ("licenses" in meta) return { version, problem: "package.json has the field licenses, only license is accepted" };
  if (meta.license !== license) {
    return { version, problem: `package.json has the license ${JSON.stringify(meta.license) ?? "(missing)"}, pnpm reports ${license}` };
  }
  return { version, problem: null };
}

/** Checks the parsed list; returns how many packages it saw and the problems of each package or group that does not pass. */
export function check(list) {
  const problems = [];
  let checked = 0;
  if (!isObject(list)) return { checked, problems: ["the list is not an object of licence groups"] };
  for (const [group, packages] of Object.entries(list)) {
    if (!Array.isArray(packages) || packages.length === 0) {
      problems.push(`the group ${JSON.stringify(group)} is not a list of packages`);
      continue;
    }
    for (const pkg of packages) {
      checked++;
      if (!isObject(pkg) || typeof pkg.name !== "string" || pkg.name === "" || !Array.isArray(pkg.versions) || pkg.versions.length === 0) {
        problems.push(`the group ${JSON.stringify(group)} has an entry without a name or versions: ${JSON.stringify(pkg)}`);
        continue;
      }
      const id = `${pkg.name}@${pkg.versions.join(",")}`;
      if (typeof pkg.license !== "string" || pkg.license === "") {
        problems.push(`${id}: no licence`);
      } else if (pkg.license !== group) {
        problems.push(`${id}: licence ${pkg.license} listed in the group ${group}`);
      } else if (!allowed.includes(pkg.license) && exceptions.get(pkg.name) !== pkg.license) {
        problems.push(`${id}: licence ${pkg.license} is not allowed`);
      } else {
        const paths = Array.isArray(pkg.paths) ? pkg.paths : [];
        const seen = new Set();
        for (const dir of paths) {
          const { version, problem } = checkManifest(dir, pkg.license);
          if (typeof version === "string") seen.add(version);
          if (problem) problems.push(`${version === undefined ? id : `${pkg.name}@${version}`}: ${problem}`);
        }
        for (const v of pkg.versions) {
          // A file: dependency is listed with version null; a readable package.json of any version is enough.
          const covered = v === null ? seen.size > 0 : seen.has(v);
          if (!covered) problems.push(`${pkg.name}@${v}: listed without an installed path whose package.json has this version`);
        }
      }
    }
  }
  if (checked === 0) problems.push("the list names no package");
  return { checked, problems };
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const args = process.argv.slice(2);
  if (args.length !== 1) {
    console.error("usage: node scripts/check-licenses.mjs <pnpm licenses list --prod --json output>");
    process.exit(2);
  }
  let result;
  try {
    result = check(JSON.parse(readFileSync(args[0], "utf8")));
  } catch (err) {
    console.error(`check-licenses: cannot read ${args[0]}: ${err.message}`);
    process.exit(1);
  }
  if (result.problems.length > 0) {
    console.error(`check-licenses: ${result.problems.length} problem(s):\n  ${result.problems.join("\n  ")}`);
    process.exit(1);
  }
  console.log(`check-licenses: ${result.checked} package(s), all allowed`);
}
