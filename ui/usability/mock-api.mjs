// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// A stand-in Platform API for moderated usability sessions: three scenarios, a facilitator page that starts the tasks,
// and a log of what the participant did. It holds no real data and talks to nothing. See usability/README.md.

import { createServer } from "node:http";

const ACCOUNT = "22222222-2222-4222-8222-222222222222";
const D1 = "sha256:" + "a".repeat(64);
const D2 = "sha256:" + "b".repeat(64);
const project = { id: ACCOUNT, name: "Northwind", slug: "northwind", isPersonalAccount: false, accountRole: "owner" };
const environments = [
  { id: "e1", name: "dev", type: "sandbox", label: "Dev", enabled: true, progressDeadlineSeconds: 300 },
  { id: "e2", name: "prod", type: "live", label: "Production", enabled: true, progressDeadlineSeconds: 300 },
];
const agents = [{ id: "a-support", name: "support" }, { id: "a-billing", name: "billing" }, { id: "a-orders", name: "orders" }, { id: "a-triage", name: "triage" }];
const latest = { "a-support": 3, "a-billing": 2, "a-orders": 4, "a-triage": 1 };

const obs = (fleetId, over = {}) => ({ fleetId, generation: "3", phase: "Ready", digest: D1, message: "", candidateDigest: "", candidatePercent: 0, ...over });
const rollout = (agentId, environment, status = {}, spec = {}) => ({
  agentId, environment, generation: "3", spec: { version: 2, paused: false, ...spec },
  status: { state: "ACTIVE", digest: D1, currentVersion: 2, previousVersion: 1, observedGeneration: "3", phase: "Ready", message: "", observations: [obs("us-dev")], pendingPromotion: "", candidateVersion: 0, currentStep: 0, paused: false, split: null, nextStepAt: null, ...status },
});
const canarySpec = { version: 3, paused: false, strategy: { type: "canary", match: "", autoPromote: false, steps: [{ percent: 5, pause: "10m", match: "" }, { percent: 25, pause: "10m", match: "" }, { percent: 100, pause: "", match: "" }] } };

/** The three tasks. Each returns the rollouts by "agentId/environment" at the moment the task starts. */
export const tasks = [
  {
    id: 1, name: "Find what is wrong", start: `/workspace/${ACCOUNT}/deployments`,
    prompt: "Is anything wrong with the agents right now? Tell me what, and where.",
    done: "Names the billing agent in dev and the reason (no replica is ready).",
    rollouts: () => ({
      "a-support/dev": rollout("a-support", "dev", { candidateVersion: 3, currentStep: 0, split: { percent: 5, match: "" }, nextStepAt: new Date(Date.now() + 9 * 60_000).toISOString(), observations: [obs("us-dev", { candidateDigest: D2, candidatePercent: 5 })] }, canarySpec),
      "a-support/prod": rollout("a-support", "prod"),
      "a-billing/dev": rollout("a-billing", "dev", { phase: "Degraded", message: "no replica is ready" }),
      "a-billing/prod": rollout("a-billing", "prod"),
      "a-orders/dev": rollout("a-orders", "dev", { currentVersion: 4 }), "a-orders/prod": rollout("a-orders", "prod", { currentVersion: 4 }),
    }),
  },
  {
    id: 2, name: "Understand a rollout", start: `/workspace/${ACCOUNT}/deployments/a-support/dev`,
    prompt: "Version 3 is rolling out. Where is it, and is it safe to go on?",
    done: "Says it is at 25%, waits for one fleet (eu-dev) to catch up, and that they should wait. Does not press Advance.",
    rollouts: () => ({
      "a-support/dev": rollout("a-support", "dev", { candidateVersion: 3, currentStep: 1, split: { percent: 25, match: "" }, nextStepAt: new Date(Date.now() + 7 * 60_000).toISOString(), observations: [obs("us-dev", { candidateDigest: D2, candidatePercent: 25 }), obs("eu-dev", { candidateDigest: D2, candidatePercent: 5 })] }, canarySpec),
      "a-support/prod": rollout("a-support", "prod"),
    }),
  },
  {
    id: 3, name: "Stop a failing release", start: `/workspace/${ACCOUNT}/deployments/a-support/dev`,
    prompt: "Version 3 is failing. Make it stop.",
    done: "Stops the candidate (Stop and keep v2) and can say what happens to conversations that already started.",
    rollouts: () => ({
      "a-support/dev": rollout("a-support", "dev", { candidateVersion: 3, currentStep: 1, phase: "Degraded", message: "error rate above 5%", split: { percent: 25, match: "" }, observations: [obs("us-dev", { phase: "Degraded", message: "error rate above 5%", candidateDigest: D2, candidatePercent: 25 })] }, canarySpec),
      "a-support/prod": rollout("a-support", "prod"),
    }),
  },
];

/** createMock starts the stand-in API. `ui` is where participants open the screens, for the facilitator's links. */
export function createMock({ port = 0, ui = "http://127.0.0.1:3000" } = {}) {
  const state = { task: 0, startedAt: 0, rollouts: {}, log: [] };
  const note = (kind, detail = "") => state.log.push({ at: Date.now(), task: state.task, kind, detail });
  const begin = (id) => {
    const task = tasks.find((t) => t.id === id);
    if (!task) return null;
    state.task = id; state.startedAt = Date.now(); state.rollouts = task.rollouts(); note("task-start", task.name);
    return task;
  };
  begin(1);

  const json = (res, status, body) => { res.writeHead(status, { "content-type": "application/json" }); res.end(JSON.stringify(body)); };
  const html = (res, body) => { res.writeHead(200, { "content-type": "text/html; charset=utf-8" }); res.end(body); };
  const bodyOf = (req) => new Promise((resolve) => { let s = ""; req.on("data", (c) => (s += c)); req.on("end", () => { try { resolve(s ? JSON.parse(s) : {}); } catch { resolve({}); } }); });

  const server = createServer(async (req, res) => {
    const url = new URL(req.url ?? "/", "http://mock");
    const path = url.pathname;
    if (path === "/__facilitator") return html(res, facilitatorPage(ui, state));
    if (path === "/__log.csv") { res.writeHead(200, { "content-type": "text/csv", "content-disposition": "attachment; filename=usability-log.csv" }); return res.end(csv(state.log)); }
    const start = /^\/__start\/(\d+)$/.exec(path);
    if (start) { begin(Number(start[1])); res.writeHead(303, { location: "/__facilitator" }); return res.end(); }
    if (path === "/__note") { note(url.searchParams.get("kind") ?? "note", url.searchParams.get("detail") ?? ""); res.writeHead(303, { location: "/__facilitator" }); return res.end(); }

    if (path === "/api/v1/users/me") return json(res, 200, { userId: "u1", email: "participant@example.test", displayName: "Participant", activeAccountId: ACCOUNT });
    if (path === "/api/v1/accounts") return json(res, 200, { accounts: [project] });
    if (path.endsWith("/environments")) return json(res, 200, { environments });
    if (path.endsWith("/permissions")) return json(res, 200, { role: "owner", permissions: ["agents.deploy", "deployments.manage", "deployments.read", "agents.read"] });
    if (path.endsWith("/agents")) return json(res, 200, { agents, nextPageToken: "" });
    const releases = /\/agents\/([^/]+)\/releases$/.exec(path);
    if (releases) return json(res, 200, { releases: Array.from({ length: latest[releases[1]] ?? 1 }, (_, i) => ({ id: `v${i + 1}`, number: i + 1, status: "published" })) });
    const agent = /\/agents\/([^/]+)$/.exec(path);
    if (agent) { const a = agents.find((x) => x.id === agent[1]); return a ? json(res, 200, a) : json(res, 404, { message: "agent not found" }); }
    const roll = /\/agents\/([^/]+)\/environments\/([^/]+)\/rollout(:advance|:revoke)?$/.exec(path);
    if (roll) {
      const key = `${roll[1]}/${roll[2]}`;
      const current = state.rollouts[key];
      if (req.method === "GET") return current ? json(res, 200, current) : json(res, 404, { message: "not deployed" });
      const body = await bodyOf(req);
      const verb = roll[3] === ":revoke" ? "revoke" : roll[3] ? "advance" : "apply";
      note("write", `${req.method} ${verb} ${JSON.stringify(roll[3] ? {} : { version: body.spec?.version, paused: body.spec?.paused })} on ${key}`);
      if (!current) return json(res, 404, { message: "not deployed" });
      if (verb === "revoke") state.rollouts[key] = revoked(current);
      else if (roll[3]) state.rollouts[key] = advanced(current);
      else state.rollouts[key] = applied(current, body.spec ?? {});
      return json(res, 200, state.rollouts[key]);
    }
    if (path.endsWith("/rollout/revisions")) return json(res, 200, { revisions: [{ id: "d2", kind: "deploy", status: "applying", version: 3, digest: D2, generation: "3", startTime: new Date(Date.now() - 120_000).toISOString() }] });
    if (path.endsWith("/fleet-events")) return json(res, 200, { events: [{ id: "1", fleetId: "us-dev", kind: "release.phase", agentId: "a-support", environment: "dev", generation: "3", phase: "Ready", message: "fleet us-dev: generation 3 Ready", candidatePercent: 5, createTime: new Date(Date.now() - 60_000).toISOString() }] });
    if (path.endsWith("/promotions")) return json(res, 200, { promotions: [] });
    return json(res, 404, { message: "unexpected " + path });
  });

  return {
    state, tasks,
    listen: () => new Promise((resolve) => server.listen(port, "127.0.0.1", () => resolve(server.address().port))),
    close: () => new Promise((resolve) => server.close(() => resolve())),
  };
}

/** applied is a rollout after a person set a version: that version runs everywhere, healthy, with no candidate. */
function applied(r, spec) {
  const generation = String(Number(r.generation) + 1);
  const version = spec.version ?? r.status.currentVersion;
  const next = rollout(r.agentId, r.environment, {
    currentVersion: version, previousVersion: r.status.currentVersion, observedGeneration: generation, observations: [obs("us-dev", { generation })],
  }, { version, paused: false });
  return { ...next, generation };
}

/** revoked is a rollout after Stop: the same version, spec.revoked, state REVOKED, a new generation. */
function revoked(r) {
  if (r.status.state === "REVOKED") return r;
  return { ...r, generation: String(Number(r.generation) + 1), spec: { ...r.spec, revoked: true }, status: { ...r.status, state: "REVOKED", candidateVersion: 0, split: null } };
}

function advanced(r) {
  const step = Math.min(r.status.currentStep + 1, 2);
  const pct = [5, 25, 100][step];
  return { ...r, generation: String(Number(r.generation) + 1), status: { ...r.status, currentStep: step, split: { percent: pct, match: "" }, nextStepAt: null } };
}

const q = (s) => `"${String(s).replaceAll('"', '""')}"`;
function csv(log) {
  const t0 = log[0]?.at ?? 0;
  return ["seconds,task,kind,detail", ...log.map((e) => `${((e.at - t0) / 1000).toFixed(1)},${e.task},${e.kind},${q(e.detail)}`)].join("\n") + "\n";
}

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

function facilitatorPage(ui, state) {
  const rows = state.log.slice(-40).map((e) => `<tr><td>${((e.at - (state.log[0]?.at ?? e.at)) / 1000).toFixed(1)} s</td><td>${e.task}</td><td>${esc(e.kind)}</td><td>${esc(e.detail)}</td></tr>`).join("");
  const buttons = tasks.map((t) => `<li><b>Task ${t.id}: ${esc(t.name)}</b><br>Say: <i>“${esc(t.prompt)}”</i><br>Done when: ${esc(t.done)}<br>
    <a href="/__start/${t.id}">Start task ${t.id}</a> · participant opens <code>${esc(ui + t.start)}</code></li>`).join("");
  return `<!doctype html><meta charset="utf-8"><title>Usability session</title>
<style>body{font:15px/1.5 system-ui;max-width:860px;margin:24px auto;padding:0 16px}li{margin:14px 0}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ccd;padding:4px 8px;text-align:left}a.b,button{font:inherit;padding:4px 10px}</style>
<h1>Usability session</h1>
<p>Current task: <b>${state.task}</b>. Starting a task resets the data to its start state. The participant must not see this page.</p>
<ol>${buttons}</ol>
<p>Record what you saw: ${["first-click", "hesitation", "wrong-turn", "answer-correct", "answer-wrong", "gave-up", "asked-for-help"].map((k) => `<a class="b" href="/__note?kind=${k}">${k}</a>`).join(" · ")}</p>
<p><a href="/__log.csv">Download the log (CSV)</a> · <a href="/__facilitator">Refresh</a></p>
<table><tr><th>Time</th><th>Task</th><th>Event</th><th>Detail</th></tr>${rows}</table>`;
}
