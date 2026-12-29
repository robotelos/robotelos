#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Opens every generated architecture page in a browser, at the width of a desktop and of
// a phone. Each page must have its styles, a title, a navigation and content, must not
// scroll sideways, and must draw its diagrams.
//
//   node scripts/architecture-browser-check.mjs [buildDir]
//
// CHROMIUM_PATH names an installed Chrome to use instead of the browser of Playwright.
import { createServer } from "node:http";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, extname, join, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const root = resolve(process.argv[2] || join(dirname(fileURLToPath(import.meta.url)), "..", "public"));
const types = { ".html": "text/html; charset=utf-8", ".css": "text/css", ".js": "text/javascript", ".svg": "image/svg+xml", ".json": "application/json" };
const pages = readdirSync(root, { recursive: true })
  .filter((name) => name.endsWith("index.html") && /class="?arc arc--/.test(readFileSync(join(root, name), "utf8")))
  .map((name) => `/${name.split(sep).join("/").replace(/index\.html$/, "")}`);
// A build for a path such as /robotelos/ names its files with that path.
const home = readFileSync(join(root, "architecture", "index.html"), "utf8");
const base = home.match(/href="?((?:\/[^"\s>]*)?)\/architecture\/["\s>]/)?.[1] ?? "";

const server = createServer((request, response) => {
  let path = decodeURIComponent(new URL(request.url, "http://localhost").pathname);
  if (base && path.startsWith(`${base}/`)) path = path.slice(base.length);
  const file = resolve(join(root, path.endsWith("/") ? `${path}index.html` : path));
  try {
    if (!file.startsWith(root + sep)) throw new Error("outside of the build");
    const body = readFileSync(file);
    response.writeHead(200, { "content-type": types[extname(file)] ?? "application/octet-stream" }).end(body);
  } catch {
    response.writeHead(404).end();
  }
});
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const origin = `http://127.0.0.1:${server.address().port}`;

function inspect() {
  const problems = [];
  const content = document.querySelector(".arc-content");
  const title = document.querySelector(".arc h1");
  if (!title?.textContent.trim() || title.getBoundingClientRect().height === 0) problems.push("no title");
  if (document.querySelectorAll("#td-section-nav a").length < 20) problems.push("no navigation");
  if (!content?.textContent.trim()) problems.push("no content");
  if (!getComputedStyle(document.querySelector(".arc")).getPropertyValue("--arc-card")) problems.push("no styles");
  const wide = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  if (wide > 1) problems.push(`scrolls sideways by ${wide} px`);
  for (const diagram of document.querySelectorAll("pre.mermaid")) {
    const box = diagram.querySelector("svg")?.getBoundingClientRect();
    if (!box || box.width < 50 || box.height < 30) problems.push("a diagram is not drawn");
  }
  const text = content?.innerText ?? "";
  for (const raw of ["[!note]", "unresolved target", "{{<", "HAHAHUGOSHORTCODE"]) {
    if (text.includes(raw)) problems.push(`shows ${raw}`);
  }
  return problems;
}

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
const failures = [];
const queue = [...pages];
async function work() {
  const page = await browser.newPage();
  // The pages must work without the scripts and fonts of other hosts.
  await page.route((url) => url.origin !== origin, (route) => route.abort());
  for (let path = queue.shift(); path; path = queue.shift()) {
    try {
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(origin + base + path, { waitUntil: "load" });
      await page
        .waitForFunction(() => [...document.querySelectorAll("pre.mermaid")].every((diagram) => diagram.querySelector("svg")), null, { timeout: 20000 })
        .catch(() => {});
      for (const width of [1280, 390]) {
        await page.setViewportSize({ width, height: 900 });
        for (const problem of await page.evaluate(inspect)) failures.push(`${path} at ${width} px: ${problem}`);
      }
    } catch (error) {
      failures.push(`${path}: ${error.message}`);
    }
  }
}
await Promise.all(Array.from({ length: 4 }, work));
await browser.close();
server.close();
if (pages.length < 100) failures.push(`only ${pages.length} architecture pages found`);
for (const failure of failures.sort()) console.error(failure);
console.log(`${pages.length} architecture pages opened, ${failures.length} problems`);
process.exitCode = failures.length > 0 ? 1 : 0;
