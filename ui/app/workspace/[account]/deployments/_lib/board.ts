// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { assess, type Assessment, type Tone } from "./assess";
import { t } from "./i18n";
import { planOf } from "./rollout";
import type { ApiEnvironment, ApiFleet, ApiRollout } from "./types";

export type Rolling = { candidateVersion: number; percent: number; step: number; steps: number; paused: boolean };

export type Cell = Assessment & {
  environment: string;
  enabled: boolean;
  rolling: Rolling | null;
  pendingPromotion: string;
};

export type Verdict = { tone: Tone; text: string };

export type Row = {
  agentId: string;
  name: string;
  latestVersion: number;
  outOfDate: boolean;
  cells: Cell[];
  /** One sentence about the agent: the worst thing about it, or that all is well. */
  verdict: Verdict;
  /** How urgent the agent is: 0 failing, 1 waits for approval, 2 rolling out or behind, 3 healthy, 4 not deployed. */
  rank: number;
};

export type Counts = {
  agents: number;
  /** Agents that are failing, wait for approval, or are behind: what a person should look at first. */
  needAttention: number;
  deployed: number;
  notDeployed: number;
  synced: number;
  outOfSync: number;
  unknown: number;
  healthy: number;
  progressing: number;
  degraded: number;
  rollingOut: number;
  awaitingApproval: number;
  outOfDate: number;
};

export type Board = { environments: { name: string; label: string; enabled: boolean }[]; rows: Row[]; counts: Counts };

export type BoardInput = {
  environments: Pick<ApiEnvironment, "name" | "label" | "enabled">[];
  agents: { id: string; name: string }[];
  latestVersion: Record<string, number>;
  /** rollouts by "agentId/environment"; null where nothing is deployed. */
  rollouts: Record<string, ApiRollout | null>;
  /** The fleets of the project, to name the ones a deployment waits for; null or missing when they could not be read. */
  fleets?: ApiFleet[] | null;
};

function cellOf(env: { name: string; enabled: boolean }, rollout: ApiRollout | null): Cell {
  const a = assess(rollout);
  let rolling: Rolling | null = null;
  if (rollout && rollout.status.candidateVersion > 0) {
    const plan = planOf(rollout);
    rolling = {
      candidateVersion: rollout.status.candidateVersion, percent: rollout.status.split?.percent ?? 0,
      step: rollout.status.currentStep, steps: plan.steps.length, paused: plan.paused,
    };
  }
  return { ...a, environment: env.name, enabled: env.enabled, rolling, pendingPromotion: rollout?.status.pendingPromotion ?? "" };
}

function verdictOf(name: string, cells: Cell[], latest: number, outOfDate: boolean): { verdict: Verdict; rank: number } {
  const live = cells.filter((c) => c.deployed && !c.revoked);
  if (live.length === 0) return { verdict: { tone: "muted", text: t("Not deployed anywhere yet") }, rank: 4 };
  const failing = live.filter((c) => c.health === "Degraded");
  if (failing.length > 0) {
    const first = failing[0];
    return { verdict: { tone: "bad", text: first.reason ? t("Failing in {envs}: {reason}", { envs: failing.map((c) => c.environment).join(", "), reason: first.reason }) : t("Failing in {envs}", { envs: failing.map((c) => c.environment).join(", ") }) }, rank: 0 };
  }
  const waiting = live.find((c) => c.pendingPromotion);
  if (waiting) return { verdict: { tone: "warn", text: t("A change waits for approval in {env}", { env: waiting.environment }) }, rank: 1 };
  const rolling = live.find((c) => c.rolling);
  if (rolling?.rolling) {
    const r = rolling.rolling;
    return { verdict: { tone: "info", text: r.paused ? t("Paused v{v} in {env} at {p}%", { v: r.candidateVersion, env: rolling.environment, p: r.percent }) : t("Rolling out v{v} in {env} at {p}%", { v: r.candidateVersion, env: rolling.environment, p: r.percent }) }, rank: 2 };
  }
  const behind = live.find((c) => c.version < latest);
  if (behind || outOfDate) {
    return { verdict: { tone: "warn", text: behind ? t("{env} runs v{v}; v{latest} is the latest", { env: behind.environment, v: behind.version, latest }) : t("Fleets are catching up") }, rank: 2 };
  }
  return { verdict: { tone: "ok", text: t("Everything runs and is healthy") }, rank: 3 };
}

/** buildBoard compares desired with observed for every agent in every environment that is on or has something running. */
export function buildBoard(input: BoardInput): Board {
  const environments = input.environments.filter((e) => e.enabled || input.agents.some((a) => input.rollouts[`${a.id}/${e.name}`]));
  const rows: Row[] = input.agents.map((agent) => {
    const latestVersion = input.latestVersion[agent.id] ?? 0;
    const cells = environments.map((e) => cellOf(e, input.rollouts[`${agent.id}/${e.name}`] ?? null));
    const outOfDate = cells.some((c) => c.deployed && !c.revoked && (c.version < latestVersion || c.sync === "OutOfSync"));
    return { agentId: agent.id, name: agent.name, latestVersion, outOfDate, cells, ...verdictOf(agent.name, cells, latestVersion, outOfDate) };
  }).sort((a, b) => a.rank - b.rank || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));

  const counts: Counts = {
    agents: rows.length, needAttention: rows.filter((r) => r.rank <= 1).length, deployed: 0, notDeployed: 0, synced: 0, outOfSync: 0, unknown: 0, healthy: 0, progressing: 0,
    degraded: 0, rollingOut: 0, awaitingApproval: 0, outOfDate: rows.filter((r) => r.outOfDate).length,
  };
  for (const r of rows) {
    for (const c of r.cells) {
      if (!c.deployed) {
        if (c.enabled) counts.notDeployed++;
        continue;
      }
      counts.deployed++;
      if (c.sync === "Synced") counts.synced++;
      if (c.sync === "OutOfSync") counts.outOfSync++;
      if (c.sync === "Unknown") counts.unknown++;
      if (c.health === "Healthy") counts.healthy++;
      if (c.health === "Progressing") counts.progressing++;
      if (c.health === "Degraded") counts.degraded++;
      if (c.rolling) counts.rollingOut++;
      if (c.pendingPromotion) counts.awaitingApproval++;
    }
  }
  return { environments: environments.map((e) => ({ name: e.name, label: e.label, enabled: e.enabled })), rows, counts };
}

export type Filter = "all" | "attention" | "rolling" | "degraded" | "approval" | "not-deployed";

export const filters: { id: Filter; label: string; hint: string }[] = [
  { id: "all", label: "All", hint: "Every agent" },
  { id: "attention", label: "Needs attention", hint: "Not synced, not healthy, or behind its latest release" },
  { id: "rolling", label: "Rolling out", hint: "A candidate runs next to the stable release" },
  { id: "degraded", label: "Degraded", hint: "A fleet reports a failure" },
  { id: "approval", label: "Waiting for approval", hint: "A promotion needs a decision" },
  { id: "not-deployed", label: "Not deployed", hint: "Published but running nowhere" },
];

const live = (r: Row) => r.cells.filter((c) => c.deployed && !c.revoked);

export function matches(row: Row, filter: Filter, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (q && !row.name.toLowerCase().includes(q)) return false;
  const cells = live(row);
  switch (filter) {
    case "all": return true;
    case "attention": return row.outOfDate || cells.some((c) => c.sync !== "Synced" || c.health !== "Healthy");
    case "rolling": return cells.some((c) => c.rolling !== null);
    case "degraded": return cells.some((c) => c.health === "Degraded");
    case "approval": return cells.some((c) => c.pendingPromotion !== "");
    case "not-deployed": return cells.length === 0;
  }
}
