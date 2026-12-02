#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Removes the eyebrow, title, subtitle and footnote that older illustrations
// carried inside the image, then crops the viewBox to what is left. The page
// that shows a figure owns its heading and caption.
//
// Usage: node site/scripts/strip-figure-chrome.mjs <file.svg>...
import { readFileSync, writeFileSync } from "node:fs";
import { chromium } from "playwright";

const PAD = 28;
const files = process.argv.slice(2);
if (files.length === 0) {
  console.error("usage: strip-figure-chrome.mjs <file.svg>...");
  process.exit(2);
}

const browser = await chromium.launch();
const page = await browser.newPage();
for (const file of files) {
  const src = readFileSync(file, "utf8");
  await page.setContent(`<!doctype html><body style="margin:0">${src}</body>`);
  const out = await page.evaluate((PAD) => {
    const svg = document.querySelector("svg");
    const [, , W, H] = svg.getAttribute("viewBox").split(/\s+/).map(Number);
    const bg = svg.querySelector(":scope > rect");
    const texts = [...svg.querySelectorAll(":scope > text")];
    const left = (t) => Number(t.getAttribute("x")) <= 48 && (t.getAttribute("text-anchor") || "start") === "start";
    let removed = 0;
    for (const t of texts) {
      const y = Number(t.getAttribute("y"));
      const fs = Number(t.getAttribute("font-size"));
      const header = y <= 125 && left(t);
      const footnote = y >= H - 80 && fs <= 15 && left(t);
      if (header || footnote) { t.remove(); removed++; }
    }
    if (removed === 0) return null;
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const el of svg.querySelectorAll(":scope > *")) {
      if (el === bg || ["title", "desc", "defs"].includes(el.tagName)) continue;
      const b = el.getBBox();
      if (b.width === 0 && b.height === 0) continue;
      x0 = Math.min(x0, b.x); y0 = Math.min(y0, b.y);
      x1 = Math.max(x1, b.x + b.width); y1 = Math.max(y1, b.y + b.height);
    }
    const top = Math.max(0, Math.floor((y0 - PAD) / 4) * 4);
    const bottom = Math.min(H, Math.ceil((y1 + PAD) / 4) * 4);
    const h = bottom - top;
    svg.setAttribute("viewBox", `0 ${top} ${W} ${h}`);
    if (bg) { bg.setAttribute("y", String(top)); bg.setAttribute("height", String(h)); }
    return { svg: svg.outerHTML, removed, from: H, to: h };
  }, PAD);
  if (!out) { console.log(`${file}: unchanged`); continue; }
  const svg = out.svg.includes("xmlns=") ? out.svg : out.svg.replace(/^<svg /, '<svg xmlns="http://www.w3.org/2000/svg" ');
  writeFileSync(file, svg);
  console.log(`${file}: removed ${out.removed} text lines, height ${out.from} -> ${out.to}`);
}
await browser.close();
