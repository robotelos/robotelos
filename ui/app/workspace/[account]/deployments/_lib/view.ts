// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { filters, type Filter } from "./board";
import { getLocale } from "./i18n";

export type BoardView = { filter: Filter; query: string; view: "tiles" | "table" };

const initial: BoardView = { filter: "all", query: "", view: "tiles" };

/** boardQuery is the query string of a board link: what a person filtered, as a link they can send. Defaults are left out. */
export function boardQuery(v: BoardView): string {
  const p = new URLSearchParams();
  if (v.filter !== initial.filter) p.set("filter", v.filter);
  if (v.query.trim()) p.set("q", v.query);
  if (v.view !== initial.view) p.set("view", v.view);
  const s = p.toString();
  return s ? `?${s}` : "";
}

/** parseBoardQuery reads a board link back; anything it does not know is the default. */
export function parseBoardQuery(search: string): BoardView {
  const p = new URLSearchParams(search);
  const filter = filters.find((f) => f.id === p.get("filter"))?.id ?? initial.filter;
  const view = p.get("view") === "table" ? "table" : "tiles";
  return { filter, query: p.get("q") ?? "", view };
}

/** clock is a time of day in the viewer's own zone, such as "12:07". */
export function clock(instant: number | string): string {
  const t = typeof instant === "string" ? Date.parse(instant) : instant;
  return Number.isNaN(t) ? "" : new Date(t).toLocaleTimeString(getLocale(), { hour: "2-digit", minute: "2-digit" });
}

/** fullTime is the exact date and time, for a tooltip behind a relative one. */
export function fullTime(instant: number | string): string {
  const t = typeof instant === "string" ? Date.parse(instant) : instant;
  return Number.isNaN(t) ? "" : new Date(t).toLocaleString(getLocale(), { dateStyle: "medium", timeStyle: "medium" });
}
