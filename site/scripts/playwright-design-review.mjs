#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
/**
 * Visual + DOM design-system checks for the Hugo marketing site.
 *
 * Usage (with hugo serving): BASE_URL=http://127.0.0.1:1313 node site/scripts/playwright-design-review.mjs
 */

import { chromium } from "playwright";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const base = process.env.BASE_URL || "http://127.0.0.1:1313";
const root =
  process.env.SCREENSHOT_DIR ||
  path.join(path.dirname(fileURLToPath(import.meta.url)), "..", ".screenshots");
const routes = [
  { name: "home", path: "/", checks: ["hero", "illustrations"] },
  { name: "platform", path: "/platform/", checks: ["premium", "fleet"] },
  { name: "tour", path: "/tour/", checks: ["premium"] },
  { name: "developers", path: "/developers/", checks: ["premium"] },
  { name: "solutions", path: "/solutions/", checks: ["premium"] },
  { name: "enterprise", path: "/enterprise/", checks: ["premium"] },
  { name: "ecosystem", path: "/ecosystem/", checks: ["premium"] },
  { name: "community", path: "/community/", checks: ["premium"] },
];

fs.mkdirSync(root, { recursive: true });

function parseRgbTriplet(color) {
  const m = /rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/.exec(color);
  if (!m) return null;
  return [Number(m[1]), Number(m[2]), Number(m[3])];
}

/** Violet primary (~101,88,211) vs legacy cyan (~6,182,212). */
function isVioletish(rgb) {
  if (!rgb) return false;
  const [r, g, b] = rgb;
  return r > 70 && r < 140 && g < 120 && b > 160;
}

const browser = await chromium.launch();
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await ctx.newPage();
const failures = [];
const report = [];

for (const route of routes) {
  const url = `${base}${route.path}`;
  const errors = [];
  page.removeAllListeners("pageerror");
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(url, { waitUntil: "networkidle", timeout: 60_000 });
  await page.waitForFunction(() => getComputedStyle(document.documentElement).getPropertyValue("--robotelos-header-height").trim().length > 0, {
    timeout: 5000,
  }).catch(() => {});
  const shot = path.join(root, `review-${route.name}.png`);
  await page.screenshot({ path: shot, fullPage: false });

  const row = { route: route.path, url, screenshot: shot, errors, assertions: {} };

  if (route.path === "/") {
    const overlap = await page.evaluate(() => {
      function box(sel) {
        const el = document.querySelector(sel);
        if (!el) return null;
        const r = el.getBoundingClientRect();
        return { top: r.top, bottom: r.bottom, height: r.height };
      }
      const nav = box(".robotelos-navbar");
      const jump = box(".home-jump");
      const actions = box(".robotelos-navbar__actions");
      const navScroll = box(".td-navbar-nav-scroll");
      if (!nav || !jump) return { ok: false, reason: "missing nav or jump" };
      const jumpBelowNav = jump.top >= nav.bottom - 2;
      const actionsInNav = actions ? actions.bottom <= nav.bottom + 2 && actions.top >= nav.top - 2 : true;
      const scrollClip = navScroll ? navScroll.height >= 32 : true;
      return { ok: jumpBelowNav && actionsInNav && scrollClip, nav, jump, actions, navScroll };
    });
    row.assertions.navLayout = overlap;
    if (!overlap.ok) {
      failures.push(`${route.path}: nav/jump overlap detected (${JSON.stringify(overlap)})`);
    }
  }

  if (route.checks.includes("hero")) {
    const h1 = await page.locator("h1").first().textContent();
    row.assertions.heroHeadline = h1?.trim() ?? "";
    if (!/Durable agents/i.test(row.assertions.heroHeadline)) {
      failures.push(`${route.path}: missing expected hero headline`);
    }
  }

  if (route.checks.includes("fleet")) {
    const fleet = page.locator("#fleets");
    row.assertions.fleetVisible = await fleet.isVisible();
    if (!row.assertions.fleetVisible) failures.push(`${route.path}: #fleets section missing`);
    const fleetImg = page.locator('#fleets img[src*="fleet"]');
    row.assertions.fleetIllustration = (await fleetImg.count()) > 0;
    if (!row.assertions.fleetIllustration) failures.push(`${route.path}: fleet illustration missing`);
  }

  if (route.checks.includes("illustrations")) {
    const count = await page.locator('img[src*="/design/illustrations/"], svg.xp, svg.venn, ol.steps').count();
    row.assertions.designIllustrations = count;
    if (count < 3) failures.push(`${route.path}: expected ≥3 design-system illustrations or diagrams, got ${count}`);
    row.assertions.heroDiagram = (await page.locator("#top svg.xp").count()) > 0;
    if (!row.assertions.heroDiagram) failures.push(`${route.path}: exploded hero diagram missing`);
  }

  if (route.checks.includes("premium")) {
    const hasPremium = await page.locator(".robotelos-home--premium").count();
    row.assertions.premiumRoot = hasPremium > 0;
    if (!row.assertions.premiumRoot) failures.push(`${route.path}: missing .robotelos-home--premium wrapper`);
  }

  const primaryBtn = page.locator(".robotelos-home--premium .btn--primary, .robotelos-home--premium a.btn--primary").first();
  if ((await primaryBtn.count()) > 0) {
    const paint = await primaryBtn.evaluate((el) => {
      const s = getComputedStyle(el);
      return { color: s.backgroundColor, image: s.backgroundImage };
    });
    const rgb = parseRgbTriplet(paint.color);
    const violet =
      isVioletish(rgb) ||
      /6558|5248|101,\s*88,\s*211|165,\s*180,\s*252/i.test(paint.image);
    row.assertions.primaryButtonViolet = violet;
    if (!violet && route.path === "/") {
      failures.push(`${route.path}: primary CTA is not violet-branded (${paint.image || paint.color})`);
    }
  }

  const tokenLink = await page.evaluate(() =>
    Boolean(
      [...document.querySelectorAll('link[rel="stylesheet"]')].some((l) =>
        String(l.href).includes("design/robotelos.css"),
      ),
    ),
  );
  row.assertions.robotelosCssLinked = tokenLink;
  if (!tokenLink) failures.push(`${route.path}: design/robotelos.css not linked`);

  if (errors.length) failures.push(`${route.path}: JS errors: ${errors.join("; ")}`);

  report.push(row);
}

await browser.close();

const reportPath = path.join(root, "design-review.json");
fs.writeFileSync(reportPath, JSON.stringify({ base, failures, report }, null, 2));

console.log(`Design review: ${failures.length ? "FAILED" : "PASSED"} (${report.length} routes)`);
console.log(`Report: ${reportPath}`);
for (const f of failures) console.error("  ✗", f);
if (failures.length) process.exit(1);