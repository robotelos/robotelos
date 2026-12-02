// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import type { Event, Frame, Snapshot } from "./types";
import { GapError, View } from "./view";

const cursor = (sequence: number) => ({ projection_id: "p", epoch: "e", sequence });
const message = (id: string): Event => ({ event_id: id, conversation_id: "c", type: "robotelos.message", sender: "par_a", created_at: "t", content: {} });
const state = (key: string, status: string): Event => ({ event_id: `ev_${key}_${status}`, conversation_id: "c", type: "robotelos.obligation", sender: "par_agent", created_at: "t", content: { status }, state_key: key });
const frame = (sequence: number, event: Event): Frame => ({ type: "frame", cursor: cursor(sequence), event });
const snapshot = (sequence: number, events: Event[] = [], st: Event[] = []): Snapshot => ({ type: "snapshot", cursor: cursor(sequence), conversation_version: 1, state: st, timeline: { events } });

describe("View", () => {
  it("is empty and not loaded until a snapshot is applied", () => {
    const v = new View();
    expect(v.loaded).toBe(false);
    v.applySnapshot(snapshot(3, [message("m1")]));
    expect(v.loaded).toBe(true);
    expect(v.cursor.sequence).toBe(3);
    expect(v.timeline.map((e) => e.event_id)).toEqual(["m1"]);
  });

  it("appends a message frame to the timeline and moves the cursor", () => {
    const v = new View();
    v.applySnapshot(snapshot(1));
    expect(v.applyFrame(frame(2, message("m2")))).toBe(true);
    expect(v.timeline.map((e) => e.event_id)).toEqual(["m2"]);
    expect(v.cursor.sequence).toBe(2);
  });

  it("replaces a state event under its key and keeps it out of the timeline", () => {
    const v = new View();
    v.applySnapshot(snapshot(1, [], [state("obl_1", "open")]));
    v.applyFrame(frame(2, state("obl_1", "answered")));
    expect(v.timeline).toHaveLength(0);
    expect(v.stateEvents("robotelos.obligation")).toHaveLength(1);
    expect((v.stateEvents("robotelos.obligation")[0]!.content as { status: string }).status).toBe("answered");
  });

  it("ignores a duplicate frame and refuses a gap", () => {
    const v = new View();
    v.applySnapshot(snapshot(5));
    expect(v.applyFrame(frame(5, message("old")))).toBe(false);
    expect(v.applyFrame(frame(3, message("older")))).toBe(false);
    expect(v.timeline).toHaveLength(0);
    expect(() => v.applyFrame(frame(7, message("skipped")))).toThrow(GapError);
    expect(v.cursor.sequence).toBe(5);
  });

  it("a new snapshot replaces what the view held", () => {
    const v = new View();
    v.applySnapshot(snapshot(2, [message("m1")], [state("a", "open")]));
    v.applySnapshot(snapshot(9, [message("m9")]));
    expect(v.timeline.map((e) => e.event_id)).toEqual(["m9"]);
    expect(v.stateEvents("robotelos.obligation")).toHaveLength(0);
  });
});
