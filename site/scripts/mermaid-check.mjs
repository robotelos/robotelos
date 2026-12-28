#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Every Mermaid diagram in the built site must parse, and its page must load the
// script that draws it. A page without a diagram must not load that script.
//
//   node scripts/mermaid-check.mjs [buildDir]
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import mermaid from "mermaid";

const root = resolve(process.argv[2] || join(dirname(fileURLToPath(import.meta.url)), "..", "public"));
const entities = { amp: "&", lt: "<", gt: ">", quot: '"' };
const decode = (html) =>
  html.replace(/&(?:#(\d+)|#x([0-9a-f]+)|(\w+));/gi, (match, decimal, hex, name) =>
    name ? (entities[name] ?? match) : String.fromCodePoint(decimal ? Number(decimal) : Number.parseInt(hex, 16)),
  );

let diagrams = 0;
const failures = [];
for (const file of readdirSync(root, { recursive: true }).filter((name) => name.endsWith(".html"))) {
  const html = readFileSync(join(root, file), "utf8");
  const sources = [...html.matchAll(/<pre class="?mermaid"?>([\s\S]*?)<\/pre>/g)].map((match) => decode(match[1]));
  const scripts = [...html.matchAll(/<script[^>]*\ssrc="?[^">\s]*\/js\/mermaid[.-]/g)].length;
  if (scripts !== (sources.length > 0 ? 2 : 0)) {
    failures.push(`${file}: ${sources.length} diagrams, but ${scripts} of the 2 Mermaid scripts`);
  }
  for (const source of sources) {
    diagrams++;
    try {
      await mermaid.parse(source);
    } catch (error) {
      failures.push(`${file}: ${error.message}`);
    }
  }
}
if (diagrams === 0) failures.push(`${root}: no diagrams`);
for (const failure of failures) console.error(failure);
console.log(`${diagrams} diagrams, ${failures.length} failing`);
process.exitCode = failures.length > 0 ? 1 : 0;
