// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { Cursor, Event, Frame, Snapshot } from "./types";

/** GapError: a frame did not follow the cursor, so the view must be rebuilt from a snapshot. */
export class GapError extends Error {
  constructor(readonly have: number, readonly got: number) {
    super(`gap in view sequence: have ${have}, got ${got}`);
    this.name = "GapError";
  }
}

const keyOf = (e: Event) => `${e.type}\u0000${e.state_key ?? ""}`;

/** View is the client side reducer of one conversation, as protocol.View is in Go: the current state plus the ordered timeline. */
export class View {
  cursor: Cursor = { projection_id: "", epoch: "", sequence: 0 };
  readonly state = new Map<string, Event>();
  timeline: Event[] = [];
  loaded = false;

  applySnapshot(s: Snapshot): void {
    this.cursor = s.cursor;
    this.state.clear();
    for (const e of s.state ?? []) this.state.set(keyOf(e), e);
    this.timeline = [...(s.timeline?.events ?? [])];
    this.loaded = true;
  }

  /** applyResume records a successful resume at a cursor on the view that is kept. */
  applyResume(c: Cursor): void {
    this.cursor = c;
  }

  /** applyFrame applies the next frame. A frame at or before the cursor is a duplicate (false); one beyond cursor+1 is a gap. */
  applyFrame(f: Frame): boolean {
    if (f.cursor.sequence <= this.cursor.sequence) return false;
    if (f.cursor.sequence !== this.cursor.sequence + 1) throw new GapError(this.cursor.sequence, f.cursor.sequence);
    if (f.event.state_key != null) this.state.set(keyOf(f.event), f.event);
    else this.timeline.push(f.event);
    this.cursor = f.cursor;
    return true;
  }

  /** stateEvents returns the state events of one type, in the order they were first set. */
  stateEvents(type: string): Event[] {
    return [...this.state.values()].filter((e) => e.type === type);
  }
}
