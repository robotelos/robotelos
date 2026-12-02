// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ApiRollout } from "./types";

/** parseDuration reads a plan's waiting time ("10m", "1h30m", "45s") as milliseconds, or null where there is none. */
export function parseDuration(text: string): number | null {
  const match = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/.exec(text.trim());
  if (!text.trim() || !match) return null;
  const [, h, m, s] = match;
  return (Number(h ?? 0) * 3600 + Number(m ?? 0) * 60 + Number(s ?? 0)) * 1000;
}

export type Scheduled = {
  /** The instant the step starts, when it follows from the clock; null for steps done, running, or behind a person's decision. */
  startsAt: number | null;
  /** The step ends with a person's decision and not with the clock. */
  waitsForPerson: boolean;
};

/**
 * schedule says when each step of a canary starts. The running step ends at the due time the control plane reports;
 * each later step ends after its own waiting time. A step without a waiting time waits for a person, and nothing after
 * it can be dated.
 */
export function schedule(r: Pick<ApiRollout, "spec" | "status">): Scheduled[] {
  const steps = r.spec.strategy?.type === "canary" ? (r.spec.strategy.steps ?? []) : [];
  if (r.status.candidateVersion <= 0 || steps.length === 0) return [];
  const current = r.status.currentStep;
  let at = r.status.nextStepAt ? Date.parse(r.status.nextStepAt) : NaN;
  return steps.map((step, i) => {
    const waitsForPerson = !step.pause && i < steps.length - 1;
    let startsAt: number | null = null;
    if (i > current && Number.isFinite(at)) {
      startsAt = at;
      const wait = parseDuration(step.pause ?? "");
      at = wait === null ? NaN : at + wait;
    }
    return { startsAt, waitsForPerson };
  });
}
