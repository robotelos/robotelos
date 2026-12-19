#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Every documentation URL that ever shipped must still resolve in the built site,
// either as a page or as a Hugo alias that redirects to a page.
//
//   node scripts/docs-redirect-check.mjs [buildDir]    (default: public)
//
// scripts/data/docs-legacy-urls.json lists the URLs. Add a URL when a page ships;
// never remove one.
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { inferBasePath, stripBasePath } from "./lib/base-path.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const build = resolve(process.argv[2] || join(here, "..", "public"));
const legacy = JSON.parse(readFileSync(join(here, "data", "docs-legacy-urls.json"), "utf8"));
const rootHTML = existsSync(join(build, "index.html")) ? readFileSync(join(build, "index.html"), "utf8") : "";
const basePath = inferBasePath(rootHTML);

const fileFor = (url) => join(build, url.replace(/^\//, ""), "index.html");
const failures = [];
let redirected = 0;

for (const url of legacy) {
  const file = fileFor(url);
  if (!existsSync(file)) {
    failures.push(`${url}: no page and no alias`);
    continue;
  }
  const html = readFileSync(file, "utf8");
  const m = html.match(/http-equiv=["']?refresh["']?[^>]*url=([^"'>\s]+)/i);
  if (!m) continue; // a real page
  redirected++;
  let target;
  try {
    target = new URL(m[1], "https://x.invalid" + url).pathname;
  } catch {
    failures.push(`${url}: unreadable redirect ${m[1]}`);
    continue;
  }
  const tfile = fileFor(stripBasePath(target, basePath));
  if (!existsSync(tfile)) failures.push(`${url}: redirects to ${target}, which does not exist`);
  else if (/http-equiv=["']?refresh/i.test(readFileSync(tfile, "utf8"))) {
    failures.push(`${url}: redirects to ${target}, which is itself a redirect`);
  }
}

console.log(`${legacy.length} legacy URLs, ${redirected} redirected, ${failures.length} failing`);
for (const f of failures) console.log("  " + f);
process.exit(failures.length ? 1 : 0);
