// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { afterEach, expect, test } from "vitest";
import { connectionOf, fleetLabel, fleetName, notConnectedLines, phaseCounts, poolsLine, releasesLine, span, statusLine, summaryOf, waitingNote } from "./fleets";
import { setLocale } from "./i18n";
import type { ApiFleet } from "./types";

const NOW = Date.parse("2026-11-19T12:00:00Z");
const at = (secondsAgo: number) => new Date(NOW - secondsAgo * 1000).toISOString();

function fleet(name: string, over: Partial<ApiFleet> = {}, observation: ApiFleet["observation"] = {}): ApiFleet {
  return { id: `id-${name}`, name, fleetClass: "nonprod", status: "active", ...over, observation };
}
const up = fleet("us", {}, { connected: true, firstSeenTime: at(3600), lastSeenTime: at(12), agentVersion: "v0.9.1", releasesByPhase: { Ready: 2, Degraded: 1 }, pools: 2, poolsReady: 1, readyReplicas: 2 });
const silent = fleet("prod", { fleetClass: "prod" }, { connected: false, lastSeenTime: at(125), agentVersion: "v0.9.0" });
const never = fleet("eu", {}, { connected: false });

afterEach(() => setLocale("en"));

test("a fleet is connected, silent or never connected, as the server says", () => {
  expect(connectionOf(up)).toBe("connected");
  expect(connectionOf(silent)).toBe("silent");
  expect(connectionOf(never)).toBe("never");
  expect(connectionOf({ id: "x", name: "x", fleetClass: "prod" })).toBe("never"); // no observation at all
  expect(connectionOf(fleet("odd", {}, { connected: false, lastSeenTime: "not a time" }))).toBe("never");
});

test("the status of a fleet is one plain sentence", () => {
  expect(statusLine(up, NOW)).toBe("connected, last heard 12 s ago");
  expect(statusLine(fleet("us", {}, { connected: true, lastSeenTime: at(1) }), NOW)).toBe("connected, last heard just now");
  expect(statusLine(silent, NOW)).toBe("no sign of life for 2 min");
  expect(statusLine(never, NOW)).toBe("never connected");
  expect(statusLine(fleet("x", {}, { connected: true }), NOW)).toBe("connected");
});

test("a span is said in the largest whole unit", () => {
  expect([span(0), span(45_000), span(120_000), span(3 * 3600_000), span(2 * 86400_000 + 5)]).toEqual(["0 s", "45 s", "2 min", "3 h", "2 d"]);
  expect(span(-5_000)).toBe("0 s"); // a clock that is behind the server's
});

test("releases are counted by phase, the ones that need a look first", () => {
  expect(phaseCounts(up)).toEqual([{ phase: "Degraded", count: 1 }, { phase: "Ready", count: 2 }]);
  expect(releasesLine(up)).toBe("1 Degraded, 2 Ready");
  expect(releasesLine(never)).toBe("no release reported");
  const odd = fleet("odd", {}, { releasesByPhase: { Zebra: 1, Ready: 1, Applied: 0, Alpha: 2 } });
  expect(phaseCounts(odd).map((c) => c.phase)).toEqual(["Ready", "Alpha", "Zebra"]); // known phases first, unknown ones by name, zeros dropped
});

test("pools are said as how many are ready", () => {
  expect(poolsLine(up)).toBe("1 of 2 pools ready");
  expect(poolsLine(fleet("one", {}, { pools: 1, poolsReady: 0 }))).toBe("0 of 1 pool ready");
  expect(poolsLine(never)).toBe("no pool reported");
});

test("the summary counts the connected fleets", () => {
  expect(summaryOf([up, silent])).toEqual({ total: 2, connected: 1, text: "1 of 2 fleets connected" });
  expect(summaryOf([up]).text).toBe("1 of 1 fleet connected");
  expect(summaryOf([silent]).text).toBe("0 of 1 fleet connected");
  expect(summaryOf([]).text).toBe("No fleet is granted to this project");
});

test("a rollout names the fleet behind an id, and keeps an id it does not know", () => {
  const all = [up, silent, never];
  expect(fleetName(all, "id-prod")).toBe("prod");
  expect(fleetName(all, "prod")).toBe("prod"); // an observation that carries the name
  expect(fleetName(all, "ghost")).toBe("ghost");
  expect(fleetName(null, "id-prod")).toBe("id-prod");
  expect(fleetLabel(all, "id-us")).toBe("us");
  expect(fleetLabel(all, "id-prod")).toBe("prod (not connected)");
  expect(fleetLabel(all, "id-eu")).toBe("eu (never connected)");
  expect(fleetLabel(all, "ghost")).toBe("ghost");
});

test("what a deployment waits for is named, and a fleet that is not connected is said so", () => {
  const all = [up, silent, never];
  const state = (id: string, inSync: boolean) => ({ fleetId: id, inSync });
  expect(waitingNote([state("id-us", true)], all)).toBe("");
  expect(waitingNote([], all)).toBe("");
  expect(waitingNote([state("id-prod", false)], all)).toBe("waiting for fleet prod, which is not connected");
  expect(waitingNote([state("id-eu", false)], all)).toBe("waiting for fleet eu, which never connected");
  expect(waitingNote([state("id-us", false)], all)).toBe("waiting for fleet us");
  expect(waitingNote([state("id-us", false), state("id-prod", false)], all)).toBe("waiting for fleets us, prod (not connected)");
  expect(waitingNote([state("id-prod", false)], null)).toBe("waiting for fleet id-prod"); // the fleets could not be read
  expect(waitingNote([state("id-prod", true), state("id-us", false)], all)).toBe("waiting for fleet us");
});

test("a rollout that does not move explains each fleet that is not connected", () => {
  expect(notConnectedLines(["id-us", "id-prod", "id-eu", "ghost"], [up, silent, never], NOW)).toEqual([
    "Fleet prod is not connected: no sign of life for 2 min.",
    "Fleet eu is not connected: never connected.",
  ]);
  expect(notConnectedLines(["id-prod"], null, NOW)).toEqual([]);
});

test("the sentences are German when the language is German", () => {
  setLocale("de");
  expect(statusLine(up, NOW)).toBe("verbunden, zuletzt gehört vor 12 s");
  expect(statusLine(silent, NOW)).toBe("kein Lebenszeichen seit 2 min");
  expect(statusLine(never, NOW)).toBe("nie verbunden");
  expect(summaryOf([up, silent]).text).toBe("1 von 2 Fleets verbunden");
  expect(waitingNote([{ fleetId: "id-prod", inSync: false }], [silent])).toBe("wartet auf Fleet prod, das nicht verbunden ist");
});

test("a rollout that waits for a fleet names it and says that it is not connected", async () => {
  const { waitingFor } = await import("./rollout");
  const D1 = "sha256:" + "a".repeat(64);
  const observation = (fleetId: string, candidatePercent: number) => ({ fleetId, generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: "", candidatePercent });
  const rollout = {
    agentId: "a", environment: "prod", generation: "3",
    spec: { version: 3, paused: false, strategy: { type: "canary", match: "", autoPromote: false, steps: [{ percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }] } },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [observation("id-prod", 0), observation("id-us", 25)], pendingPromotion: "", candidateVersion: 3, currentStep: 0, paused: false,
      split: { percent: 25, match: "" }, nextStepAt: null,
    },
  };
  const lines = waitingFor(rollout, NOW, [up, silent]);
  expect(lines).toContain("Waiting for fleet prod (not connected) to confirm 25%.");
  expect(lines).toContain("Fleet prod is not connected: no sign of life for 2 min.");
  // Without the fleets the sentence is the one it was, with the id.
  expect(waitingFor(rollout, NOW)).toContain("Waiting for fleet id-prod to confirm 25%.");
});
