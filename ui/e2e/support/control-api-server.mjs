// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// A stand-in Control API for the pages that load their data on the server (the agents list). The browser cannot stub
// those calls with page.route: the Next.js server makes them. The server answers only a request that carries the cookie
// `robotelos_stub` (the browser forwards its cookies, and the specs of this project set it); any other request is refused
// like an unreachable API, which is what the other projects see without a stack. The cookie's value names the spec: the writes
// it makes are kept under that name and read back at GET /__calls/<name>, so parallel specs share nothing. The data is fixed.

import { createServer } from "node:http";

const port = Number(process.env.ROBOTELOS_E2E_STUB_PORT ?? 8293);

export const ACCOUNT = "22222222-2222-4222-8222-222222222222";
const PERSONAL = "11111111-1111-4111-8111-111111111111";
const ME = { userId: "u-alex", email: "alex@example.test", displayName: "Alex Example", activeAccountId: ACCOUNT };
const ACCOUNTS = [
  { id: PERSONAL, name: "Alex Example", slug: "", isPersonalAccount: true, accountRole: "owner" },
  { id: ACCOUNT, name: "Northwind", slug: "northwind", isPersonalAccount: false, accountRole: "owner", permissions: ["invites.manage", "usage.read"] },
];

// 25 agents: with a page size of 10 that is three pages. Odd numbers are team agents, even ones personal; every third is "testing".
const AGENTS = Array.from({ length: 25 }, (_, i) => {
  const n = String(i + 1).padStart(2, "0");
  return {
    id: `agent-${n}`,
    name: `agent-${n}`,
    description: `Agent number ${n}`,
    category: (i + 1) % 3 === 0 ? "testing" : "support",
    scope: (i + 1) % 2 === 0 ? "personal" : "team",
    ownerUserId: "u-alex",
    version: 1,
    currentReleaseId: `v-${n}`,
    updateTime: "2026-01-01T00:00:00Z",
  };
});

// Every agent has one release: the list names the latest release of each of its rows.
function listReleases(agentId) {
  const agent = AGENTS.find((a) => a.id === agentId);
  if (!agent) return null;
  return { releases: [{ id: agent.currentReleaseId, agentId, number: 1, status: "published" }], nextPageToken: "", totalSize: 1 };
}

function listAgents(url) {
  const q = url.searchParams;
  const query = (q.get("query") ?? "").toLowerCase();
  const scope = q.get("scope");
  const category = (q.get("category") ?? "").toLowerCase();
  const matches = AGENTS.filter(
    (a) => (!query || a.name.includes(query)) && (!scope || a.scope === scope) && (!category || a.category.includes(category)),
  );
  // As the Platform API pages (AIP-158): a size, and a token that leads to the next page. Here the token is the offset.
  const pageSize = Number(q.get("pageSize") ?? 50) || 50;
  const offset = Number(q.get("pageToken") ?? 0) || 0;
  const next = offset + pageSize;
  return { agents: matches.slice(offset, next), nextPageToken: next < matches.length ? String(next) : "", totalSize: matches.length };
}

const calls = new Map();

// The allowance of the workspace as the platform administrator sees it, one per spec. It follows the service: the first call names
// version 0, a later one the version it read and a moved version is refused, and a suspension needs a reason.
const allowances = new Map();
function allowanceWrite(name, path, body) {
  const cur = allowances.get(name);
  if (path.endsWith("/usage-allowance")) {
    const based = Number(body.basedOnVersion ?? 0);
    if ((cur?.version ? Number(cur.version) : 0) !== based) return { status: 409, body: { code: 10, message: `the allowance is at version ${cur?.version ?? 0}, not ${based}; read it again` } };
    const next = { accountId: ACCOUNT, credits: String(body.credits ?? "0"), version: String(based + 1), suspended: false };
    allowances.set(name, next);
    return { status: 200, body: next };
  }
  if (path.endsWith("/usage-allowance/suspension")) {
    if (!cur) return { status: 404, body: { code: 5, message: "no allowance is set" } };
    if (body.suspended && !body.reason) return { status: 400, body: { code: 3, message: "a reason is required to suspend" } };
    const next = { ...cur, suspended: Boolean(body.suspended), suspendedReason: body.suspended ? body.reason : "" };
    allowances.set(name, next);
    return { status: 200, body: next };
  }
  return null;
}

// The plan catalog of the platform administrator, one per spec (the cookie's name). It follows the service: version 1 is a
// draft, publishing archives the version before it, and a new version copies the latest one and is refused while a draft is open.
const catalogs = new Map();
const catalogOf = (name) => {
  if (!catalogs.has(name)) catalogs.set(name, [{ key: "starter", name: "Starter", currency: "EUR", version: 1, status: "active", baseFee: "0", includedCredits: "5000", creditPrice: "" }]);
  return catalogs.get(name);
};
function planWrite(name, method, path, body) {
  const plans = catalogOf(name);
  const refuse = (code, message) => ({ status: code === 9 ? 400 : code === 3 ? 400 : 404, body: { code, message } });
  if (path === "/api/v1/admin/plans" && method === "POST") {
    const p = body.plan ?? {};
    if (plans.some((x) => x.key === p.key)) return { status: 409, body: { code: 10, message: `a plan ${p.key} exists` } };
    const created = { ...p, version: 1, status: "draft" };
    plans.push(created);
    return { status: 200, body: created };
  }
  const m = /^\/api\/v1\/admin\/plans\/([^/]+)(?:\/(publish|archive|versions))?$/.exec(path);
  if (!m) return null;
  const key = decodeURIComponent(m[1]);
  const versions = plans.filter((x) => x.key === key).sort((a, b) => b.version - a.version);
  if (versions.length === 0) return refuse(5, "no such plan");
  if (m[2] === "versions") {
    if (versions[0].status === "draft") return { status: 400, body: { code: 9, message: "the latest version is still a draft" } };
    const next = { ...versions[0], version: versions[0].version + 1, status: "draft" };
    plans.push(next);
    return { status: 200, body: next };
  }
  const target = versions.find((x) => x.version === body.version);
  if (!target) return refuse(5, "no such version");
  if (m[2] === "publish") {
    if (target.status !== "draft") return { status: 400, body: { code: 9, message: "only a draft can be published" } };
    target.status = "active";
    for (const o of versions) if (o.version < target.version && o.status === "active") o.status = "archived";
    return { status: 200, body: target };
  }
  if (m[2] === "archive") {
    target.status = "archived";
    return { status: 200, body: target };
  }
  return null;
}

const server = createServer((request, response) => {
  const send = (status, body) => {
    response.writeHead(status, { "content-type": "application/json" });
    response.end(JSON.stringify(body));
  };
  const url = new URL(request.url ?? "/", "http://stub");
  const recorded = /^\/__calls\/([^/]+)$/.exec(url.pathname);
  if (recorded) return send(200, calls.get(decodeURIComponent(recorded[1])) ?? []);
  const name = /(?:^|;\s*)robotelos_stub=([^;]+)/.exec(request.headers.cookie ?? "")?.[1];
  if (!name) return send(502, { code: 14, message: "the stand-in API serves only the specs that ask for it" });
  if (request.method !== "GET") {
    calls.set(name, [...(calls.get(name) ?? []), `${request.method} ${url.pathname}`]);
    const chunks = [];
    request.on("data", (chunk) => chunks.push(chunk));
    request.on("end", () => {
      const raw = Buffer.concat(chunks).toString("utf8");
      // A form post (the logout of a page that signed the person out) is not JSON; it must not stop this server.
      let body = {};
      try {
        body = raw ? JSON.parse(raw) : {};
      } catch {
        return send(400, { code: 3, message: "the body is not JSON" });
      }
      const allowanceAnswer = url.pathname.startsWith(`/api/v1/admin/accounts/${ACCOUNT}/usage-allowance`) ? allowanceWrite(name, url.pathname, body) : null;
      if (allowanceAnswer) return send(allowanceAnswer.status, allowanceAnswer.body);
      const planAnswer = url.pathname.startsWith("/api/v1/admin/plans") ? planWrite(name, request.method, url.pathname, body) : null;
      if (planAnswer) return send(planAnswer.status, planAnswer.body);
      if (url.pathname === `/api/v1/accounts/${ACCOUNT}/prompts`) return send(200, { prompt: { id: "p-new", versionId: "pv-new" } });
      if (url.pathname === "/api/v1/users/me/personal-account" && request.method === "PATCH") {
        const personal = ACCOUNTS.find((account) => account.isPersonalAccount);
        if (!personal) return send(404, { code: 5, message: "personal account not found" });
        if (body.name !== undefined) personal.name = body.name;
        if (body.pictureUrl !== undefined) personal.pictureUrl = body.pictureUrl;
        return send(200, personal);
      }
      return send(404, { code: 5, message: `unexpected ${url.pathname}` });
    });
    return;
  }
  if (url.pathname === "/api/v1/users/me") return send(200, ME);
  if (url.pathname === "/api/v1/admin/status") return send(200, { isPlatformAdmin: true });
  if (url.pathname === `/api/v1/admin/accounts/${ACCOUNT}`) return send(200, { account: { id: ACCOUNT, name: "Northwind", slug: "northwind", primaryOwnerUserId: "u-alex", ownerEmail: "alex@example.test", members: 1 }, members: [] });
  if (url.pathname === `/api/v1/admin/accounts/${ACCOUNT}/usage-allowance`) return allowances.has(name) ? send(200, allowances.get(name)) : send(404, { code: 5, message: "no allowance is set" });
  if (url.pathname === "/api/v1/admin/plans") return send(200, { plans: catalogOf(name) });
  if (url.pathname === "/api/v1/accounts") return send(200, { accounts: ACCOUNTS });
  // What the workspace has used of its allowance: 2,000 credits a month, 500 used. int64 arrives as a string.
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/usage`) return send(200, { accountId: ACCOUNT, allowanceCredits: "2000", usedCredits: 500, balanceCredits: 1500, overageCredits: 0, periodEnd: "2027-01-04T00:00:00Z", breakdown: [{ trafficClass: "live", member: "u1", credits: 300 }, { trafficClass: "test_playground", credits: 150 }, { trafficClass: "test_workflow", credits: 50 }] });
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/prompts`) return send(200, { prompts: [], total: 0, page: 1, pageSize: 10, pageCount: 1 });
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/agents`) return send(200, listAgents(url));
  const releasesOf = new RegExp(`^/api/v1/accounts/${ACCOUNT}/agents/([^/]+)/releases$`).exec(url.pathname);
  if (releasesOf) {
    const releases = listReleases(decodeURIComponent(releasesOf[1]));
    return releases ? send(200, releases) : send(404, { code: 5, message: "agent not found" });
  }
  return send(404, { code: 5, message: `unexpected ${url.pathname}` });
});

server.listen(port, "127.0.0.1");
