// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { assess } from "./assess";
import { fleetLabel, notConnectedLines } from "./fleets";
import { t } from "./i18n";
import { num } from "./types";
import type { ApiFleet, ApiRollout } from "./types";

export type StepState = "done" | "current" | "next";

export type Plan = {
  kind: "none" | "canary" | "blueGreen";
  steps: { percent: number; pause: string; match: string; state: StepState }[];
  match: string;
  autoPromote: boolean;
  paused: boolean;
};

/** planOf says how a candidate reaches traffic: the steps of a canary as done, current and next, or a blue/green. */
export function planOf(r: ApiRollout): Plan {
  const strategy = r.spec.strategy ?? null;
  const paused = r.status.paused || r.spec.paused;
  if (r.status.candidateVersion <= 0 || !strategy) {
    return { kind: "none", steps: [], match: "", autoPromote: false, paused };
  }
  if (strategy.type === "blueGreen") {
    return { kind: "blueGreen", steps: [], match: strategy.match ?? "", autoPromote: !!strategy.autoPromote, paused };
  }
  if (strategy.type === "canary") {
    const current = r.status.currentStep;
    return {
      kind: "canary", match: "", autoPromote: false, paused,
      steps: (strategy.steps ?? []).map((s, i) => ({
        percent: s.percent, pause: s.pause ?? "", match: s.match ?? "", state: i < current ? "done" : i === current ? "current" : "next",
      })),
    };
  }
  return { kind: "none", steps: [], match: "", autoPromote: false, paused };
}

export type Traffic = {
  stableVersion: number;
  candidateVersion: number;
  candidatePercent: number;
  stablePercent: number;
  /** The selector the share applies within; empty means every conversation. */
  match: string;
};

/** trafficOf is the stable version against the candidate, as wanted now. */
export function trafficOf(r: ApiRollout): Traffic {
  const hasCandidate = r.status.candidateVersion > 0;
  const percent = hasCandidate ? (r.status.split?.percent ?? 0) : 0;
  return {
    stableVersion: r.status.currentVersion, candidateVersion: r.status.candidateVersion,
    candidatePercent: percent, stablePercent: 100 - percent, match: hasCandidate ? (r.status.split?.match ?? "") : "",
  };
}

/** countdown says how long until an instant, in words. */
export function countdown(iso: string, now: number): string {
  const at = Date.parse(iso);
  if (Number.isNaN(at)) return "";
  const s = Math.round((at - now) / 1000);
  if (s <= 0) return t("now");
  if (s < 60) return t("in {n} s", { n: s });
  if (s < 3600) return t("in {n} min", { n: Math.round(s / 60) });
  const h = Math.floor(s / 3600);
  const m = Math.round((s % 3600) / 60);
  return m === 0 ? t("in {h} h", { h }) : t("in {h} h {m} min", { h, m });
}

/** ago says how old a reading is, so that a stale screen is never mistaken for a live one. */
export function ago(iso: string, now: number): string {
  const at = Date.parse(iso);
  if (!iso || Number.isNaN(at)) return t("never");
  const s = Math.max(0, Math.round((now - at) / 1000));
  if (s < 5) return t("just now");
  if (s < 60) return t("{n} s ago", { n: s });
  if (s < 3600) return t("{n} min ago", { n: Math.floor(s / 60) });
  return t("{n} h ago", { n: Math.floor(s / 3600) });
}

/** waitingFor explains why the rollout is not moving, in sentences. Empty when nothing waits. */
export function waitingFor(r: ApiRollout, now: number, fleets?: ApiFleet[] | null): string[] {
  const out: string[] = [];
  const plan = planOf(r);
  const traffic = trafficOf(r);
  const a = assess(r);
  if (plan.paused && plan.kind !== "none") out.push(t("Paused: the plan does not move until it is resumed."));
  if (r.status.pendingPromotion) out.push(t("Waiting for approval of promotion {id}: it changes nothing until it is approved.", { id: r.status.pendingPromotion }));
  if (a.health === "Degraded") out.push(t("Held by health: the release is Degraded{message}. A degraded release does not advance.", { message: r.status.message ? ` (${r.status.message})` : "" }));
  if (plan.kind !== "none") {
    const unconfirmed = a.fleets.filter((f) => !f.inSync).map((f) => f.fleetId);
    if (unconfirmed.length > 0) {
      // By name, with a mark on a fleet that is not connected, and a sentence for each of them: a fleet that is gone cannot confirm.
      const ids = unconfirmed.map((id) => fleetLabel(fleets, id)).join(", ");
      out.push(unconfirmed.length === 1 ? t("Waiting for fleet {ids} to confirm {p}%.", { ids, p: traffic.candidatePercent }) : t("Waiting for fleets {ids} to confirm {p}%.", { ids, p: traffic.candidatePercent }));
      out.push(...notConnectedLines(unconfirmed, fleets, now));
    }
  }
  if (plan.kind === "canary" && !plan.paused) {
    if (r.status.nextStepAt) {
      const when = countdown(r.status.nextStepAt, now);
      out.push(r.status.nextStepAt && Date.parse(r.status.nextStepAt) - now < 500 ? t("The next step is due now.") : t("Next step {when}.", { when }));
    } else {
      out.push(t("This step has no waiting time: it waits for a person to advance it."));
    }
  }
  if (plan.kind === "blueGreen" && !plan.paused) {
    out.push(plan.autoPromote
      ? t("Serving test traffic only. It becomes the stable release by itself once it is ready.")
      : t("Serving test traffic only. It becomes the stable release when a person promotes it."));
  }
  return out;
}

export type Serving = { text: string; ok: boolean };

/** servingOf says in a sentence what a fleet serves and whether that is what is wanted. */
export function servingOf(
  f: { releaseInSync: boolean; generation: number; candidatePercent: number },
  r: ApiRollout,
): Serving {
  const tf = trafficOf(r);
  if (!f.releaseInSync) {
    return { text: t("Still on an earlier release (change {g} of {total})", { g: f.generation, total: num(r.generation) }), ok: false };
  }
  if (tf.candidateVersion > 0) {
    const wanted = tf.candidatePercent;
    if (f.candidatePercent !== wanted) return { text: t("v{c} for {p}%, should be {w}%", { c: tf.candidateVersion, p: f.candidatePercent, w: wanted }), ok: false };
    return { text: wanted >= 100 ? t("v{c} for everyone it matches", { c: tf.candidateVersion }) : t("v{c} for {w}%, v{s} for the rest", { c: tf.candidateVersion, w: wanted, s: tf.stableVersion }), ok: true };
  }
  if (f.candidatePercent > 0) return { text: t("Still serving a candidate for {p}%", { p: f.candidatePercent }), ok: false };
  return { text: t("v{s} for everyone", { s: tf.stableVersion }), ok: true };
}
