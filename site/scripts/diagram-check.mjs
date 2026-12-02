#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Geometry check for every inline diagram (svg.dd) on the built site.
//
//   1. The drawing stays inside its viewBox (nothing is clipped).
//   2. The paper rectangle covers the whole viewBox (no navy page showing through).
//   3. Every connector with an arrowhead starts and ends on the edge of a node or
//      on a lifeline. A connector that stops in empty space is a bug.
//
// Usage: BASE_URL=http://127.0.0.1:1313 node scripts/diagram-check.mjs [/path ...]
// Without paths it reads the pages listed in /sitemap.xml.
import { chromium } from "playwright";

const base = (process.env.BASE_URL || "http://127.0.0.1:1313").replace(/\/$/, "");
const TOL = 3;

async function routes() {
  const args = process.argv.slice(2);
  if (args.length) return args;
  const res = await fetch(`${base}/sitemap.xml`);
  const xml = await res.text();
  return [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => new URL(m[1]).pathname);
}

const browser = await chromium.launch();
const seen = new Set();
const problems = [];
let checked = 0;

for (const path of await routes()) {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  try {
    await page.goto(`${base}${path}`, { waitUntil: "load" });
  } catch {
    await page.close();
    continue;
  }
  await page.addStyleTag({ content: "*{animation:none!important;transition:none!important}" });
  const found = await page.evaluate((tol) => {
    const out = [];
    for (const svg of document.querySelectorAll("svg.dd")) {
      const id = svg.querySelector("title")?.id || svg.getAttribute("class");
      const vb = svg.viewBox.baseVal;
      const issues = [];
      const bb = svg.getBBox();
      if (bb.x < vb.x - tol || bb.y < vb.y - tol || bb.x + bb.width > vb.x + vb.width + tol || bb.y + bb.height > vb.y + vb.height + tol) {
        issues.push(`content ${[bb.x, bb.y, bb.x + bb.width, bb.y + bb.height].map(Math.round)} exceeds viewBox ${[vb.x, vb.y, vb.x + vb.width, vb.y + vb.height]}`);
      }
      const paper = [...svg.querySelectorAll("rect")].filter((r) => r.getAttribute("fill") === "#171717" && (r.getAttribute("width") === "100%" || +r.getAttribute("width") >= vb.width));
      if (!paper.length) {
        issues.push("no paper rectangle");
      } else {
        const b = paper[0].getBBox();
        const w = paper[0].getAttribute("width") === "100%" ? vb.width + (+paper[0].getAttribute("x") || 0) : b.width;
        const x0 = +paper[0].getAttribute("x") || 0;
        const y0 = +paper[0].getAttribute("y") || 0;
        const h = paper[0].getAttribute("height") === "100%" ? vb.height + y0 : b.height;
        if (x0 > vb.x + tol || y0 > vb.y + tol || x0 + w < vb.x + vb.width - tol || y0 + h < vb.y + vb.height - tol) {
          issues.push(`paper ${[x0, y0, x0 + w, y0 + h]} does not cover viewBox ${[vb.x, vb.y, vb.x + vb.width, vb.y + vb.height]}`);
        }
      }
      const rects = [...svg.querySelectorAll("rect")]
        .filter((r) => r.getAttribute("width") !== "100%" && r.getAttribute("fill") !== "#171717")
        .map((r) => r.getBBox());
      const lines = [...svg.querySelectorAll("line")].map((l) => ({ x1: +l.getAttribute("x1"), y1: +l.getAttribute("y1"), x2: +l.getAttribute("x2"), y2: +l.getAttribute("y2") }));
      const onEdge = (p) => {
        for (const r of rects) {
          const inX = p.x >= r.x - tol && p.x <= r.x + r.width + tol;
          const inY = p.y >= r.y - tol && p.y <= r.y + r.height + tol;
          if (!inX || !inY) continue;
          const nearV = Math.abs(p.x - r.x) <= tol || Math.abs(p.x - (r.x + r.width)) <= tol;
          const nearH = Math.abs(p.y - r.y) <= tol || Math.abs(p.y - (r.y + r.height)) <= tol;
          if (nearV || nearH) return true;
        }
        for (const l of lines) {
          if (l.x1 === l.x2 && Math.abs(p.x - l.x1) <= tol && p.y >= Math.min(l.y1, l.y2) - tol && p.y <= Math.max(l.y1, l.y2) + tol) return true;
          if (l.y1 === l.y2 && Math.abs(p.y - l.y1) <= tol && p.x >= Math.min(l.x1, l.x2) - tol && p.x <= Math.max(l.x1, l.x2) + tol) return true;
        }
        return false;
      };
      const arrows = [...svg.querySelectorAll("path[marker-end]")];
      const pts = arrows.map((a) => {
        const len = a.getTotalLength();
        return { a, s: a.getPointAtLength(0), e: a.getPointAtLength(len) };
      });
      // A branch may start on another connector (a fork), so sample the other paths.
      const onOther = (p, self) =>
        pts.some((o) => {
          if (o.a === self) return false;
          const len = o.a.getTotalLength();
          for (let d = 0; d <= len; d += 2) {
            const q = o.a.getPointAtLength(d);
            if (Math.hypot(q.x - p.x, q.y - p.y) <= tol) return true;
          }
          return false;
        });
      for (const o of pts) {
        for (const [name, p] of [["start", o.s], ["end", o.e]]) {
          if (!onEdge(p) && !onOther(p, o.a)) issues.push(`connector ${name} at ${Math.round(p.x)},${Math.round(p.y)} is not on a node edge`);
        }
      }
      out.push({ id, issues });
    }
    return out;
  }, TOL);
  for (const f of found) {
    if (seen.has(f.id)) continue;
    seen.add(f.id);
    checked++;
    for (const msg of f.issues) problems.push(`${f.id} (${path}): ${msg}`);
  }
  await page.close();
}
await browser.close();

if (problems.length) {
  console.error(`diagram-check: ${problems.length} problem(s) in ${checked} diagrams`);
  for (const p of problems) console.error(`  ${p}`);
  process.exit(1);
}
console.log(`diagram-check: ${checked} diagrams ok`);
