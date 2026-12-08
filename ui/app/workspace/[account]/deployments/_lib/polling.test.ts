// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import type { BoardInput } from "./board";
import { needsPolling, needsPollingRollout } from "./polling";
import type { ApiRollout } from "./types";

// A screen reads again by itself only while something is still changing.

const D1 = "sha256:" + "a".repeat(64);
const D2 = "sha256:" + "b".repeat(64);
const NOW = Date.parse("2026-11-19T12:00:00Z");
const fleet = (id: string, over: Record<string, unknown> = {}) => ({ fleetId: id, generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: "", candidatePercent: 0, ...over });

function rollout(status: Partial<ApiRollout["status"]> = {}): ApiRollout {
  return {
    agentId: "ag", environment: "dev", generation: "3", spec: { version: 2, paused: false },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [fleet("us")], pendingPromotion: "", candidateVersion: 0, currentStep: 0, paused: false, split: null, nextStepAt: null,
      ...status,
    },
  };
}
const board = (rollouts: BoardInput["rollouts"]): BoardInput => ({
  environments: [{ name: "dev", label: "Dev", enabled: true }, { name: "prod", label: "Prod", enabled: true }],
  agents: [{ id: "a", name: "a" }], latestVersion: { a: 2 }, rollouts,
});

test("a board where everything is healthy and in sync is at rest", () => {
  expect(needsPolling(board({ "a/dev": rollout(), "a/prod": rollout() }), NOW)).toBe(false);
});

test("a board with nothing deployed, or no agent at all, is at rest", () => {
  expect(needsPolling(board({ "a/dev": null, "a/prod": null }), NOW)).toBe(false);
  expect(needsPolling(board({}), NOW)).toBe(false);
});

test("a revoked release does not keep the board moving", () => {
  expect(needsPolling(board({ "a/dev": rollout({ state: "REVOKED" }) }), NOW)).toBe(false);
});

test("one deployment that rolls out keeps the whole board moving", () => {
  const rolling = rollout({ candidateVersion: 3, split: { percent: 25, match: "" }, observations: [fleet("us", { candidateDigest: D2, candidatePercent: 25 })] });
  expect(needsPolling(board({ "a/dev": rollout(), "a/prod": rolling }), NOW)).toBe(true);
});

test("a deployment that waits for approval keeps the board moving", () => {
  expect(needsPolling(board({ "a/dev": rollout({ pendingPromotion: "pr_1" }) }), NOW)).toBe(true);
});

test("a fleet that does not run the desired release yet (catching up) keeps the board moving", () => {
  expect(needsPolling(board({ "a/dev": rollout({ observations: [fleet("us", { generation: "2" })] }) }), NOW)).toBe(true);
});

test("a release that no fleet has reported on yet keeps the board moving", () => {
  expect(needsPolling(board({ "a/dev": rollout({ observations: [] }) }), NOW)).toBe(true);
});

test("an impaired deployment keeps the board moving", () => {
  expect(needsPolling(board({ "a/dev": rollout({ phase: "Degraded", message: "no replica is ready" }) }), NOW)).toBe(true);
});

test("a settled rollout is at rest and nothing deployed is at rest", () => {
  expect(needsPollingRollout(rollout(), NOW)).toBe(false);
  expect(needsPollingRollout(null, NOW)).toBe(false);
});

test("a countdown to the next step keeps the rollout page moving until it has run out", () => {
  const future = new Date(NOW + 60_000).toISOString();
  const past = new Date(NOW - 60_000).toISOString();
  expect(needsPollingRollout(rollout({ nextStepAt: future }), NOW)).toBe(true);
  expect(needsPollingRollout(rollout({ nextStepAt: past }), NOW)).toBe(false);
});

test("a rollout in progress, waiting for approval, catching up or impaired is moving", () => {
  expect(needsPollingRollout(rollout({ candidateVersion: 3 }), NOW)).toBe(true);
  expect(needsPollingRollout(rollout({ pendingPromotion: "pr_1" }), NOW)).toBe(true);
  expect(needsPollingRollout(rollout({ observations: [fleet("us", { digest: D2 })] }), NOW)).toBe(true);
  expect(needsPollingRollout(rollout({ phase: "Degraded" }), NOW)).toBe(true);
  expect(needsPollingRollout(rollout({ phase: "Progressing" }), NOW)).toBe(true);
});

test("a revoked rollout that keeps its version does not keep a screen moving", () => {
  const r = rollout({ state: "REVOKED" });
  r.spec = { version: 2, paused: false, revoked: true };
  expect(needsPollingRollout(r, NOW)).toBe(false);
});
