#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
import { chromium } from "playwright";

const base = process.env.BASE_URL || "http://127.0.0.1:1313";
const paths = ["/", "/platform/", "/ecosystem/", "/enterprise/", "/docs/getting-started/quickstart/"];
const widths = [390, 768, 1024, 1440];

const browser = await chromium.launch();
let failed = false;

for (const path of paths) {
for (const w of widths) {
  const page = await browser.newPage({ viewport: { width: w, height: 900 } });
  await page.goto(`${base}${path}`, { waitUntil: "networkidle" });
  await page.waitForTimeout(500);
  const r = await page.evaluate(() => {
    const box = (sel) => {
      const el = document.querySelector(sel);
      if (!el) return null;
      const b = el.getBoundingClientRect();
      return { t: b.top, b: b.bottom, h: b.height };
    };
    const nav = box(".robotelos-navbar");
    const jump = box(".home-jump");
    const row2 = box(".robotelos-navbar__nav");
    const overlap = (a, c) => a && c && a.t < c.b - 1 && c.t < a.b - 1;
    const headerVar = getComputedStyle(document.documentElement).getPropertyValue("--robotelos-header-height").trim();
    const jumpEl = document.querySelector(".home-jump");
    const jumpPos = jumpEl ? getComputedStyle(jumpEl).position : "";
    const mainEl = document.querySelector(".td-main main");
    const mainPt = mainEl ? getComputedStyle(mainEl).paddingTop : "";
    const hero = document.querySelector(".marketing-hero, .hero--premium");
    const heroTop = hero ? hero.getBoundingClientRect().top : null;
    return {
      headerVar,
      jumpPos,
      mainPt,
      heroTop,
      nav,
      jump,
      row2,
      navJumpOverlap: overlap(nav, jump),
      jumpBelowNav: jump && nav ? jump.t >= nav.b - 2 : !jump,
      row2Clipped: row2 && nav && row2.h > 0 ? row2.h < 28 : false,
      menuCollapsed: row2 ? row2.h === 0 : false,
      heroUnderHeader: heroTop != null && heroTop < nav.b - 8,
    };
  });
  if (r.jump) {
    // The jump bar must stay pinned under the header after a jump, and the target must clear both bars.
    const link = page.locator(".home-jump__link[href^='#']").last();
    const target = (await link.getAttribute("href")).slice(1);
    await link.click();
    await page.waitForTimeout(1500);
    r.afterJump = await page.evaluate((id) => {
      const header = document.querySelector(".robotelos-header").getBoundingClientRect();
      const jump = document.querySelector(".home-jump").getBoundingClientRect();
      const t = document.getElementById(id).getBoundingClientRect();
      const active = [...document.querySelectorAll(".home-jump__link.is-active")].map((l) => l.getAttribute("href"));
      return {
        target: id,
        scrollY: Math.round(window.scrollY),
        headerBottom: Math.round(header.bottom),
        jumpTop: Math.round(jump.top),
        jumpBottom: Math.round(jump.bottom),
        targetTop: Math.round(t.top),
        pinned: Math.abs(jump.top - header.bottom) <= 2,
        targetClear: t.top >= jump.bottom - 1,
        activeIsTarget: active.length === 1 && active[0] === "#" + id,
      };
    }, target);
  }
  if (r.menuCollapsed) {
    await page.click("[data-nav-toggle]");
    await page.waitForTimeout(300);
    r.menuOpensLinks = await page.evaluate(() => {
      const b = document.querySelector(".robotelos-navbar__nav").getBoundingClientRect();
      return b.height > 200;
    });
  }
  console.log(path, w, JSON.stringify(r, null, 2));
  if (r.navJumpOverlap || !r.jumpBelowNav || r.row2Clipped || r.heroUnderHeader || r.menuOpensLinks === false) failed = true;
  if (r.afterJump && (!r.afterJump.pinned || !r.afterJump.targetClear || !r.afterJump.activeIsTarget)) failed = true;
}
}

await browser.close();
process.exit(failed ? 1 : 0);