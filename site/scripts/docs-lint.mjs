#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Checks the structure of the documentation sources under content/docs. It reads Markdown
// and front matter only, so it needs no build and no dependencies.
//
//   node scripts/docs-lint.mjs
//
// Rules (docs/style guide: content/docs/project/docs-style-guide.md):
//   front-matter  every page has a title and a one-line description of at most 220 characters
//   nav-label     the sidebar label (linkTitle, else title) is at most 30 characters
//   weight        sibling pages and sections in one directory have different weights
//   title         sibling pages in one directory have different titles
//   empty-index   a section index has a body or lists children, and a section with
//                 no_list: true has a body
//   orphan        every page that is not a section index is linked from another page, a data file or the menus
//   next-steps    every page that is not a section index ends with a "Next steps" section
//   maturity      a maturity: key exists in data/maturity.yaml
//   alias         no two pages claim one alias, and no alias is also a page
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const site = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const docsRoot = join(site, "content", "docs");
const MAX_DESCRIPTION = 220;
const MAX_NAV_LABEL = 30;

function walk(dir) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...walk(p));
    else out.push(p);
  }
  return out;
}

// Front matter: scalar keys and the aliases list are all the rules need.
function parse(path) {
  const text = readFileSync(path, "utf8");
  const m = /^---\n([\s\S]*?)\n---\n?([\s\S]*)$/.exec(text);
  if (!m) return { fm: {}, aliases: [], body: text, hasFrontMatter: false };
  const fm = {};
  const aliases = [];
  let inAliases = false;
  for (const line of m[1].split("\n")) {
    const item = /^\s+-\s*(.+?)\s*$/.exec(line);
    if (inAliases && item) {
      aliases.push(item[1].replace(/^["']|["']$/g, ""));
      continue;
    }
    inAliases = false;
    const kv = /^([A-Za-z_][\w-]*):\s*(.*)$/.exec(line);
    if (!kv) continue;
    if (kv[1] === "aliases") {
      inAliases = true;
      const inline = /^\[(.*)\]$/.exec(kv[2].trim());
      if (inline) {
        for (const a of inline[1].split(",")) if (a.trim()) aliases.push(a.trim().replace(/^["']|["']$/g, ""));
        inAliases = false;
      }
      continue;
    }
    fm[kv[1]] = kv[2].trim().replace(/^["']|["']$/g, "");
  }
  return { fm, aliases, body: m[2], hasFrontMatter: true };
}

// Translations (name.de.md, name.ja.md, name.zh.md) mirror the English page and share its weight and
// aliases, so the structure rules run on the English sources only.
const TRANSLATION = /\.(de|ja|zh)\.md$/;
const files = walk(docsRoot).filter((f) => f.endsWith(".md") && !TRANSLATION.test(f));
const pages = files.map((file) => {
  const rel = relative(docsRoot, file).split("\\").join("/");
  const isIndex = rel === "_index.md" || rel.endsWith("/_index.md");
  const dir = isIndex ? rel.replace(/_index\.md$/, "").replace(/\/$/, "") : dirname(rel) === "." ? "" : dirname(rel);
  const url = "/docs/" + (isIndex ? dir : rel.replace(/\.md$/, "")) + (isIndex && dir === "" ? "" : "/");
  // A section index belongs to the section above it, like Docsy's sidebar orders it.
  const parentDir = isIndex ? (dir === "" ? null : dirname(dir) === "." ? "" : dirname(dir)) : dir;
  return { file, rel, isIndex, dir, parentDir, url: url.replace(/\/\/+/g, "/"), ...parse(file) };
});

const problems = [];
const report = (rule, page, msg) => problems.push(`${rule}: ${page.rel}: ${msg}`);

// front-matter
for (const p of pages) {
  if (!p.hasFrontMatter) report("front-matter", p, "no front matter");
  if (!p.fm.title) report("front-matter", p, "missing title");
  if (!p.fm.description) report("front-matter", p, "missing description");
  else if (p.fm.description.length > MAX_DESCRIPTION)
    report("front-matter", p, `description is ${p.fm.description.length} characters, at most ${MAX_DESCRIPTION}`);
  else if (/TODO/.test(p.fm.description)) report("front-matter", p, "description still holds the archetype placeholder");
  else if (/\n/.test(p.fm.description)) report("front-matter", p, "description spans several lines");
}

// nav labels: the sidebar shows linkTitle when a page has one, otherwise title
for (const p of pages) {
  const label = p.fm.linkTitle || p.fm.title || "";
  if (label.length > MAX_NAV_LABEL) report("nav-label", p, `sidebar label "${label}" is ${label.length} characters, at most ${MAX_NAV_LABEL}; add a shorter linkTitle`);
}

// weight and title, per directory
const byParent = new Map();
for (const p of pages) {
  if (p.parentDir === null) continue;
  if (!byParent.has(p.parentDir)) byParent.set(p.parentDir, []);
  byParent.get(p.parentDir).push(p);
}
for (const [dir, group] of byParent) {
  const weights = new Map();
  const titles = new Map();
  for (const p of group) {
    // A section index sits in its parent's group, and so does any page of that parent.
    if (p.fm.weight !== undefined) {
      const w = p.fm.weight;
      if (weights.has(w)) report("weight", p, `weight ${w} is also used by ${weights.get(w)} (in ${dir || "docs"})`);
      else weights.set(w, p.rel);
    } else if (!p.isIndex || p.dir !== "") {
      report("weight", p, "no weight; the sidebar would order it by title");
    }
    const t = (p.fm.title || "").toLowerCase();
    if (t) {
      if (titles.has(t)) report("title", p, `title "${p.fm.title}" is also used by ${titles.get(t)}`);
      else titles.set(t, p.rel);
    }
  }
}

// section indexes
const children = new Map();
for (const p of pages) if (p.parentDir !== null) children.set(p.parentDir, (children.get(p.parentDir) || 0) + 1);
for (const p of pages.filter((x) => x.isIndex)) {
  const body = p.body.trim();
  const n = children.get(p.dir) || 0;
  if (!body && n === 0) report("empty-index", p, "no body and no pages in the section");
  if (!body && p.fm.no_list === "true") report("empty-index", p, "no_list: true and no body, so the page is empty");
}

// orphans: a page needs a link from a page, data file or menu other than itself
const corpus = [];
for (const f of walk(join(site, "content")).filter((x) => x.endsWith(".md"))) corpus.push({ file: f, text: readFileSync(f, "utf8") });
for (const f of walk(join(site, "data")).filter((x) => /\.ya?ml$/.test(x))) corpus.push({ file: f, text: readFileSync(f, "utf8") });
corpus.push({ file: join(site, "hugo.yaml"), text: readFileSync(join(site, "hugo.yaml"), "utf8") });
for (const f of walk(join(site, "layouts")).filter((x) => /\.html$/.test(x))) corpus.push({ file: f, text: readFileSync(f, "utf8") });
const inbound = new Map();
for (const c of corpus) {
  for (const m of c.text.matchAll(/\/?docs\/[A-Za-z0-9_\-./]+/g)) {
    let u = "/" + m[0].replace(/^\//, "");
    u = u.replace(/[.,;:)]+$/, "").replace(/\/?$/, "/");
    if (!inbound.has(u)) inbound.set(u, new Set());
    inbound.get(u).add(c.file);
  }
}
for (const p of pages) {
  if (p.isIndex) continue; // reached through the sidebar and the section cards
  const from = [...(inbound.get(p.url) || [])].filter((f) => f !== p.file);
  if (from.length === 0) report("orphan", p, `nothing links to ${p.url}`);
}

// next steps
for (const p of pages) {
  if (p.isIndex) continue;
  const h2 = [...p.body.matchAll(/^## (.+?)\s*$/gm)].map((m) => m[1]);
  if (h2.length === 0 || h2[h2.length - 1] !== "Next steps") report("next-steps", p, 'the last "##" section must be "Next steps"');
}

// maturity keys
const maturity = new Set();
{
  const text = readFileSync(join(site, "data", "maturity.yaml"), "utf8");
  const items = text.slice(text.indexOf("\nitems:"));
  for (const m of items.matchAll(/^  ([a-z0-9-]+):\s*$/gm)) maturity.add(m[1]);
}
for (const p of pages) {
  if (p.fm.maturity && !maturity.has(p.fm.maturity)) report("maturity", p, `unknown key "${p.fm.maturity}" (see data/maturity.yaml)`);
}

// aliases
const urlOwner = new Map(pages.map((p) => [p.url, p.rel]));
const aliasOwner = new Map();
for (const p of pages) {
  for (const a of p.aliases) {
    const u = a.replace(/\/?$/, "/");
    if (urlOwner.has(u)) report("alias", p, `alias ${a} is also the URL of ${urlOwner.get(u)}`);
    if (aliasOwner.has(u) && aliasOwner.get(u) !== p.rel) report("alias", p, `alias ${a} is also claimed by ${aliasOwner.get(u)}`);
    aliasOwner.set(u, p.rel);
  }
}

if (problems.length) {
  console.error(problems.join("\n"));
  console.error(`\ndocs-lint: ${problems.length} problem(s) in ${pages.length} pages`);
  process.exit(1);
}
console.log(`docs-lint: ${pages.length} pages, no problems`);
