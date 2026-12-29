#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Checks every internal link and #anchor in a built site.
//
//   node scripts/link-check.mjs [buildDir]    (default: public)
//
// Redirect pages written for Hugo aliases are skipped as sources.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, normalize, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { inferBasePath, stripBasePath } from "./lib/base-path.mjs";
import { isRefresh, startTags } from "./lib/html-tags.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(process.argv[2] || join(here, "..", "public"));
const rootHTML = existsSync(join(root, "index.html")) ? readFileSync(join(root, "index.html"), "utf8") : "";
const basePath = inferBasePath(rootHTML);

const htmlFiles = [];
(function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) walk(p);
    else if (name.endsWith(".html")) htmlFiles.push(p);
  }
})(root);

const idsOf = new Map();
const pages = new Map();
for (const f of htmlFiles) {
  const tags = startTags(readFileSync(f, "utf8"));
  pages.set(normalize(f), tags);
  idsOf.set(normalize(f), new Set(tags.flatMap((tag) => tag.attributes.get("id") ?? [])));
}

const broken = new Set();
const missing = new Set();
const external = /^(https?:|mailto:|tel:|javascript:|data:|\/\/)/;
for (const [file, tags] of pages) {
  if (tags.some(isRefresh)) continue;
  const rel = "/" + file.slice(root.length + 1).replace(/index\.html$/, "");
  for (const tag of tags) {
    const href = tag.name === "a" ? tag.attributes.get("href") : "";
    if (!href || external.test(href)) continue;
    const [pathPart, frag] = href.split("#");
    let target = file;
    if (pathPart) {
      const url = stripBasePath(new URL(pathPart, "https://x.invalid" + rel).pathname, basePath);
      let t = join(root, decodeURIComponent(url));
      if (existsSync(t) && statSync(t).isDirectory()) t = join(t, "index.html");
      if (!existsSync(t)) {
        broken.add(`${rel} -> ${href}`);
        continue;
      }
      target = normalize(t);
    }
    if (frag && target.endsWith(".html") && !idsOf.get(target)?.has(decodeURIComponent(frag))) {
      missing.add(`${rel} -> ${href}`);
    }
  }
}
console.log(`${pages.size} pages, ${broken.size} broken links, ${missing.size} missing anchors`);
for (const b of [...broken].sort()) console.log("  broken  " + b);
for (const b of [...missing].sort()) console.log("  anchor  " + b);
process.exit(broken.size || missing.size ? 1 : 0);
