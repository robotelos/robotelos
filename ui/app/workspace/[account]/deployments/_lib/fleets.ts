// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { phaseWord, type FleetState } from "./assess";
import { t } from "./i18n";
import { ago } from "./rollout";
import type { ApiFleet } from "./types";

// What the control plane knows about the fleets of a project, in plain words. "Connected" is derived by the server from the
// last sign of life (less than 30 seconds old); nothing here recomputes it, so the screen and the API cannot disagree.

/** connected: heard from lately. silent: heard from once, not lately. never: no sign of life ever. */
export type Connection = "connected" | "silent" | "never";

export function connectionOf(fleet: ApiFleet): Connection {
  const o = fleet.observation;
  if (o?.connected) return "connected";
  return o?.lastSeenTime && !Number.isNaN(Date.parse(o.lastSeenTime)) ? "silent" : "never";
}

/** span says how long a time is, in words: "45 s", "2 min", "3 h", "2 d". */
export function span(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return t("{n} s", { n: s });
  if (s < 3600) return t("{n} min", { n: Math.floor(s / 60) });
  if (s < 86400) return t("{n} h", { n: Math.floor(s / 3600) });
  return t("{n} d", { n: Math.floor(s / 86400) });
}

/** statusLine is one sentence on the connection of a fleet: "connected, last heard 4 s ago". */
export function statusLine(fleet: ApiFleet, now: number): string {
  const last = fleet.observation?.lastSeenTime ?? "";
  switch (connectionOf(fleet)) {
    case "connected": return last ? t("connected, last heard {when}", { when: ago(last, now) }) : t("connected");
    case "silent": return t("no sign of life for {span}", { span: span(now - Date.parse(last)) });
    case "never": return t("never connected");
  }
}

/** phaseCounts is the releases a fleet reports, by phase, the ones that need a look first and Ready last. */
export function phaseCounts(fleet: ApiFleet): { phase: string; count: number }[] {
  const order = ["Degraded", "Accepted", "Progressing", "Distributed", "Applied", "Ready"];
  const rank = (p: string) => (order.includes(p) ? order.indexOf(p) : order.length);
  return Object.entries(fleet.observation?.releasesByPhase ?? {})
    .filter(([, count]) => count > 0)
    .map(([phase, count]) => ({ phase, count }))
    .sort((a, b) => rank(a.phase) - rank(b.phase) || (a.phase < b.phase ? -1 : 1));
}

/** releasesLine is "1 Degraded, 2 Ready", or that the fleet reports no release of this project. */
export function releasesLine(fleet: ApiFleet): string {
  const counts = phaseCounts(fleet);
  return counts.length === 0 ? t("no release reported") : counts.map((c) => `${c.count} ${phaseWord(c.phase)}`).join(", ");
}

/** poolsLine is "1 of 2 pools ready", or that the fleet reports no pool. */
export function poolsLine(fleet: ApiFleet): string {
  const o = fleet.observation;
  const pools = o?.pools ?? 0;
  if (pools === 0) return t("no pool reported");
  return pools === 1 ? t("{ready} of 1 pool ready", { ready: o?.poolsReady ?? 0 }) : t("{ready} of {pools} pools ready", { ready: o?.poolsReady ?? 0, pools });
}

export type FleetSummary = { total: number; connected: number; text: string };

/** summaryOf is "2 of 2 fleets connected". */
export function summaryOf(fleets: ApiFleet[]): FleetSummary {
  const total = fleets.length;
  const connected = fleets.filter((f) => connectionOf(f) === "connected").length;
  const text = total === 0 ? t("No fleet is granted to this project") : total === 1 ? t("{n} of 1 fleet connected", { n: connected }) : t("{n} of {total} fleets connected", { n: connected, total });
  return { total, connected, text };
}

/** fleetName is the name of a fleet by the id that a rollout's observation carries; an id that is not known is shown as it is. */
export function fleetName(fleets: ApiFleet[] | null | undefined, id: string): string {
  return fleets?.find((f) => f.id === id || f.name === id)?.name ?? id;
}

/** fleetLabel is the name of a fleet, with a mark when it is not connected. A fleet that is not in the list has no mark. */
export function fleetLabel(fleets: ApiFleet[] | null | undefined, id: string): string {
  const fleet = fleets?.find((f) => f.id === id || f.name === id);
  if (!fleet) return id;
  switch (connectionOf(fleet)) {
    case "silent": return t("{name} (not connected)", { name: fleet.name });
    case "never": return t("{name} (never connected)", { name: fleet.name });
    default: return fleet.name;
  }
}

/**
 * waitingNote says which fleets a deployment still waits for, by name, and that one of them is not connected: "waiting for
 * fleet prod, which is not connected". Empty when every fleet that reported is in step.
 */
export function waitingNote(states: Pick<FleetState, "fleetId" | "inSync">[], fleets: ApiFleet[] | null | undefined): string {
  const waiting = states.filter((s) => !s.inSync).map((s) => s.fleetId);
  if (waiting.length === 0) return "";
  if (waiting.length > 1) return t("waiting for fleets {names}", { names: waiting.map((id) => fleetLabel(fleets, id)).join(", ") });
  const id = waiting[0];
  const fleet = fleets?.find((f) => f.id === id || f.name === id);
  const name = fleetName(fleets, id);
  switch (fleet ? connectionOf(fleet) : "connected") {
    case "silent": return t("waiting for fleet {name}, which is not connected", { name });
    case "never": return t("waiting for fleet {name}, which never connected", { name });
    default: return t("waiting for fleet {name}", { name });
  }
}

/** notConnectedLines explains each of the fleets that are not connected, for the sentences of a rollout that does not move. */
export function notConnectedLines(ids: string[], fleets: ApiFleet[] | null | undefined, now: number): string[] {
  const out: string[] = [];
  for (const id of ids) {
    const fleet = fleets?.find((f) => f.id === id || f.name === id);
    if (fleet && connectionOf(fleet) !== "connected") out.push(t("Fleet {name} is not connected: {status}.", { name: fleet.name, status: statusLine(fleet, now) }));
  }
  return out;
}
