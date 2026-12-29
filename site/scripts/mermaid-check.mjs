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
import { decodeEntities, startTags } from "./lib/html-tags.mjs";

const root = resolve(process.argv[2] || join(dirname(fileURLToPath(import.meta.url)), "..", "public"));
let diagrams = 0;
const failures = [];
for (const file of readdirSync(root, { recursive: true }).filter((name) => name.endsWith(".html"))) {
  const html = readFileSync(join(root, file), "utf8");
  const tags = startTags(html);
  const sources = tags
    .filter((tag) => tag.name === "pre" && tag.attributes.get("class")?.split(/\s+/).includes("mermaid"))
    .map((tag) => decodeEntities(html.slice(tag.end, html.indexOf("</pre>", tag.end))));
  const scripts = tags.filter((tag) => tag.name === "script" && /\/js\/mermaid[.-]/.test(tag.attributes.get("src") ?? "")).length;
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
