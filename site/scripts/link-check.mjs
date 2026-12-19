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
  const html = readFileSync(f, "utf8");
  pages.set(normalize(f), html);
  idsOf.set(normalize(f), new Set([...html.matchAll(/\sid=["']?([^"'\s>]+)/g)].map((m) => m[1])));
}

const broken = new Set();
const missing = new Set();
const external = /^(https?:|mailto:|tel:|javascript:|data:|\/\/)/;
for (const [file, html] of pages) {
  if (/http-equiv=["']?refresh/i.test(html)) continue;
  const rel = "/" + file.slice(root.length + 1).replace(/index\.html$/, "");
  for (const m of html.matchAll(/<a\s[^>]*?href=["']?([^"'\s>]+)/g)) {
    const href = m[1].replace(/&amp;/g, "&");
    if (external.test(href)) continue;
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
