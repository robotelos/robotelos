// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import test from "node:test";
import assert from "node:assert/strict";
import { decodeEntities, isRefresh, startTags } from "./html-tags.mjs";

const links = (html) => startTags(html).filter((tag) => tag.name === "a").map((tag) => tag.attributes.get("href"));

test("reads quoted, unquoted and encoded attributes", () => {
  assert.deepEqual(links(`<a href=/a/>x</a><A class=b HREF="/b/?x=1&amp;y=2">y</A><a\nhref='/c/'>z</a>`), ["/a/", "/b/?x=1&y=2", "/c/"]);
  assert.equal(startTags("<h2 id=one>")[0].attributes.get("id"), "one");
  assert.ok(isRefresh(startTags('<meta http-equiv="refresh" content="0; url=/x/">')[0]));
});

test("ignores markup inside attribute values, text, comments, titles and scripts", () => {
  const title = `<a href="/nope">x</a> http-equiv=refresh <pre class=mermaid>`;
  const page = `<title>${title}</title><meta name=description content='${title}'><!-- ${title} --><script>"${title}"</script><p>id=gone href=/gone/ &lt;a href="/nope">`;
  const tags = startTags(page);
  assert.deepEqual(tags.map((tag) => tag.name), ["title", "meta", "script", "p"]);
  assert.ok(!tags.some((tag) => isRefresh(tag) || tag.attributes.has("href") || tag.attributes.has("id")));
});

test("decodes character references", () => {
  assert.equal(decodeEntities("A --&gt; B &#34;x&#x22; &unknown;"), 'A --> B "x" &unknown;');
});
