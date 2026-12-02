// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { project } from "./projection";
import type { Event } from "./types";
import { View } from "./view";

const cursor = { projection_id: "p", epoch: "e", sequence: 4 };
const ev = (type: string, content: unknown, extra: Partial<Event> = {}): Event => ({ event_id: `ev_${Math.random()}`, conversation_id: "c", type, sender: "par_agent", created_at: "2026-01-01T00:00:00Z", content, ...extra });

function viewOf(timeline: Event[], state: Event[]): View {
  const v = new View();
  v.applySnapshot({ type: "snapshot", cursor, conversation_version: 1, state, timeline: { events: timeline } });
  return v;
}

describe("project", () => {
  it("lists messages in order and says which are mine", () => {
    const v = viewOf([
      ev("robotelos.message", { parts: [{ text: "hello" }] }, { sender: "par_me" }),
      ev("robotelos.message", { parts: [{ text: "You said: hello" }, { data: { x: 1 } }, { text: "bye" }] }),
      ev("robotelos.participant", {}),
    ], []);
    const p = project(v, "par_me");
    expect(p.messages.map((m) => [m.mine, m.text])).toEqual([[true, "hello"], [false, "You said: hello\nbye"]]);
  });

  it("shows a choice as open with its options, and as answered with the way it was answered", () => {
    const open = { kind: "choice", version: 1, status: "open", raised_by: "par_agent", responders: ["par_me"], prompt: [{ text: "Tea or coffee?" }], options: [{ id: "tea", label: "Tea" }, { id: "coffee", label: "Coffee" }] };
    let p = project(viewOf([], [ev("robotelos.obligation", open, { state_key: "obl_1" })]), "par_me");
    expect(p.obligations).toMatchObject([{ id: "obl_1", kind: "choice", open: true, prompt: "Tea or coffee?", version: 1 }]);
    expect(p.obligations[0]!.options.map((o) => o.id)).toEqual(["tea", "coffee"]);

    const done = { ...open, version: 2, status: "answered", answer: { kind: "select", option_id: "coffee", source: "ui" } };
    p = project(viewOf([], [ev("robotelos.obligation", done, { state_key: "obl_1" })]), "par_me");
    expect(p.obligations).toMatchObject([{ open: false, selected: "coffee", source: "ui", version: 2 }]);
  });

  it("treats an obligation without a kind as an approval", () => {
    const c = { version: 1, status: "open", raised_by: "par_agent", responders: [], prompt: [{ text: "Run ls?" }] };
    expect(project(viewOf([], [ev("robotelos.obligation", c, { state_key: "o" })]), "x").obligations[0]!.kind).toBe("approval");
  });

  it("gives a surface its components' fallback and its anchor", () => {
    const s = { format: "a2ui/1.0", revision: 3, messages: [{ component: "Card" }], fallback: [{ text: "1. Tea" }, { text: "2. Coffee" }], obligation_id: "obl_1", anchor_event_id: "ev_9" };
    const p = project(viewOf([], [ev("robotelos.surface", s, { state_key: "srf_obl_1" })]), "x");
    expect(p.surfaces).toMatchObject([{ id: "srf_obl_1", obligationId: "obl_1", anchorEventId: "ev_9", revision: 3, fallback: "1. Tea\n2. Coffee" }]);
  });
});
