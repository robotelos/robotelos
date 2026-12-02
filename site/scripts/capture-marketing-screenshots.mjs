#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
/**
 * Capture marketing pages for visual review. Requires: hugo server on BASE_URL,
 * `npx playwright install chromium` once.
 *
 * Usage: BASE_URL=http://127.0.0.1:1313 node site/scripts/capture-marketing-screenshots.mjs
 */

import { chromium, devices } from "playwright";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const base = process.env.BASE_URL || "http://127.0.0.1:1313";
const root =
  process.env.SCREENSHOT_DIR ||
  path.join(path.dirname(fileURLToPath(import.meta.url)), "..", ".screenshots");
const routes = [
  { name: "home", path: "/" },
  { name: "platform", path: "/platform/" },
  { name: "tour", path: "/tour/" },
  { name: "developers", path: "/developers/" },
  { name: "ecosystem", path: "/ecosystem/" },
  { name: "solutions", path: "/solutions/" },
  { name: "enterprise", path: "/enterprise/" },
  { name: "community", path: "/community/" },
];

fs.mkdirSync(root, { recursive: true });

const browser = await chromium.launch();
const desktop = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const mobile = await browser.newContext({ ...devices["iPhone 13"], viewport: devices["iPhone 13"].viewport });

const report = [];

for (const route of routes) {
  const url = `${base}${route.path}`;
  for (const [label, ctx] of [
    ["desktop", desktop],
    ["mobile", mobile],
  ]) {
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(url, { waitUntil: "networkidle", timeout: 60_000 });
    const out = path.join(root, `${route.name}-${label}.png`);
    await page.screenshot({ path: out, fullPage: true });
    const h1 = await page.locator("h1").first().textContent();
    report.push({ route: route.path, label, h1: h1?.trim(), errors, file: out });
    await page.close();
  }
}

await browser.close();
const reportPath = path.join(root, "report.json");
fs.writeFileSync(reportPath, JSON.stringify(report, null, 2));
console.log(`Wrote ${report.length} screenshots to ${root}`);
for (const row of report) {
  if (row.errors.length) console.warn(row.file, row.errors);
}