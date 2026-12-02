// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ActionId } from "./actions";
import { assess, phaseWord } from "./assess";
import { t } from "./i18n";
import { planOf, trafficOf, waitingFor } from "./rollout";
import type { Tone } from "./assess";
import { num, type ApiDeployment, type ApiFleet, type ApiFleetEvent, type ApiRollout } from "./types";

// The sentence at the top of a rollout. Sync, health, the plan and what it waits for are four readings; a person needs one:
// what is going on, whether to act, and what to do first. The detail underneath keeps the facts.

export type Headline = {
  tone: Tone;
  title: string;
  /** Where a plan is, such as "Step 2 of 3". */
  progress?: string;
  detail: string;
  /** The one action worth taking now, or null when there is nothing to do but watch. */
  next: ActionId | null;
  /** Why that action, in a sentence. */
  why: string;
};

const none = (h: Omit<Headline, "next" | "why">): Headline => ({ ...h, next: null, why: "" });

/** headlineOf says what is going on with a rollout and, when something should be done, what. */
export function headlineOf(r: ApiRollout, now: number, fleets?: ApiFleet[] | null): Headline {
  const a = assess(r);
  const plan = planOf(r);
  const tf = trafficOf(r);
  const hasCandidate = tf.candidateVersion > 0;
  const running = hasCandidate ? tf.candidateVersion : tf.stableVersion;

  if (r.status.state === "REVOKED") {
    return none({ tone: "muted", title: t("Stopped: nothing runs here"), detail: t("This environment no longer serves the agent.") });
  }

  if (a.health === "Degraded") {
    const problem = r.status.message || t("A fleet reports a failure");
    const detail = `${/[.!?]$/.test(problem) ? problem : `${problem}.`}${hasCandidate ? ` ${t("A degraded release does not advance.")}` : ""}`;
    const failing = t("Needs attention: v{v} is failing", { v: running });
    if (hasCandidate) {
      return { tone: "bad", title: failing, detail, next: "abort", why: t("A failing candidate should not keep taking traffic.") };
    }
    if (r.status.previousVersion > 0) {
      return { tone: "bad", title: failing, detail, next: "rollback", why: t("It is the way back from here.") };
    }
    return none({ tone: "bad", title: failing, detail });
  }

  if (r.status.pendingPromotion) {
    return none({ tone: "warn", title: t("A change waits for approval"), detail: t("Promotion {id} changes nothing until it is approved. What runs now stays as it is.", { id: r.status.pendingPromotion }) });
  }

  if (plan.kind !== "none" && plan.paused) {
    return { tone: "warn", title: t("Paused at {p}%", { p: tf.candidatePercent }), detail: t("The plan takes no step until it is resumed."), next: "resume", why: t("Nothing changes for traffic until you do.") };
  }

  if (plan.kind === "canary") {
    const at = plan.steps.findIndex((s) => s.state === "current");
    const confirmed = a.fleets.length > 0 && a.fleets.every((f) => f.inSync);
    const waits = waitingFor(r, now, fleets);
    const progress = at >= 0 ? t("Step {n} of {total}", { n: at + 1, total: plan.steps.length }) : undefined;
    if (confirmed && !r.status.nextStepAt) {
      const last = at === plan.steps.length - 1;
      return {
        tone: "info", progress, title: t("Rolling out v{v}: this step is waiting for you", { v: running }), detail: waits.join(" "),
        next: last ? "complete" : "advance", why: t("Every fleet confirmed {p}% and the release is healthy.", { p: tf.candidatePercent }),
      };
    }
    return none({ tone: "info", progress, title: t("Rolling out v{v} to {p}% of new conversations", { v: running, p: tf.candidatePercent }), detail: waits.join(" ") });
  }

  if (plan.kind === "blueGreen") {
    return none({ tone: "info", title: t("Testing v{v} on matching conversations only", { v: running }), detail: waitingFor(r, now, fleets).join(" ") });
  }

  if (a.fleets.length === 0) {
    return none({ tone: "muted", title: t("Waiting for the first fleet to report"), detail: t("Until one does, nothing confirms that this release runs.") });
  }
  if (a.sync === "OutOfSync") {
    const inSync = a.fleets.filter((f) => f.inSync).length;
    return none({ tone: "warn", title: t("Fleets are catching up"), detail: t("{n} of {total} fleets run v{v}.", { n: inSync, total: a.fleets.length, v: tf.stableVersion }) });
  }
  if (a.health === "Healthy") {
    return none({
      tone: "ok", title: t("v{v} runs everywhere", { v: tf.stableVersion }),
      detail: a.fleets.length === 1 ? t("The fleet runs it and reports healthy.") : t("All {n} fleets run it and report healthy.", { n: a.fleets.length }),
    });
  }
  return none({ tone: "info", title: t("v{v} is being applied", { v: tf.stableVersion }), detail: t("The fleets report that they are still applying it.") });
}

export type TimelineItem = { id: string; at: string; kind: "change" | "fleet"; text: string };

const said = (kind: string, v: number, status: string): string => {
  const s = statusWord(status);
  switch (kind) {
    case "deploy": return t("Deployed v{v} ({status})", { v, status: s });
    case "promotion": return t("Promoted v{v} ({status})", { v, status: s });
    case "rollback": return t("Went back to v{v} ({status})", { v, status: s });
    case "abort": return t("Stopped the candidate, kept v{v} ({status})", { v, status: s });
    default: return `${kind} v${v} (${s})`;
  }
};

/** statusWord is the state of a change in words; one it does not know is shown as it came. */
function statusWord(status: string): string {
  switch (status) {
    case "applying": return t("applying");
    case "completed": return t("completed");
    case "failed": return t("failed");
    case "pending": return t("pending");
    case "superseded": return t("superseded");
    default: return status;
  }
}

/**
 * fleetSaid is what a fleet reported, in words a person uses. The control plane's own template ("fleet us-dev: generation 3
 * Ready") repeats the fleet and speaks of generations; a message a fleet wrote itself is kept, since it says something.
 */
function fleetSaid(e: ApiFleetEvent): string {
  const template = /^fleet \S+: generation \d+ \w+$/.test(e.message);
  return e.message && !template ? `${e.fleetId}: ${e.message}` : t("{fleet} reported {phase}", { fleet: e.fleetId, phase: phaseWord(e.phase) });
}

/** timelineOf merges the changes of an environment and what the fleets reported into one list, newest first. */
export function timelineOf(revisions: ApiDeployment[], events: ApiFleetEvent[]): TimelineItem[] {
  const items: TimelineItem[] = [
    ...revisions.map((d): TimelineItem => ({
      id: `d-${d.id}`, at: d.startTime ?? "", kind: "change",
      text: d.kind === "revoke" ? t("Stopped serving ({status})", { status: statusWord(d.status) }) : said(d.kind, d.version, d.status),
    })),
    ...events.map((e): TimelineItem => ({
      id: `e-${num(e.id)}`, at: e.createTime, kind: "fleet", text: fleetSaid(e),
    })),
  ];
  const time = (i: TimelineItem) => (Date.parse(i.at) || 0);
  return items.sort((x, y) => time(y) - time(x)).slice(0, 12);
}
