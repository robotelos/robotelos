// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "vitest";
import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { countdown, ago } from "./rollout";
import { headlineOf } from "./headline";
import { buildBoard } from "./board";
import { actionsFor } from "./actions";
import { dictionary, setLocale, t } from "./i18n";
import type { ApiRollout } from "./types";

// Languages: every text a screen can say has a German entry, the entries keep the placeholders of the English text, and
// the German reading of the logic is German all the way through.

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = path.join(dir, n);
    if (statSync(p).isDirectory()) return sources(p);
    return /\.tsx?$/.test(n) && !/(^|\/)(de|i18n)\.ts$|\.test\.ts$/.test(p) ? [p] : [];
  });
}
const files = sources(root).map((f) => readFileSync(f, "utf8"));
const used = new Set<string>();
for (const src of files) {
  for (const m of src.matchAll(/(?<![\w.])t\(\s*(["'`])((?:\\.|(?!\1).)*)\1/g)) used.add(m[2]);
  for (const m of src.matchAll(/\btext="([^"]+)"/g)) used.add(m[1]); // <Say text="…">
  for (const m of src.matchAll(/\b(?:label|hint): "([^"]+)"/g)) used.add(m[1]); // the filters of the board
}
const de = dictionary("de");
const holes = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join(",");

test("every text of the screens has a German entry", () => {
  expect(used.size, "the texts were found in the sources").toBeGreaterThan(250);
  const missing = [...used].filter((k) => !(k in de));
  expect(missing).toEqual([]);
});

test("no German entry is left over from a text that no longer exists", () => {
  const all = files.join("\n");
  const stale = Object.keys(de).filter((k) => !all.includes(k));
  expect(stale).toEqual([]);
});

test("each German entry keeps the placeholders of its English text", () => {
  const wrong = Object.entries(de).filter(([k, v]) => holes(k) !== holes(v)).map(([k]) => k);
  expect(wrong).toEqual([]);
});

test("a German entry that is the English text is a decision and not an oversight", () => {
  const same = Object.entries(de).filter(([k, v]) => k === v).map(([k]) => k).sort();
  expect(same).toEqual(["Agent", "Agents", "Deployments", "Filter", "Fleet", "Fleets", "Rollout", "Status", "in {h} h", "in {h} h {m} min", "in {n} min", "in {n} s", "{label}?", "{name} in {env}", "{n} s", "{n} min", "{n} h", "{n} d", "Releases", "Pools", "prod", "nonprod"].sort());
});

const D1 = "sha256:" + "a".repeat(64);
function rollout(over: Partial<ApiRollout["status"]> = {}, spec: Partial<ApiRollout["spec"]> = {}): ApiRollout {
  return {
    agentId: "a", environment: "dev", generation: "3", spec: { version: 2, paused: false, ...spec },
    status: {
      state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "",
      observations: [{ fleetId: "us", generation: "3", phase: "Ready", digest: D1, message: "", candidatePercent: 0, candidateDigest: "" }],
      pendingPromotion: "", candidateVersion: 0, currentStep: 0, paused: false, split: null, nextStepAt: null, ...over,
    },
  };
}

test("the logic speaks German when the language is German, and English again after", () => {
  const NOW = Date.parse("2026-11-19T12:00:00Z");
  setLocale("de");
  try {
    expect(headlineOf(rollout(), NOW).title).toBe("v2 läuft überall");
    expect(headlineOf(rollout({ phase: "Degraded", message: "no replica is ready" }), NOW).title).toBe("Braucht Aufmerksamkeit: v2 schlägt fehl");
    expect(countdown(new Date(NOW + 7 * 60_000).toISOString(), NOW)).toBe("in 7 min");
    expect(ago(new Date(NOW - 90_000).toISOString(), NOW)).toBe("vor 1 min");
    const board = buildBoard({ environments: [{ name: "dev", label: "Dev", enabled: true }], agents: [{ id: "a", name: "support" }], latestVersion: { a: 2 }, rollouts: { "a/dev": rollout({ phase: "Degraded", message: "x" }) } });
    expect(board.rows[0].verdict.text).toBe("Fehler in dev: x");
    const stop = actionsFor(rollout({ candidateVersion: 3, split: { percent: 25, match: "" } }, { version: 3, strategy: { type: "canary", match: "", autoPromote: false, steps: [{ percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }] } }), { name: "dev", type: "sandbox" }, null, { accountId: "x" }).find((a) => a.id === "abort")!;
    expect(stop.label).toBe("Stoppen und v2 behalten");
    expect(stop.effect).toContain("Bereits begonnene Konversationen behalten ihr Release");
    expect(t("A text nobody translated")).toBe("A text nobody translated");
  } finally {
    setLocale("en");
  }
  expect(headlineOf(rollout(), NOW).title).toBe("v2 runs everywhere");
});
