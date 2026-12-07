// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { actionsFor, explainError, type Action } from "./actions";
import type { ApiRollout } from "./types";

// What a person may do to a rollout, as pure decisions: which actions exist in which state, what each one sends, what it
// says it will do, why one is not available, and how a refusal is put in words.

const D1 = "sha256:" + "a".repeat(64);
const ACC = "acc-1";
const AGENT = "ag-1";

const canary = {
  type: "canary", match: "", autoPromote: false,
  steps: [{ percent: 5, pause: "10m", match: "" }, { percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }],
};

function rollout(status: Partial<ApiRollout["status"]> = {}, spec: Partial<ApiRollout["spec"]> = {}): ApiRollout {
  return {
    agentId: AGENT, environment: "dev", generation: "3",
    spec: { version: 3, paused: false, strategy: canary, ...spec },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [], pendingPromotion: "", candidateVersion: 3, currentStep: 1, paused: false, split: { percent: 25, match: "" }, nextStepAt: null,
      ...status,
    },
  };
}

const stableOnly = () => rollout({ candidateVersion: 0, split: null, currentStep: 0 }, { version: 2, strategy: null });
const sandbox = { name: "dev", type: "sandbox" };
const live = { name: "prod", type: "live" };
const owner = { role: "owner", permissions: ["agents.deploy", "deployments.manage", "deployments.read"] };
const developer = { role: "developer", permissions: ["agents.deploy", "deployments.read"] };
const reporter = { role: "reporter", permissions: ["agents.read", "deployments.read"] };

const ids = (a: Action[]) => a.map((x) => x.id);
const ctx = { accountId: ACC };
const byId = (a: Action[], id: string) => a.find((x) => x.id === id)!;

test("a canary in the middle of its plan can advance, pause, be made stable now, or be aborted", () => {
  const a = actionsFor(rollout(), sandbox, owner, ctx);
  expect(ids(a)).toEqual(["advance", "pause", "makeStable", "abort", "stop"]);
  expect(byId(a, "advance").label).toBe("Advance to 100% now");
  expect(byId(a, "advance").effect).toContain("Skips the rest of the 25% step");
});

test("on its last step the way forward completes the rollout and says v3 becomes the stable release", () => {
  const last = rollout({ currentStep: 2, split: { percent: 100, match: "" } });
  const a = actionsFor(last, sandbox, owner, ctx);
  expect(ids(a)).toEqual(["complete", "pause", "abort", "stop"]);
  expect(byId(a, "complete").label).toBe("Complete the rollout");
  expect(byId(a, "complete").effect).toContain("v3 becomes the stable release");
});

test("a paused rollout offers to resume instead of pause", () => {
  const a = actionsFor(rollout({ paused: true }, { paused: true }), sandbox, owner, ctx);
  expect(ids(a)).toContain("resume");
  expect(ids(a)).not.toContain("pause");
});

test("a blue/green can be made stable, paused or aborted, and a stable-only rollout can go back", () => {
  const bg = rollout({ split: { percent: 100, match: "team=qa" } }, { strategy: { type: "blueGreen", steps: [], match: "team=qa", autoPromote: false } });
  expect(ids(actionsFor(bg, sandbox, owner, ctx))).toEqual(["makeStable", "pause", "abort", "stop"]);
  expect(ids(actionsFor(stableOnly(), sandbox, owner, ctx))).toEqual(["rollback", "stop"]);
  expect(ids(actionsFor({ ...stableOnly(), status: { ...stableOnly().status, previousVersion: 0 } }, sandbox, owner, ctx))).toEqual(["stop"]);
  expect(actionsFor(rollout({ state: "REVOKED" }), sandbox, owner, ctx)).toEqual([]);
});

test("a revoked rollout keeps its version in the read model and still offers no action, not even Stop", () => {
  const r = rollout({ state: "REVOKED", candidateVersion: 0, split: null }, { version: 2, revoked: true, strategy: null });
  expect(actionsFor(r, sandbox, owner, ctx)).toEqual([]);
  expect(actionsFor(r, live, owner, ctx)).toEqual([]);
});

test("Stop serving is offered for an active rollout, asks for a confirmation, and says nothing is served until a version is applied", () => {
  const stop = byId(actionsFor(stableOnly(), sandbox, owner, ctx), "stop");
  expect(stop.label).toBe("Stop serving");
  expect(stop.confirm).toBe(true);
  expect(stop.danger).toBe(false);
  expect(stop.approval).toBe(false);
  expect(stop.disabled).toBe("");
  expect(stop.effect).toContain("Nothing is served until a version is applied again");
  expect(stop.request).toEqual({ method: "POST", path: `/api/v1/accounts/${ACC}/agents/${AGENT}/environments/dev/rollout:revoke`, body: { expectedGeneration: "3" } });
  // A canary in progress can be stopped as well: the candidate ends with it.
  expect(ids(actionsFor(rollout(), sandbox, owner, ctx))).toContain("stop");
});

test("Stop serving needs the permission to manage deployments, and a role without it is told which", () => {
  const stop = (p: typeof owner | null) => byId(actionsFor(stableOnly(), sandbox, p, ctx), "stop");
  expect(stop(developer).disabled).toContain("deployments.manage");
  expect(stop(reporter).disabled).toContain("deployments.manage");
  expect(stop(owner).disabled).toBe("");
  expect(stop(null).disabled).toBe("");
});

test("each action sends the request the API expects, with the generation the person saw", () => {
  const a = actionsFor(rollout(), sandbox, owner, ctx);
  const rolloutPath = `/api/v1/accounts/${ACC}/agents/${AGENT}/environments/dev/rollout`;
  expect(byId(a, "advance").request).toEqual({ method: "POST", path: `${rolloutPath}:advance`, body: { expectedGeneration: "3" } });
  expect(byId(a, "pause").request).toEqual({ method: "PUT", path: rolloutPath, body: { spec: { version: 3, strategy: canary, paused: true }, expectedGeneration: "3" } });
  expect(byId(a, "makeStable").request.body).toEqual({ spec: { version: 3, paused: false }, expectedGeneration: "3" });
  expect(byId(a, "abort").request.body).toEqual({ spec: { version: 2, paused: false }, expectedGeneration: "3" });

  const resume = byId(actionsFor(rollout({ paused: true }, { paused: true }), sandbox, owner, ctx), "resume");
  expect(resume.request.body).toEqual({ spec: { version: 3, strategy: canary, paused: false }, expectedGeneration: "3" });

  const back = byId(actionsFor(stableOnly(), sandbox, owner, ctx), "rollback");
  expect(back.request).toEqual({ method: "POST", path: `/api/v1/accounts/${ACC}/agents/${AGENT}/environments/dev:rollback`, body: { expectedGeneration: "3" } });
});

test("every action says what it will do to traffic and to running conversations, and the ones that change it ask first", () => {
  const a = actionsFor(rollout(), sandbox, owner, ctx);
  expect(byId(a, "abort").effect).toBe("v3 stops serving new conversations and v2 serves all of them. Conversations that already started keep their release.");
  expect(byId(a, "makeStable").effect).toContain("v3 serves every new conversation at once");
  expect(byId(a, "pause").effect).toContain("stays at 25%");
  expect([byId(a, "advance"), byId(a, "makeStable"), byId(a, "abort")].map((x) => x.confirm)).toEqual([true, true, true]);
  expect(byId(a, "pause").confirm).toBe(false);
  // Red is for what widens exposure. Stopping cuts it, so in an incident the safe way is not painted as the dangerous one.
  expect(byId(a, "makeStable").danger).toBe(true);
  expect(byId(a, "abort").danger).toBe(false);
  expect(byId(actionsFor(stableOnly(), sandbox, owner, ctx), "rollback").danger).toBe(false);
  expect(byId(a, "advance").danger).toBe(false);
  expect(byId(actionsFor(stableOnly(), sandbox, owner, ctx), "rollback").effect).toContain("New conversations get v1");
});

test("an action the role may not take is shown disabled with the permission and the role", () => {
  const a = actionsFor(rollout(), sandbox, reporter, ctx).filter((x) => x.id !== "stop"); // Stop has its own permission, tested below
  for (const x of a) {
    expect(x.disabled).toContain("agents.deploy");
    expect(x.disabled).toContain("reporter");
  }
  expect(actionsFor(rollout(), sandbox, developer, ctx).filter((x) => x.id !== "stop").every((x) => x.disabled === "")).toBe(true);
  // When the permissions could not be read, the server decides.
  expect(actionsFor(rollout(), sandbox, null, ctx).every((x) => x.disabled === "")).toBe(true);
});

test("in production a change of what runs waits for approval, while cutting exposure does not", () => {
  const a = actionsFor(rollout(), live, owner, ctx);
  expect(byId(a, "makeStable").approval).toBe(true);
  expect(byId(a, "makeStable").effect).toContain("waits for approval");
  expect(byId(a, "pause").approval).toBe(true);
  expect(byId(a, "advance").approval).toBe(false);
  expect(byId(a, "abort").approval).toBe(false);
  expect(actionsFor(rollout(), sandbox, owner, ctx).some((x) => x.approval)).toBe(false);
});

test("going back in production needs the permission to manage deployments", () => {
  const prod = { ...stableOnly(), environment: "prod" };
  expect(byId(actionsFor(prod, live, developer, ctx), "rollback").disabled).toContain("deployments.manage");
  expect(byId(actionsFor(prod, live, owner, ctx), "rollback").disabled).toBe("");
  expect(byId(actionsFor(stableOnly(), sandbox, developer, ctx), "rollback").disabled).toBe("");
});

test("a change that waits for approval is replaced by a new one, and the action says so", () => {
  const a = actionsFor(rollout({ pendingPromotion: "pr_9" }), live, owner, ctx);
  expect(byId(a, "makeStable").effect).toContain("replaces the promotion pr_9 that is waiting");
});

test("a refusal is put in words a person can act on", () => {
  expect(explainError(409, "dev is at generation 4, not 3: reload and try again")).toContain("changed while you were looking");
  expect(explainError(403, "your role (reporter) does not hold agents.deploy")).toContain("Your role may not do this");
  expect(explainError(400, "there is no earlier known-good release of this agent in dev")).toBe("there is no earlier known-good release of this agent in dev");
  expect(explainError(404, "")).toContain("no longer exists");
  expect(explainError(502, "")).toContain("could not be reached");
  expect(explainError(500, "boom")).toContain("boom");
});
