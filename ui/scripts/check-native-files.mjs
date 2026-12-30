// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Fails when a folder holds a native file: an addon (*.node), a shared library (*.so, *.so.1.2) or any ELF file.
//
//   node scripts/check-native-files.mjs .next/standalone
//
// ui/Dockerfile builds once, on the platform of the builder, and copies the output into the image of every platform
// (issue #660). That is sound only while the output holds JavaScript and data; a native file would be the builder's.
// Tests: node --test scripts/check-native-files.test.mjs
import { closeSync, openSync, readdirSync, readSync, realpathSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

const nativeName = /\.node$|\.so(\.\d+)*$/;
const elfMagic = Buffer.from([0x7f, 0x45, 0x4c, 0x46]);

function isElf(file) {
  const fd = openSync(file, "r");
  try {
    const head = Buffer.alloc(elfMagic.length);
    return readSync(fd, head, 0, head.length, 0) === head.length && head.equals(elfMagic);
  } finally {
    closeSync(fd);
  }
}

/** Walks `root` and returns how many files it read and the problems found. Throws when a file cannot be read. */
export function check(root) {
  const problems = [];
  let checked = 0;
  const realRoot = realpathSync(root);
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      const rel = path.relative(realRoot, full);
      if (entry.isDirectory()) {
        walk(full);
      } else if (entry.isSymbolicLink()) {
        // pnpm links its packages. A link inside the tree is not followed: its target is walked at its own place. One
        // that leaves the tree would point at something this check has not seen.
        const target = path.relative(realRoot, realpathSync(full));
        if (target === ".." || target.startsWith(`..${path.sep}`) || path.isAbsolute(target)) {
          problems.push(`${rel}: a link to a place outside the folder`);
        } else if (nativeName.test(entry.name)) {
          problems.push(`${rel}: a link named like a native file`);
        }
      } else {
        checked++;
        if (nativeName.test(entry.name)) problems.push(`${rel}: a native file by its name`);
        else if (isElf(full)) problems.push(`${rel}: an ELF file`);
      }
    }
  };
  walk(realRoot);
  if (checked === 0) problems.push("the folder holds no file");
  return { checked, problems };
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const args = process.argv.slice(2);
  if (args.length !== 1) {
    console.error("usage: node scripts/check-native-files.mjs <folder>");
    process.exit(2);
  }
  let result;
  try {
    result = check(args[0]);
  } catch (err) {
    console.error(`check-native-files: cannot check ${args[0]}: ${err.message}`);
    process.exit(1);
  }
  if (result.problems.length > 0) {
    console.error(`check-native-files: ${result.problems.length} problem(s) in ${args[0]}:\n  ${result.problems.join("\n  ")}`);
    process.exit(1);
  }
  console.log(`check-native-files: ${result.checked} file(s) in ${args[0]}, none native`);
}
