// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
//
// Reads the start tags of an HTML page. The checks of the built site use it
// instead of a search over the whole text: the backlog page shows issue titles,
// and a title such as `<a href="/x">` must not count as a link of the page.

const token = /<!--[\s\S]*?-->|<([a-zA-Z][^\s/>]*)((?:[^"'>]|"[^"]*"|'[^']*')*)>/g;
const attribute = /([^\s"'>/=]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/g;
const textOnly = new Set(["script", "style", "textarea", "title"]);
const names = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'" };

export function decodeEntities(text) {
  return text.replace(/&(?:#(\d+)|#x([0-9a-f]+)|(\w+));/gi, (match, decimal, hex, name) =>
    name ? (names[name] ?? match) : String.fromCodePoint(decimal ? Number(decimal) : Number.parseInt(hex, 16)),
  );
}

// Returns {name, attributes, end} for each start tag. `end` is the index after the tag.
export function startTags(html) {
  const tags = [];
  token.lastIndex = 0;
  for (let match = token.exec(html); match; match = token.exec(html)) {
    if (!match[1]) continue;
    const name = match[1].toLowerCase();
    const attributes = new Map();
    for (const [, key, double, single, bare] of match[2].matchAll(attribute)) {
      if (!attributes.has(key.toLowerCase())) attributes.set(key.toLowerCase(), decodeEntities(double ?? single ?? bare ?? ""));
    }
    tags.push({ name, attributes, end: token.lastIndex });
    if (textOnly.has(name)) {
      const close = html.toLowerCase().indexOf(`</${name}`, token.lastIndex);
      if (close < 0) break;
      token.lastIndex = close;
    }
  }
  return tags;
}

export const isRefresh = (tag) => tag.name === "meta" && tag.attributes.get("http-equiv")?.toLowerCase() === "refresh";
