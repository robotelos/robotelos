// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { t } from "./i18n";
import { num, type ApiRollout } from "./types";

// Sync says whether the fleets run what is desired, health whether what runs works. They are two answers and are never
// merged: a release can be synced and degraded, or out of date and healthy. It is the reading Argo CD gives an application.

export type Sync = "Synced" | "OutOfSync" | "Unknown" | "NotDeployed";
export type Health = "Healthy" | "Progressing" | "Degraded" | "Missing" | "Unknown";

export type FleetState = {
  fleetId: string;
  generation: number;
  phase: string;
  digest: string;
  message: string;
  candidatePercent: number;
  /** The fleet runs the desired generation and digest. */
  releaseInSync: boolean;
  /** The fleet serves the share of the candidate that is wanted now. */
  splitInSync: boolean;
  /** Both. */
  inSync: boolean;
};

export type Assessment = {
  deployed: boolean;
  revoked: boolean;
  version: number;
  generation: number;
  digest: string;
  phase: string;
  sync: Sync;
  health: Health;
  /** A short sentence for a person: why the answer is what it is. */
  reason: string;
  fleets: FleetState[];
};

/** assess derives sync and health from a rollout. Null means nothing is deployed. */
export function assess(rollout: ApiRollout | null): Assessment {
  if (!rollout) {
    return {
      deployed: false, revoked: false, version: 0, generation: 0, digest: "", phase: "", sync: "NotDeployed", health: "Missing",
      reason: t("nothing is deployed to this environment"), fleets: [],
    };
  }
  const st = rollout.status;
  const desiredGeneration = num(rollout.generation);
  const revoked = st.state === "REVOKED";
  const wantedShare = st.candidateVersion > 0 ? (st.split?.percent ?? 0) : 0;

  const fleets: FleetState[] = (st.observations ?? []).map((o) => {
    const releaseInSync = num(o.generation) === desiredGeneration && o.digest === st.digest;
    const splitInSync = (o.candidatePercent ?? 0) === wantedShare;
    return {
      fleetId: o.fleetId, generation: num(o.generation), phase: o.phase, digest: o.digest, message: o.message,
      candidatePercent: o.candidatePercent ?? 0, releaseInSync, splitInSync, inSync: releaseInSync && splitInSync,
    };
  }).sort((a, b) => (a.fleetId < b.fleetId ? -1 : a.fleetId > b.fleetId ? 1 : 0));

  const behindRelease = fleets.filter((f) => !f.releaseInSync).length;
  const behindSplit = fleets.filter((f) => f.releaseInSync && !f.splitInSync).length;
  let sync: Sync;
  let reason = "";
  if (fleets.length === 0) {
    sync = "Unknown";
    reason = t("no fleet has reported yet");
  } else if (behindRelease > 0) {
    sync = "OutOfSync";
    reason = behindRelease === 1 ? t("1 fleet does not run the desired release yet") : t("{n} fleets do not run the desired release yet", { n: behindRelease });
  } else if (behindSplit > 0) {
    sync = "OutOfSync";
    reason = behindSplit === 1 ? t("1 fleet does not serve the wanted share of {p}% yet", { p: wantedShare }) : t("{n} fleets do not serve the wanted share of {p}% yet", { n: behindSplit, p: wantedShare });
  } else {
    sync = "Synced";
  }

  let health: Health;
  switch (true) {
    case revoked:
      health = "Missing";
      if (!reason) reason = t("the deployment was revoked");
      break;
    case st.phase === "Ready":
      health = "Healthy";
      break;
    case st.phase === "Degraded":
      health = "Degraded";
      if (st.message) reason = reason ? `${reason}. ${st.message}` : st.message;
      break;
    case ["Accepted", "Progressing", "Distributed", "Applied"].includes(st.phase):
      health = "Progressing";
      break;
    default:
      health = "Unknown";
  }
  return {
    deployed: true, revoked, version: st.currentVersion, generation: desiredGeneration, digest: st.digest, phase: st.phase,
    sync, health, reason, fleets,
  };
}

/** phaseWord is what a fleet reports about a release, in words; one it does not know is shown as it came. */
export function phaseWord(phase: string): string {
  switch (phase) {
    case "Ready": return t("Ready");
    case "Degraded": return t("Degraded");
    case "Progressing": return t("Progressing");
    case "Accepted": return t("Accepted");
    case "Distributed": return t("Distributed");
    case "Applied": return t("Applied");
    default: return phase;
  }
}

export type Tone = "ok" | "warn" | "bad" | "info" | "muted";

export function tone(value: string): Tone {
  switch (value) {
    case "Synced": case "Healthy": return "ok";
    case "OutOfSync": return "warn";
    case "Degraded": return "bad";
    case "Progressing": return "info";
    default: return "muted"; // Unknown, Missing, NotDeployed and anything new
  }
}

/** glyph is the icon beside a status, so that colour is never the only signal. */
export function glyph(value: string): string {
  switch (value) {
    case "Synced": case "Healthy": return "✔";
    case "OutOfSync": return "↻";
    case "Degraded": return "✖";
    case "Progressing": return "…";
    case "Missing": case "NotDeployed": return "–";
    default: return "?";
  }
}
