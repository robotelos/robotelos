// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { assess, tone } from "./assess";
import { buildBoard, matches, type Filter } from "./board";
import { ago, countdown, planOf, trafficOf, waitingFor } from "./rollout";
import type { ApiRollout } from "./types";

// The pure decisions of the Deployments screens, tested without a browser: sync and health stay two answers, a plan is
// shown as done, current and next, every wait has a sentence, and a board can be filtered.

const D1 = "sha256:" + "a".repeat(64);
const D2 = "sha256:" + "b".repeat(64);

function rollout(over: Partial<ApiRollout["status"]> = {}, spec: Partial<ApiRollout["spec"]> = {}, generation = "3"): ApiRollout {
  return {
    agentId: "ag1", environment: "dev", generation,
    spec: { version: 2, paused: false, ...spec },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [{ fleetId: "f1", generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: "", candidatePercent: 0 }],
      pendingPromotion: "", candidateVersion: 0, currentStep: 0, paused: false, split: null, nextStepAt: null,
      ...over,
    },
  };
}

test("a release that every fleet runs and that is ready is Synced and Healthy", () => {
  const a = assess(rollout());
  expect([a.sync, a.health, a.deployed]).toEqual(["Synced", "Healthy", true]);
  expect(a.fleets).toEqual([expect.objectContaining({ fleetId: "f1", inSync: true })]);
});

test("sync and health are two answers: a fleet behind makes it OutOfSync while the phase says it works", () => {
  const behind = rollout({ observations: [{ fleetId: "f1", generation: "2", phase: "Ready", digest: D2, message: "", candidateDigest: "", candidatePercent: 0 }] });
  const a = assess(behind);
  expect(a.sync).toBe("OutOfSync");
  expect(a.health).toBe("Healthy");
  expect(a.reason).toContain("1 fleet does not run the desired release yet");
});

test("nothing is known while no fleet has reported, and nothing deployed is its own state", () => {
  expect(assess(rollout({ observations: [] })).sync).toBe("Unknown");
  const none = assess(null);
  expect([none.sync, none.health, none.deployed]).toEqual(["NotDeployed", "Missing", false]);
});

test("a revoked deployment is Missing, a Degraded phase is Degraded with the message as the reason", () => {
  expect(assess(rollout({ state: "REVOKED" })).health).toBe("Missing");
  const degraded = assess(rollout({ phase: "Degraded", message: "the model is unreachable" }));
  expect(degraded.health).toBe("Degraded");
  expect(degraded.reason).toContain("the model is unreachable");
});

test("a fleet that serves another share than the one that is wanted is not in sync, even on the right release", () => {
  const split = { percent: 25, match: "" };
  const r = rollout({
    candidateVersion: 3, split,
    observations: [
      { fleetId: "f1", generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: D2, candidatePercent: 25 },
      { fleetId: "f2", generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: D2, candidatePercent: 5 },
    ],
  });
  const a = assess(r);
  expect(a.fleets.map((f) => [f.fleetId, f.inSync, f.splitInSync])).toEqual([["f1", true, true], ["f2", false, false]]);
  expect(a.sync).toBe("OutOfSync");
});

test("tones keep colour from being the only signal and treat an unknown word as muted", () => {
  expect(tone("Synced")).toBe("ok");
  expect(tone("OutOfSync")).toBe("warn");
  expect(tone("Degraded")).toBe("bad");
  expect(tone("Progressing")).toBe("info");
  expect(tone("SomethingNew")).toBe("muted");
});

const canary = { type: "canary", steps: [{ percent: 5, pause: "10m", match: "" }, { percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }], match: "", autoPromote: false };

test("a canary plan shows the steps done, current and next", () => {
  const r = rollout({ candidateVersion: 3, currentStep: 1, split: { percent: 25, match: "" } }, { version: 3, strategy: canary });
  const p = planOf(r);
  expect(p.kind).toBe("canary");
  expect(p.steps.map((s) => [s.percent, s.state])).toEqual([[5, "done"], [25, "current"], [100, "next"]]);
  expect(p.steps[2].pause).toBe("");
});

test("a rollout with only a stable version has no plan, and a blue/green shows its match", () => {
  expect(planOf(rollout()).kind).toBe("none");
  const bg = rollout({ candidateVersion: 3, split: { percent: 100, match: "team=qa" } }, { version: 3, strategy: { type: "blueGreen", steps: [], match: "team=qa", autoPromote: false } });
  const p = planOf(bg);
  expect([p.kind, p.match]).toEqual(["blueGreen", "team=qa"]);
});

test("traffic is the stable version against the candidate, with the match the share applies within", () => {
  const r = rollout({ currentVersion: 2, candidateVersion: 3, split: { percent: 25, match: "tier=beta" } }, { version: 3, strategy: canary });
  expect(trafficOf(r)).toEqual({ stableVersion: 2, candidateVersion: 3, candidatePercent: 25, stablePercent: 75, match: "tier=beta" });
  expect(trafficOf(rollout())).toEqual({ stableVersion: 2, candidateVersion: 0, candidatePercent: 0, stablePercent: 100, match: "" });
});

const NOW = Date.parse("2026-11-18T12:00:00Z");

test("every wait has a sentence: a step due later, a person, a pause, a fleet that has not confirmed, health, an approval", () => {
  const said = (r: ApiRollout) => waitingFor(r, NOW).join(" ");
  const base = { candidateVersion: 3, currentStep: 1, split: { percent: 25, match: "" } };
  const confirmed = [{ fleetId: "f1", generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: D2, candidatePercent: 25 }];

  const due = rollout({ ...base, nextStepAt: "2026-11-18T12:07:00Z", observations: confirmed }, { version: 3, strategy: canary });
  expect(said(due)).toBe("Next step in 7 min.");

  const person = rollout({ ...base, currentStep: 2, split: { percent: 100, match: "" }, observations: [{ ...confirmed[0], candidatePercent: 100 }] }, { version: 3, strategy: canary });
  expect(said(person)).toContain("waits for a person");

  const paused = rollout({ ...base, paused: true, observations: confirmed }, { version: 3, strategy: canary, paused: true });
  expect(waitingFor(paused, NOW)[0]).toContain("Paused");

  const unconfirmed = rollout({
    ...base, nextStepAt: "2026-11-18T12:07:00Z",
    observations: [{ fleetId: "eu-prod", generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: D2, candidatePercent: 5 }],
  }, { version: 3, strategy: canary });
  expect(said(unconfirmed)).toContain("fleet eu-prod to confirm 25%");

  const degraded = rollout({ ...base, phase: "Degraded", message: "no replica is ready", observations: confirmed }, { version: 3, strategy: canary });
  expect(said(degraded)).toContain("Degraded");

  expect(said(rollout({ pendingPromotion: "pr_1" }))).toContain("approval");
  expect(waitingFor(rollout(), NOW)).toEqual([]);
});

test("time is said in words and a reading says how old it is", () => {
  expect(countdown("2026-11-18T12:00:30Z", NOW)).toBe("in 30 s");
  expect(countdown("2026-11-18T12:07:00Z", NOW)).toBe("in 7 min");
  expect(countdown("2026-11-18T13:30:00Z", NOW)).toBe("in 1 h 30 min");
  expect(countdown("2026-11-18T11:59:00Z", NOW)).toBe("now");
  expect(ago(new Date(NOW - 3000).toISOString(), NOW)).toBe("just now");
  expect(ago(new Date(NOW - 90_000).toISOString(), NOW)).toBe("1 min ago");
  expect(ago("", NOW)).toBe("never");
});

const envs = [
  { id: "e1", name: "dev", type: "dev", label: "Dev", enabled: true },
  { id: "e2", name: "prod", type: "prod", label: "Production", enabled: true },
];

function board() {
  const rolling = rollout({ candidateVersion: 3, currentStep: 0, split: { percent: 5, match: "" } }, { version: 3, strategy: canary });
  const degraded = rollout({ phase: "Degraded", message: "boom" });
  return buildBoard({
    environments: envs,
    agents: [{ id: "a1", name: "support" }, { id: "a2", name: "billing" }, { id: "a3", name: "triage" }],
    latestVersion: { a1: 3, a2: 2, a3: 1 },
    rollouts: { "a1/dev": rolling, "a1/prod": rollout(), "a2/dev": degraded, "a2/prod": null, "a3/dev": null, "a3/prod": null },
  });
}

test("the board lists what is most urgent first, with a cell per enabled environment, and counts what it shows", () => {
  const b = board();
  expect(b.rows.map((r) => r.name)).toEqual(["billing", "support", "triage"]);
  expect(b.rows[1].cells.map((c) => c.environment)).toEqual(["dev", "prod"]);
  expect(b.counts).toMatchObject({ agents: 3, deployed: 3, healthy: 2, degraded: 1, rollingOut: 1, notDeployed: 3 });
  expect(b.rows[1].cells[0].rolling).toEqual({ candidateVersion: 3, percent: 5, step: 0, steps: 3, paused: false });
});

test("filters show what needs a person: attention, rolling out, degraded, waiting for approval, not deployed", () => {
  const b = board();
  const names = (f: Filter, q = "") => b.rows.filter((r) => matches(r, f, q)).map((r) => r.name);
  expect(names("all")).toEqual(["billing", "support", "triage"]);
  expect(names("rolling")).toEqual(["support"]);
  expect(names("degraded")).toEqual(["billing"]);
  expect(names("attention")).toEqual(["billing", "support"]);
  expect(names("not-deployed")).toEqual(["triage"]);
  expect(names("all", " SUP ")).toEqual(["support"]);
});

test("the most urgent agent comes first whatever its name, and each agent has one sentence about it", () => {
  const healthy = rollout();
  const b = buildBoard({
    environments: envs,
    agents: [{ id: "a1", name: "alpha" }, { id: "a2", name: "beta" }, { id: "a3", name: "gamma" }, { id: "a4", name: "delta" }, { id: "a5", name: "omega" }],
    latestVersion: { a1: 2, a2: 2, a3: 2, a4: 3, a5: 1 },
    rollouts: {
      "a1/dev": healthy, "a1/prod": null,
      "a2/dev": rollout({ phase: "Degraded", message: "no replica is ready" }), "a2/prod": null,
      "a3/dev": rollout({ pendingPromotion: "pr_1" }), "a3/prod": null,
      "a4/dev": healthy, "a4/prod": null,
      "a5/dev": null, "a5/prod": null,
    },
  });
  expect(b.rows.map((r) => [r.name, r.rank])).toEqual([["beta", 0], ["gamma", 1], ["delta", 2], ["alpha", 3], ["omega", 4]]);
  expect(b.rows.map((r) => r.verdict.text)).toEqual([
    "Failing in dev: no replica is ready",
    "A change waits for approval in dev",
    "dev runs v2; v3 is the latest",
    "Everything runs and is healthy",
    "Not deployed anywhere yet",
  ]);
  expect(b.rows.map((r) => r.verdict.tone)).toEqual(["bad", "warn", "warn", "ok", "muted"]);
  expect(b.counts.needAttention).toBe(2);
});

test("a revoked rollout that still carries its stable version is stopped, not out of date, and is not counted as running", () => {
  const revoked = rollout({ state: "REVOKED", currentVersion: 1 }, { version: 1, revoked: true });
  const a = assess(revoked);
  expect([a.deployed, a.revoked, a.version, a.health]).toEqual([true, true, 1, "Missing"]);
  const b = buildBoard({ environments: envs, agents: [{ id: "a1", name: "support" }], latestVersion: { a1: 3 }, rollouts: { "a1/dev": revoked, "a1/prod": null } });
  expect(b.rows[0].outOfDate).toBe(false);
  expect(b.rows[0].verdict.text).toBe("Not deployed anywhere yet");
  expect(b.rows[0].cells[0].revoked).toBe(true);
});
