// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { headlineOf, timelineOf } from "./headline";
import { servingOf } from "./rollout";
import type { ApiDeployment, ApiFleetEvent, ApiRollout } from "./types";

// The sentence at the top of a rollout, the one action it recommends, and the guard on colours: a person must be able to
// tell in a second what is going on and whether to act, and read it.

const D1 = "sha256:" + "a".repeat(64);
const D2 = "sha256:" + "b".repeat(64);
const NOW = Date.parse("2026-11-19T12:00:00Z");

const canary = {
  type: "canary", match: "", autoPromote: false,
  steps: [{ percent: 5, pause: "10m", match: "" }, { percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }],
};
const fleet = (id: string, over: Record<string, unknown> = {}) => ({ fleetId: id, generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: "", candidatePercent: 0, ...over });
const onCandidate = (id: string, percent: number) => fleet(id, { candidateDigest: D2, candidatePercent: percent });

function rollout(status: Partial<ApiRollout["status"]> = {}, spec: Partial<ApiRollout["spec"]> = {}): ApiRollout {
  return {
    agentId: "ag", environment: "dev", generation: "3", spec: { version: 2, paused: false, ...spec },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [fleet("us-dev")], pendingPromotion: "", candidateVersion: 0, currentStep: 0, paused: false, split: null, nextStepAt: null,
      ...status,
    },
  };
}

const rolling = (status: Partial<ApiRollout["status"]> = {}, spec: Partial<ApiRollout["spec"]> = {}) =>
  rollout({ candidateVersion: 3, currentStep: 1, split: { percent: 25, match: "" }, observations: [onCandidate("us-dev", 25), onCandidate("eu-dev", 25)], ...status }, { version: 3, strategy: canary, ...spec });

test("a release that every fleet runs and that is healthy says so, and recommends nothing", () => {
  const h = headlineOf(rollout({ observations: [fleet("a"), fleet("b")] }), NOW);
  expect(h.tone).toBe("ok");
  expect(h.title).toBe("v2 runs everywhere");
  expect(h.detail).toBe("All 2 fleets run it and report healthy.");
  expect(h.next).toBeNull();
  expect(headlineOf(rollout(), NOW).detail).toBe("The fleet runs it and reports healthy.");
});

test("a canary that waits for a fleet or for time says how far it is and what it waits for, without alarm", () => {
  const h = headlineOf(rolling({ observations: [onCandidate("us-dev", 25), onCandidate("eu-dev", 5)], nextStepAt: "2026-11-19T12:07:00Z" }), NOW);
  expect(h.tone).toBe("info");
  expect(h.title).toBe("Rolling out v3 to 25% of new conversations");
  expect(h.progress).toBe("Step 2 of 3");
  expect(h.detail).toContain("Waiting for fleet eu-dev to confirm 25%.");
  expect(h.detail).toContain("Next step in 7 min.");
  expect(h.next).toBeNull();
});

test("a step that waits for a person recommends advancing, once every fleet has confirmed and it is healthy", () => {
  const h = headlineOf(rolling({ currentStep: 0, split: { percent: 5, match: "" }, observations: [onCandidate("us-dev", 5), onCandidate("eu-dev", 5)] }, { strategy: { ...canary, steps: [{ percent: 5, pause: "", match: "" }, ...canary.steps.slice(1)] } }), NOW);
  expect(h.title).toBe("Rolling out v3: this step is waiting for you");
  expect(h.next).toBe("advance");
  expect(h.why).toBe("Every fleet confirmed 5% and the release is healthy.");

  const last = headlineOf(rolling({ currentStep: 2, split: { percent: 100, match: "" }, observations: [onCandidate("us-dev", 100), onCandidate("eu-dev", 100)] }), NOW);
  expect(last.next).toBe("complete");

  // A fleet that has not confirmed yet is a reason to wait, not to advance.
  expect(headlineOf(rolling({ currentStep: 0, split: { percent: 5, match: "" }, observations: [onCandidate("us-dev", 5), onCandidate("eu-dev", 0)] }, { strategy: { ...canary, steps: [{ percent: 5, pause: "", match: "" }, ...canary.steps.slice(1)] } }), NOW).next).toBeNull();
});

test("a failing release leads with the problem and recommends the way that cuts exposure", () => {
  const h = headlineOf(rolling({ phase: "Degraded", message: "no replica is ready" }), NOW);
  expect(h.tone).toBe("bad");
  expect(h.title).toBe("Needs attention: v3 is failing");
  expect(h.detail).toContain("no replica is ready");
  expect(h.next).toBe("abort");
  expect(h.detail).toBe("no replica is ready. A degraded release does not advance.");
  expect(h.why).toBe("A failing candidate should not keep taking traffic.");

  const stable = headlineOf(rollout({ phase: "Degraded", message: "boom" }), NOW);
  expect([stable.tone, stable.title, stable.next]).toEqual(["bad", "Needs attention: v2 is failing", "rollback"]);
  // Nothing advances without a candidate, so the sentence about advancing is not said.
  expect(stable.detail).toBe("boom.");
  expect(headlineOf(rollout({ phase: "Degraded", previousVersion: 0 }), NOW).next).toBeNull();
});

test("a paused plan says where it stopped and recommends resuming; a change that waits for approval says so", () => {
  const paused = headlineOf(rolling({ paused: true }, { paused: true }), NOW);
  expect([paused.tone, paused.title, paused.next]).toEqual(["warn", "Paused at 25%", "resume"]);
  const waiting = headlineOf(rollout({ pendingPromotion: "pr_9" }), NOW);
  expect([waiting.tone, waiting.title]).toEqual(["warn", "A change waits for approval"]);
  expect(waiting.detail).toContain("pr_9");
});

test("fleets that are behind, no report yet, and a stopped environment are each named", () => {
  const behind = headlineOf(rollout({ observations: [fleet("a"), fleet("b", { generation: "2", digest: D2 })] }), NOW);
  expect([behind.tone, behind.title]).toEqual(["warn", "Fleets are catching up"]);
  expect(behind.detail).toBe("1 of 2 fleets run v2.");
  expect(headlineOf(rollout({ observations: [] }), NOW).title).toBe("Waiting for the first fleet to report");
  expect(headlineOf(rollout({ state: "REVOKED" }), NOW).title).toBe("Stopped: nothing runs here");
});

test("what a fleet serves is said in a sentence, with what is wrong with it when it is not what is wanted", () => {
  const r = rolling();
  const ok = { releaseInSync: true, generation: 3, candidatePercent: 25 };
  expect(servingOf(ok, r)).toEqual({ text: "v3 for 25%, v2 for the rest", ok: true });
  expect(servingOf({ ...ok, candidatePercent: 5 }, r)).toEqual({ text: "v3 for 5%, should be 25%", ok: false });
  expect(servingOf({ ...ok, releaseInSync: false, generation: 2 }, r)).toEqual({ text: "Still on an earlier release (change 2 of 3)", ok: false });
  expect(servingOf({ ...ok, candidatePercent: 100 }, rolling({ split: { percent: 100, match: "" } }))).toEqual({ text: "v3 for everyone it matches", ok: true });
  const stable = rollout();
  expect(servingOf({ releaseInSync: true, generation: 3, candidatePercent: 0 }, stable)).toEqual({ text: "v2 for everyone", ok: true });
  expect(servingOf({ releaseInSync: true, generation: 3, candidatePercent: 10 }, stable)).toEqual({ text: "Still serving a candidate for 10%", ok: false });
});

test("the changes and the fleets' reports are one timeline, newest first, in plain words", () => {
  const revisions: ApiDeployment[] = [
    { id: "d1", kind: "deploy", status: "completed", version: 2, digest: D1, generation: "2", startTime: "2026-11-19T10:00:00Z" },
    { id: "d2", kind: "rollback", status: "applying", version: 1, digest: D1, generation: "3", startTime: "2026-11-19T11:50:00Z" },
  ];
  const events: ApiFleetEvent[] = [
    { id: "7", fleetId: "us-dev", kind: "release.phase", agentId: "a", environment: "dev", generation: "3", phase: "Ready", message: "", candidatePercent: 0, createTime: "2026-11-19T11:55:00Z" },
  ];
  const t = timelineOf(revisions, events);
  expect(t.map((i) => i.text)).toEqual(["us-dev reported Ready", "Went back to v1 (applying)", "Deployed v2 (completed)"]);
  expect(t.map((i) => i.kind)).toEqual(["fleet", "change", "change"]);
  expect(timelineOf([], [])).toEqual([]);
});

test("a fleet's own words are kept, and the control plane's template about generations is not shown", () => {
  const e = (message: string): ApiFleetEvent => ({ id: "1", fleetId: "us-dev", kind: "release.phase", agentId: "a", environment: "dev", generation: "3", phase: "Degraded", message, candidatePercent: 0, createTime: "2026-11-19T11:55:00Z" });
  expect(timelineOf([], [e("fleet us-dev: generation 3 Degraded")]).map((i) => i.text)).toEqual(["us-dev reported Degraded"]);
  expect(timelineOf([], [e("no replica is ready")]).map((i) => i.text)).toEqual(["us-dev: no replica is ready"]);
});

test("a revoked rollout with its version in the spec reads as stopped, with no recommended action", () => {
  const h = headlineOf(rollout({ state: "REVOKED" }, { version: 2, revoked: true }), NOW);
  expect([h.tone, h.title, h.next]).toEqual(["muted", "Stopped: nothing runs here", null]);
});
