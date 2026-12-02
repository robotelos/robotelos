// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { assess } from "./assess";
import type { BoardInput } from "./board";
import type { ApiRollout } from "./types";

// A screen reads again by itself only while something it shows is still changing. At rest it reads when it opens, when the
// person returns to it and when asked, so an open tab on a quiet system costs nothing.

/** inMotion says that a rollout is still changing: it is rolling out, waits for approval, is catching up or is impaired, or a step is counted down. */
function inMotion(rollout: ApiRollout | null, now: number): boolean {
  if (!rollout) return false;
  const a = assess(rollout);
  if (!a.deployed || a.revoked) return false;
  if (a.health !== "Healthy" || a.sync !== "Synced") return true;
  if (rollout.status.candidateVersion > 0 || rollout.status.pendingPromotion) return true;
  const next = rollout.status.nextStepAt ? Date.parse(rollout.status.nextStepAt) : NaN;
  return Number.isFinite(next) && next > now;
}

/** needsPollingRollout is true while the rollout shown on the rollout page has not settled. */
export function needsPollingRollout(rollout: ApiRollout | null, now: number): boolean {
  return inMotion(rollout, now);
}

/** needsPolling is true while any deployment on the board has not settled: everything but purely healthy or not deployed. */
export function needsPolling(input: BoardInput, now: number): boolean {
  return Object.values(input.rollouts).some((r) => inMotion(r, now));
}
