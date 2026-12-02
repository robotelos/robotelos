#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Measures spacing that reads as cramped: button rows too close to the content above them,
// neighbouring buttons that almost touch, and text blocks that sit on each other.
// Usage: BASE_URL=http://127.0.0.1:1313 node scripts/spacing-audit.mjs [path...]

import { chromium } from "playwright";

const BASE = process.env.BASE_URL || "http://127.0.0.1:1313";
const PATHS = process.argv.slice(2).length
  ? process.argv.slice(2)
  : ["/", "/platform/", "/solutions/", "/ecosystem/", "/enterprise/", "/developers/", "/community/", "/blog/", "/tour/", "/product/", "/resources/"];
const WIDTHS = [1440, 390];

// Minimum gaps in CSS pixels.
const MIN = { actionsAbove: 20, buttonGap: 10, textAbove: 8 };

const browser = await chromium.launch();
let failures = 0;
for (const width of WIDTHS) {
  const page = await browser.newPage({ viewport: { width, height: 900 } });
  for (const path of PATHS) {
    const res = await page.goto(BASE + path, { waitUntil: "load" });
    if (!res || res.status() >= 400) continue;
    const issues = await page.evaluate((MIN) => {
      const out = [];
      const visible = (el) => {
        const r = el.getBoundingClientRect();
        const cs = getComputedStyle(el);
        return r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none";
      };
      const prevVisible = (el) => {
        let p = el.previousElementSibling;
        while (p && (!visible(p) || getComputedStyle(p).position === "absolute")) p = p.previousElementSibling;
        return p;
      };
      const name = (el) => {
        const t = (el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
        return `${el.tagName.toLowerCase()}.${[...el.classList].join(".")} "${t}"`;
      };
      const scope = document.querySelector(".td-main") || document.body;

      // Button rows: gap to the block above.
      const rows = new Set();
      scope.querySelectorAll(".btn").forEach((b) => {
        if (!visible(b) || b.closest(".td-navbar, nav, header.robotelos-header")) return;
        let row = b.parentElement;
        while (row && row !== scope && getComputedStyle(row).display === "inline") row = row.parentElement;
        rows.add(row);
      });
      rows.forEach((row) => {
        const prev = prevVisible(row);
        if (prev) {
          const gap = row.getBoundingClientRect().top - prev.getBoundingClientRect().bottom;
          if (gap < MIN.actionsAbove && gap > -4) out.push(`actions ${Math.round(gap)}px below ${name(prev)}`);
        }
        const btns = [...row.querySelectorAll(":scope > .btn")].filter(visible);
        for (let i = 1; i < btns.length; i++) {
          const a = btns[i - 1].getBoundingClientRect();
          const b = btns[i].getBoundingClientRect();
          const sameLine = Math.abs(a.top - b.top) < 4;
          const gap = sameLine ? b.left - a.right : b.top - a.bottom;
          if (gap < MIN.buttonGap) out.push(`buttons ${Math.round(gap)}px apart: ${name(btns[i - 1])} / ${name(btns[i])}`);
        }
      });

      // Text that sits on the block above it.
      scope.querySelectorAll("h1, h2, h3, p, ul, ol, figure, pre").forEach((el) => {
        if (!visible(el) || el.closest("svg, .td-navbar, nav, .dev-tabs, .steps__step")) return;
        const prev = prevVisible(el);
        if (!prev || prev.contains(el)) return;
        const pr = prev.getBoundingClientRect();
        const r = el.getBoundingClientRect();
        if (Math.abs(r.left - pr.left) > 200) return;
        const gap = r.top - pr.bottom;
        if (gap >= 0 && gap < MIN.textAbove) out.push(`text ${Math.round(gap)}px below ${name(prev)}: ${name(el)}`);
      });
      return out;
    }, MIN);
    for (const i of issues) console.log(`${width} ${path} ${i}`);
    failures += issues.length;
  }
  await page.close();
}
await browser.close();
console.log(failures ? `Spacing audit: ${failures} issue(s)` : "Spacing audit: no issues");
process.exitCode = failures ? 1 : 0;
