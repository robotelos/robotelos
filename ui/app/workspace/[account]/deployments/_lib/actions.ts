// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { t } from "./i18n";
import { planOf, trafficOf } from "./rollout";
import { num, type ApiRollout } from "./types";

// What a person may do to a rollout, decided without a browser: which actions exist in which state, what each one sends,
// what it says it will do, and why one is not available. Whether an action is allowed is the server's decision; the
// permissions only let the screen say so before the click.

export type Permissions = { role: string; permissions: string[] } | null;

export type ActionId = "advance" | "complete" | "pause" | "resume" | "makeStable" | "abort" | "rollback" | "stop";

export type Action = {
  id: ActionId;
  label: string;
  /** What it does to traffic and to running conversations, in sentences. */
  effect: string;
  /** Asks for a confirmation before it is sent. */
  confirm: boolean;
  /** Widens what runs for everyone, which is hard to take back: shown as a caution. The ways that cut exposure are not. */
  danger: boolean;
  /** In this environment the change waits for approval instead of taking effect. */
  approval: boolean;
  /** Empty when the person may take it; otherwise why not. */
  disabled: string;
  request: { method: "PUT" | "POST"; path: string; body: Record<string, unknown> };
};

type Env = { name: string; type: string } | undefined;

const approval = () => ` ${t("In production it waits for approval before it takes effect.")}`;

function missing(perms: Permissions, needs: string[]): string {
  if (!perms) return "";
  const lacking = needs.find((n) => !perms.permissions.includes(n));
  return lacking ? t("Needs the permission {permission}; your role ({role}) does not hold it.", { permission: lacking, role: perms.role }) : "";
}

/** actionsFor lists what may be done to a rollout now, in the order a person would reach for it. */
export function actionsFor(r: ApiRollout, env: Env, perms: Permissions, ctx: { accountId: string }): Action[] {
  if (r.status.state === "REVOKED") return [];
  const plan = planOf(r);
  const traffic = trafficOf(r);
  const gated = env?.type === "live";
  const environment = env?.name ?? r.environment;
  const generation = String(num(r.generation));
  const base = `/api/v1/accounts/${encodeURIComponent(ctx.accountId)}/agents/${encodeURIComponent(r.agentId)}/environments/${encodeURIComponent(environment)}`;
  const stable = traffic.stableVersion;
  const candidate = traffic.candidateVersion;
  const waiting = r.status.pendingPromotion;

  const apply = (spec: Record<string, unknown>) => ({ method: "PUT" as const, path: `${base}/rollout`, body: { spec, expectedGeneration: generation } });
  const make = (a: Omit<Action, "disabled"> & { needs?: string[] }): Action => {
    const { needs, ...rest } = a;
    return { ...rest, disabled: missing(perms, needs ?? ["agents.deploy"]) };
  };
  const replaces = (needsApproval: boolean) => (needsApproval && waiting ? ` ${t("It replaces the promotion {id} that is waiting.", { id: waiting })}` : "");
  const out: Action[] = [];
  // Stopping serving is the last resort in every active state, so it comes last; it ends a candidate with the stable release.
  const stop = () => make({
    id: "stop", label: t("Stop serving"), confirm: true, danger: false, approval: false,
    effect: t("{env} stops serving this agent: new conversations are refused. Nothing is served until a version is applied again. Conversations that already started keep their release.", { env: environment }),
    request: { method: "POST", path: `${base}/rollout:revoke`, body: { expectedGeneration: generation } },
    needs: ["deployments.manage"],
  });

  if (plan.kind === "none") {
    if (r.status.previousVersion > 0) {
      out.push(make({
        id: "rollback", label: t("Go back to v{v}", { v: r.status.previousVersion }), confirm: true, danger: false, approval: false,
        effect: t("New conversations get v{v} again, as a new generation: the last release that ran healthy before this one. Conversations that already started keep their release.", { v: r.status.previousVersion }),
        request: { method: "POST", path: `${base}:rollback`, body: { expectedGeneration: generation } },
        needs: gated ? ["agents.deploy", "deployments.manage"] : ["agents.deploy"],
      }));
    }
    out.push(stop());
    return out;
  }

  const steps = plan.steps;
  const at = steps.findIndex((s) => s.state === "current");
  const lastStep = plan.kind === "canary" && at >= 0 && at === steps.length - 1;

  if (plan.kind === "canary" && at >= 0) {
    const advanceRequest = { method: "POST" as const, path: `${base}/rollout:advance`, body: { expectedGeneration: generation } };
    if (lastStep) {
      out.push(make({
        id: "complete", label: t("Complete the rollout"), confirm: true, danger: false, approval: false,
        effect: t("v{c} becomes the stable release and serves every new conversation. The plan ends. Conversations that already started keep their release.", { c: candidate }),
        request: advanceRequest,
      }));
    } else {
      const next = steps[at + 1].percent;
      out.push(make({
        id: "advance", label: t("Advance to {p}% now", { p: next }), confirm: true, danger: false, approval: false,
        effect: t("Skips the rest of the {from}% step: v{c} serves {p}% of new conversations at once, without waiting for the step's pause.", { from: steps[at].percent, c: candidate, p: next }),
        request: advanceRequest,
      }));
    }
  }

  const pushMakeStable = () => {
    if (lastStep) return;
    out.push(make({
      id: "makeStable", label: plan.kind === "blueGreen" ? t("Make v{c} the stable release", { c: candidate }) : t("Make v{c} stable now", { c: candidate }),
      confirm: true, danger: true, approval: gated,
      effect: `${t("v{c} serves every new conversation at once and the plan ends. Conversations that already started keep their release.", { c: candidate })}${gated ? approval() + replaces(true) : ""}`,
      request: apply({ version: candidate, paused: false }),
    }));
  };

  // A canary moves on by its steps, so pausing comes before skipping them; a blue/green has no steps, so making it stable is its way forward.
  if (plan.kind === "blueGreen") pushMakeStable();
  const spec = (paused: boolean) => ({ version: candidate, ...(r.spec.strategy ? { strategy: r.spec.strategy } : {}), paused });
  if (plan.paused) {
    out.push(make({
      id: "resume", label: t("Resume"), confirm: false, danger: false, approval: gated,
      effect: `${t("The plan continues from the current step; the waiting time of the step starts again.")}${gated ? approval() : ""}`,
      request: apply(spec(false)),
    }));
  } else {
    out.push(make({
      id: "pause", label: t("Pause"), confirm: false, danger: false, approval: gated,
      effect: `${t("The plan stays at {p}% and takes no step until you resume. Nothing changes for conversations.", { p: traffic.candidatePercent })}${gated ? approval() : ""}`,
      request: apply(spec(true)),
    }));
  }

  if (plan.kind !== "blueGreen") pushMakeStable();

  out.push(make({
    id: "abort", label: t("Stop and keep v{s}", { s: stable }), confirm: true, danger: false, approval: false,
    effect: t("v{c} stops serving new conversations and v{s} serves all of them. Conversations that already started keep their release.", { c: candidate, s: stable }),
    request: apply({ version: stable, paused: false }),
  }));
  out.push(stop());
  return out;
}

/** explainError puts a refusal of the API in words a person can act on. */
export function explainError(status: number, message: string): string {
  switch (true) {
    case status === 409:
      return t("This rollout changed while you were looking at it, so nothing was done. The screen shows the current state now; look again and repeat the action if you still want it.");
    case status === 403:
      return `${t("Your role may not do this.")} ${message}`.trim();
    case status === 404:
      return t("The agent or the environment no longer exists.");
    case status === 502 || status === 503 || status === 504:
      return t("The control plane could not be reached. Nothing was changed; try again in a moment.");
    case status === 400 || status === 412 || status === 422:
      return message || t("The control plane refused the request.");
    default:
      return t("The control plane could not do it: {reason}", { reason: message || t("status {n}", { n: status }) });
  }
}
