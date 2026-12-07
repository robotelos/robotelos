// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { Page, Route } from "@playwright/test";

// A stubbed Platform API for the Deployments screens: one project with two environments and three agents, one of them in a canary.

export const ACCOUNT = "22222222-2222-4222-8222-222222222222";
const D1 = "sha256:" + "a".repeat(64);
const D2 = "sha256:" + "b".repeat(64);

const project = { id: ACCOUNT, name: "Northwind", slug: "northwind", isPersonalAccount: false, accountRole: "owner" };

const environments = [
  { id: "e1", name: "dev", type: "sandbox", label: "Dev", enabled: true, progressDeadlineSeconds: 300 },
  { id: "e2", name: "prod", type: "live", label: "Production", enabled: true, progressDeadlineSeconds: 300 },
];

const agents = [
  { id: "a-support", name: "support" },
  { id: "a-billing", name: "billing" },
  { id: "a-triage", name: "triage" },
];

const obs = (fleetId: string, over: Record<string, unknown> = {}) => ({
  fleetId, generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: "", candidatePercent: 0, ...over,
});

function rollout(agentId: string, environment: string, status: Record<string, unknown> = {}, spec: Record<string, unknown> = {}) {
  return {
    agentId, environment, generation: "3", spec: { version: 2, paused: false, ...spec },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [obs("us-dev")], pendingPromotion: "", candidateVersion: 0, currentStep: 0, paused: false, split: null, nextStepAt: null,
      ...status,
    },
  };
}

const canarySpec = {
  version: 3, paused: false,
  strategy: { type: "canary", match: "", autoPromote: false, steps: [{ percent: 5, pause: "10m", match: "" }, { percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }] },
};

/** The fleets granted to the project, as ListAccountFleets writes them: what the control plane derived and what the fleet reports. */
export function fleet(name: string, observation: Record<string, unknown> = {}, over: Record<string, unknown> = {}) {
  return { id: `fleet-${name}`, name, fleetClass: "nonprod", status: "active", observation: { connected: false, ...observation }, ...over };
}
const secondsAgo = (n: number) => new Date(Date.now() - n * 1000).toISOString();
export const seen = secondsAgo;

/** The two fleets that the rollouts of fleetBoard are observed by (their ids are their names, so those screens read as before). */
export const defaultFleets = [
  { id: "eu-dev", name: "eu-dev", fleetClass: "nonprod", status: "active", observation: { connected: true, firstSeenTime: secondsAgo(3600), lastSeenTime: secondsAgo(8), agentVersion: "v0.9.1", releasesByPhase: { Ready: 2 }, pools: 1, poolsReady: 1, readyReplicas: 2 } },
  { id: "us-dev", name: "us-dev", fleetClass: "nonprod", status: "active", observation: { connected: true, firstSeenTime: secondsAgo(3600), lastSeenTime: secondsAgo(8), agentVersion: "v0.9.1", releasesByPhase: { Ready: 2 }, pools: 1, poolsReady: 1, readyReplicas: 2 } },
];

export type Call = { method: string; path: string; body: unknown };

export type Stub = {
  rollouts?: Record<string, unknown>;
  signedOut?: boolean;
  agentsList?: unknown[];
  failBoard?: boolean;
  /** The role and permissions the API reports; the owner's by default. */
  role?: { role: string; permissions: string[] };
  /** The answer to a write: a refusal, or the promotion that a change waits in. */
  writeRefusal?: { status: number; message: string };
  promotion?: string;
  /** Every write that arrives is recorded here. */
  calls?: Call[];
  /** How many times a rollout was read. */
  reads?: { rollout: number; fleets?: number };
  /** The fleets granted to the project; defaultFleets when not set. */
  fleets?: unknown[];
  /** The fleets cannot be read. */
  failFleets?: boolean;
};

export const OWNER = { role: "owner", permissions: ["agents.deploy", "deployments.manage", "deployments.read", "agents.read"] };
export const REPORTER = { role: "reporter", permissions: ["agents.read", "deployments.read"] };

export async function stub(page: Page, s: Stub = {}) {
  await page.route("**/api/**", async (route: Route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    if (path === "/api/v1/users/me") {
      if (s.signedOut) return route.fulfill({ status: 401, body: "authentication required" });
      return route.fulfill({ json: { userId: "u1", email: "alex@example.test", displayName: "Alex", activeAccountId: ACCOUNT } });
    }
    if (path === "/api/v1/accounts") return route.fulfill({ json: { accounts: [project] } });
    if (s.failBoard && path.endsWith("/environments")) return route.fulfill({ status: 500, json: { message: "the control plane is unreachable" } });
    if (path.endsWith("/environments")) return route.fulfill({ json: { environments } });
    if (path.endsWith("/agents")) return route.fulfill({ json: { agents: s.agentsList ?? agents, nextPageToken: "" } });
    const agentOnly = /\/agents\/([^/]+)$/.exec(path);
    if (agentOnly) {
      const a = agents.find((x) => x.id === agentOnly[1]);
      return a ? route.fulfill({ json: a }) : route.fulfill({ status: 404, json: { message: "agent not found" } });
    }
    if (/\/agents\/[^/]+\/releases$/.test(path)) {
      const id = /\/agents\/([^/]+)\/releases$/.exec(path)![1];
      const latest = id === "a-support" ? 3 : id === "a-billing" ? 2 : 1;
      return route.fulfill({ json: { releases: Array.from({ length: latest }, (_, i) => ({ id: `v${i + 1}`, number: i + 1, status: "published" })) } });
    }
    const method = route.request().method();
    if (method !== "GET") {
      if (s.calls) s.calls.push({ method, path, body: route.request().postDataJSON() });
      if (s.writeRefusal) return route.fulfill({ status: s.writeRefusal.status, json: { message: s.writeRefusal.message } });
      const stopped = /\/agents\/([^/]+)\/environments\/([^/]+)\/rollout:revoke$/.exec(path);
      // A revoked rollout reads back with its stable version, spec.revoked and the state REVOKED.
      if (stopped) return route.fulfill({ json: rollout(stopped[1], stopped[2], { state: "REVOKED", phase: "Ready" }, { revoked: true }) });
      return route.fulfill({ json: { agentId: "a-support", environment: "dev", generation: "4", spec: {}, status: { pendingPromotion: s.promotion ?? "" } } });
    }
    if (path.endsWith("/fleets")) {
      if (s.reads) s.reads.fleets = (s.reads.fleets ?? 0) + 1;
      if (s.failFleets) return route.fulfill({ status: 500, json: { message: "the control plane is unreachable" } });
      return route.fulfill({ json: { fleets: s.fleets ?? defaultFleets } });
    }
    if (path.endsWith("/permissions")) return route.fulfill({ json: s.role ?? OWNER });
    const roll = /\/agents\/([^/]+)\/environments\/([^/]+)\/rollout$/.exec(path);
    if (roll) {
      if (s.reads) s.reads.rollout++;
      const found = (s.rollouts ?? {})[`${roll[1]}/${roll[2]}`];
      return found ? route.fulfill({ json: found }) : route.fulfill({ status: 404, json: { message: "not deployed" } });
    }
    if (path.endsWith("/rollout/revisions")) {
      return route.fulfill({ json: { revisions: [{ id: "d2", kind: "deploy", status: "applying", version: 3, digest: D2, generation: "3", startTime: new Date(Date.now() - 120_000).toISOString() }] } });
    }
    if (path.endsWith("/fleet-events")) {
      return route.fulfill({ json: { events: [{ id: "1", fleetId: "us-dev", kind: "release.phase", agentId: "a-support", environment: "dev", generation: "3", phase: "Ready", message: "fleet us-dev: generation 3 Ready", candidatePercent: 5, createTime: new Date(Date.now() - 60_000).toISOString() }] } });
    }
    if (path.endsWith("/promotions")) return route.fulfill({ json: { promotions: [] } });
    return route.fulfill({ status: 404, json: { message: "unexpected " + path } });
  });
}

export const fleetBoard = {
  "a-support/dev": rollout("a-support", "dev", {
    candidateVersion: 3, currentStep: 1, split: { percent: 25, match: "" },
    nextStepAt: new Date(Date.now() + 7 * 60_000).toISOString(),
    observations: [obs("us-dev", { candidateDigest: D2, candidatePercent: 25 }), obs("eu-dev", { candidateDigest: D2, candidatePercent: 5 })],
  }, canarySpec),
  "a-support/prod": rollout("a-support", "prod"),
  "a-billing/dev": rollout("a-billing", "dev", { phase: "Degraded", message: "no replica is ready" }),
};

/** A rollout that was stopped: it keeps its stable version and spec.revoked, and its state is REVOKED. */
export const revokedRollout = () => rollout("a-support", "dev", { state: "REVOKED" }, { revoked: true });

