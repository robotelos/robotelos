// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** Infer Hugo's mount path from the canonical URL of the built site's root page. */
export function inferBasePath(rootHTML) {
  const links = rootHTML.matchAll(/<link\b[^>]*>/gi);
  let href;
  for (const [link] of links) {
    const rel = link.match(/\brel=["']?([^\s"'>]+)/i)?.[1];
    if (rel?.toLowerCase() !== "canonical") continue;
    href = link.match(/\bhref=["']?([^\s"'>]+)/i)?.[1];
    break;
  }
  if (!href) return "";
  try {
    const pathname = new URL(href).pathname.replace(/\/$/, "");
    return pathname === "" ? "" : pathname;
  } catch {
    return "";
  }
}

/** Map a deployed URL path back to a path below Hugo's public directory. */
export function stripBasePath(pathname, basePath) {
  if (!basePath) return pathname;
  if (pathname === basePath || pathname === `${basePath}/`) return "/";
  if (pathname.startsWith(`${basePath}/`)) return pathname.slice(basePath.length);
  return pathname;
}
