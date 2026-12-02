// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { boardQuery, parseBoardQuery } from "./view";
import { parseDuration, schedule } from "./schedule";
import type { ApiRollout } from "./types";

// Findings L2 and the time axis of the UX review: a link carries the board's filter, and the plan says when each step starts.

test("a board link carries filter, search and view, and leaves out what is the default", () => {
  expect(boardQuery({ filter: "all", query: "", view: "tiles" })).toBe("");
  expect(boardQuery({ filter: "degraded", query: "", view: "tiles" })).toBe("?filter=degraded");
  expect(boardQuery({ filter: "rolling", query: "sup port", view: "table" })).toBe("?filter=rolling&q=sup+port&view=table");
});

test("a board link is read back, and anything unknown falls back to the default", () => {
  expect(parseBoardQuery("?filter=degraded&q=bill&view=table")).toEqual({ filter: "degraded", query: "bill", view: "table" });
  expect(parseBoardQuery("")).toEqual({ filter: "all", query: "", view: "tiles" });
  expect(parseBoardQuery("?filter=nonsense&view=cards")).toEqual({ filter: "all", query: "", view: "tiles" });
  expect(parseBoardQuery(boardQuery({ filter: "approval", query: "a&b=c", view: "table" }))).toEqual({ filter: "approval", query: "a&b=c", view: "table" });
});

test("durations of a plan are read as milliseconds, and a person's decision is not a duration", () => {
  expect(parseDuration("10m")).toBe(600_000);
  expect(parseDuration("1h30m")).toBe(5_400_000);
  expect(parseDuration("45s")).toBe(45_000);
  expect(parseDuration("")).toBeNull();
  expect(parseDuration("soon")).toBeNull();
});

const NOW = Date.parse("2026-11-19T12:00:00Z");

function canary(currentStep: number, nextStepAt: string | null, pauses: string[]): Pick<ApiRollout, "spec" | "status"> {
  return {
    spec: { version: 3, paused: false, strategy: { type: "canary", match: "", autoPromote: false, steps: pauses.map((pause, i) => ({ percent: [5, 25, 50, 100][i], pause, match: "" })) } },
    status: { candidateVersion: 3, currentStep, nextStepAt } as ApiRollout["status"],
  };
}

test("the schedule gives each later step the instant it starts, from the due time of the current one", () => {
  const due = new Date(NOW + 7 * 60_000).toISOString();
  const s = schedule(canary(0, due, ["10m", "10m", "", ""]));
  expect(s.map((x) => x.startsAt)).toEqual([null, NOW + 7 * 60_000, NOW + 17 * 60_000, null]);
  expect(s.map((x) => x.waitsForPerson)).toEqual([false, false, true, false]);
});

test("a step that waits for a person has no start time, and neither has anything after it", () => {
  const s = schedule(canary(0, null, ["", "10m", "10m", ""]));
  expect(s.map((x) => x.startsAt)).toEqual([null, null, null, null]);
  expect(s[0].waitsForPerson).toBe(true);
});

test("steps already done or running have no start to announce", () => {
  const due = new Date(NOW + 60_000).toISOString();
  const s = schedule(canary(2, due, ["10m", "10m", "10m", ""]));
  expect(s.map((x) => x.startsAt)).toEqual([null, null, null, NOW + 60_000]);
});

test("without a candidate there is no schedule", () => {
  expect(schedule({ spec: { version: 2, paused: false }, status: { candidateVersion: 0, currentStep: 0, nextStepAt: null } as ApiRollout["status"] })).toEqual([]);
});
