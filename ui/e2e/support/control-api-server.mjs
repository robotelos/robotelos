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
  { id: ACCOUNT, name: "Northwind", slug: "northwind", isPersonalAccount: false, accountRole: "owner", permissions: ["invites.manage", "usage.read", "usage.manage", "billing.read", "billing.manage"] },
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
// Member budgets per test, as the Usage service keeps them: a version per budget, an int64 as a string.
const budgets = new Map();
const MEMBERS = [
  { userId: "u1", email: "ada@example.test", displayName: "Ada", accountRole: "developer" },
  { userId: "u2", email: "grace@example.test", displayName: "Grace", accountRole: "developer" },
];
const budgetsOf = (name) => budgets.get(name) ?? new Map();
const usedBy = { u1: 300, u2: 0 };

function budgetRow(b, member) {
  const used = usedBy[member] ?? 0;
  return { accountId: ACCOUNT, member, credits: String(b.credits), version: String(b.version), usedCredits: used, exhausted: used >= b.credits };
}

function budgetWrite(name, method, pathname, body) {
  const m = new RegExp(`^/api/v1/accounts/${ACCOUNT}/usage/member-budgets/([^/]+)$`).exec(pathname);
  if (!m) return null;
  const member = decodeURIComponent(m[1]);
  const mine = budgets.get(name) ?? new Map();
  budgets.set(name, mine);
  if (method === "DELETE") {
    mine.delete(member);
    return { status: 200, body: {} };
  }
  const credits = Number(body.credits);
  const based = Number(body.basedOnVersion ?? 0);
  const current = mine.get(member);
  if ((current?.version ?? 0) !== based) return { status: 409, body: { code: 10, message: "the budget moved or already exists; read it again" } };
  if (!Number.isInteger(credits) || credits < 0) return { status: 400, body: { code: 3, message: "a budget cannot be negative" } };
  const next = { credits, version: (current?.version ?? 0) + 1 };
  mine.set(member, next);
  return { status: 200, body: budgetRow(next, member) };
}
function allowanceWrite(name, path, body) {
  const cur = allowances.get(name);
  if (path.endsWith("/usage-allowance")) {
    const based = Number(body.basedOnVersion ?? 0);
    if ((cur?.version ? Number(cur.version) : 0) !== based) return { status: 409, body: { code: 10, message: `the allowance is at version ${cur?.version ?? 0}, not ${based}; read it again` } };
    // The save stands whether or not the meter answers. The stand-in meter answers for up to a million credits; above that it does
    // not, and the allowance waits for the meter, as the service says when its meter is down.
    const meterState = Number(body.credits ?? 0) > 1_000_000 ? "USAGE_ALLOWANCE_METER_STATE_WAITING_FOR_METER" : "USAGE_ALLOWANCE_METER_STATE_APPLIED";
    const next = { accountId: ACCOUNT, credits: String(body.credits ?? "0"), version: String(based + 1), suspended: false, meterState };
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

// The plans an account can subscribe to, and what each spec has done with them. The stand-in follows the service's rules: one
// subscription at a time, a change at the end of the period is scheduled and blocks another, a plan in another currency is not
// selectable, and a change names the subscription the page showed (409 when it moved).
const OFFERED = [
  { key: "free", name: "Free", currency: "EUR", version: 1, status: "active", baseFee: "0", includedCredits: "1000", description: "To try things out" },
  { key: "team", name: "Team", currency: "EUR", version: 2, status: "active", baseFee: "49.90", includedCredits: "100000", creditPrice: "0.0002" },
  { key: "dollar", name: "Team (USD)", currency: "USD", version: 1, status: "active", baseFee: "55", includedCredits: "100000" },
];
const subscriptions = new Map(); // spec -> { current, pending }
let subscriptionSeq = 0;
const feeOf = (plan) => Number(plan?.baseFee || 0);
function planPage(name) {
  const state = subscriptions.get(name) ?? {};
  const cur = state.current ? OFFERED.find((p) => p.key === state.current.planKey && p.version === state.current.planVersion) : undefined;
  const options = OFFERED.map((plan) => {
    const isCurrent = !!cur && cur.key === plan.key && cur.version === plan.version;
    let reason = "";
    if (isCurrent) reason = "this is the current plan";
    else if (cur && cur.currency !== plan.currency) reason = `the plan is billed in ${plan.currency} and the account in ${cur.currency}`;
    else if (state.pending) reason = "a change is already scheduled for the end of the period";
    const delta = Math.round((feeOf(plan) - feeOf(cur)) * 100) / 100;
    return { plan, current: isCurrent, selectable: reason === "", reason, feeDelta: String(delta), creditsDelta: String(Number(plan.includedCredits) - Number(cur?.includedCredits ?? 0)) };
  });
  return { accountId: ACCOUNT, subscription: state.current, currentPlan: cur, pending: state.pending, options, canManage: true };
}
function billingWrite(name, path, body) {
  const state = subscriptions.get(name) ?? {};
  const plan = OFFERED.find((p) => p.key === body.planKey && p.version === body.planVersion);
  const sub = (status) => ({ id: `sub-${++subscriptionSeq}`, planKey: plan.key, planVersion: plan.version, status, activeFrom: "2026-12-05T00:00:00Z" });
  const base = `/api/v1/accounts/${ACCOUNT}/billing/subscription`;
  if (path === base) {
    if (state.current) return { status: 400, body: { code: 9, message: "the account is already on a plan; change the plan instead" } };
    subscriptions.set(name, { current: sub("active") });
    return { status: 200, body: subscriptions.get(name).current };
  }
  if (!state.current || body.basedOnSubscriptionId !== state.current.id) return { status: 409, body: { code: 10, message: "the subscription changed; read it again" } };
  if (path === `${base}/change`) {
    if (body.timing === "CHANGE_TIMING_NOW") {
      subscriptions.set(name, { current: sub("active") });
      return { status: 200, body: subscriptions.get(name).current };
    }
    state.current = { ...state.current, activeTo: "2027-01-05T00:00:00Z" };
    state.pending = { ...sub("scheduled"), activeFrom: "2027-01-05T00:00:00Z" };
    subscriptions.set(name, state);
    return { status: 200, body: state.pending };
  }
  if (path === `${base}/cancel`) {
    if (state.pending) return { status: 400, body: { code: 9, message: "a change is already scheduled" } };
    if (body.timing === "CHANGE_TIMING_NOW") subscriptions.delete(name);
    else subscriptions.set(name, { current: { ...state.current, activeTo: "2027-01-05T00:00:00Z" } });
    return { status: 200, body: {} };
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
      const budgetAnswer = budgetWrite(name, request.method, url.pathname, body);
      if (budgetAnswer) return send(budgetAnswer.status, budgetAnswer.body);
      const billingAnswer = url.pathname.startsWith(`/api/v1/accounts/${ACCOUNT}/billing/`) ? billingWrite(name, url.pathname, body) : null;
      if (billingAnswer) return send(billingAnswer.status, billingAnswer.body);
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
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/billing/plan`) return send(200, planPage(name));
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/billing/invoices`) return send(200, { invoices: [
    { id: "g1", number: "GATHER-1", status: "gathering", currency: "EUR", total: "61.5", preview: true, periodFrom: "2026-12-05T00:00:00Z", periodTo: "2027-01-05T00:00:00Z", lines: [{ name: "Team", quantity: "1", total: "49.9" }, { name: "AI credits", quantity: "250", total: "11.6" }] },
    { id: "i1", number: "INV-0001", status: "paid", currency: "EUR", total: "49.9", periodFrom: "2026-11-05T00:00:00Z", periodTo: "2026-12-05T00:00:00Z", lines: [] },
  ] });
  // The cost file of a month: one billed invoice in 2026-11, none in any other month, a refusal for a month that is not YYYY-MM.
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/billing/focus`) {
    const period = url.searchParams.get("period") ?? "";
    if (!/^[0-9]{4}-(0[1-9]|1[0-2])$/.test(period)) return send(400, { code: 3, message: "the period is a month written YYYY-MM, for example 2026-11" });
    const header = "BilledCost,BillingAccountId,BillingCurrency,ChargeCategory\n";
    if (period === "2026-11") return send(200, { filename: "robotelos-focus-2026-11.csv", content: header + `49.9,${ACCOUNT},EUR,Purchase\n`, rows: 1 });
    if (period === "2026-09") return send(400, { code: 9, message: "invoices are not available: no billing app is configured" });
    return send(200, { filename: `robotelos-focus-${period}.csv`, content: header, rows: 0 });
  }
  if (url.pathname === "/api/v1/admin/plans") return send(200, { plans: catalogOf(name) });
  if (url.pathname === "/api/v1/accounts") return send(200, { accounts: ACCOUNTS });
  // What the workspace has used of its allowance: 2,000 credits a month, 500 used. int64 arrives as a string.
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/usage`) return send(200, { accountId: ACCOUNT, allowanceCredits: "2000", usedCredits: 500, balanceCredits: 1500, overageCredits: 0, periodEnd: "2027-01-04T00:00:00Z", breakdown: [{ trafficClass: "live", member: "u1", credits: 300 }, { trafficClass: "test_playground", credits: 150 }, { trafficClass: "test_workflow", credits: 50 }], byEnvironment: [{ name: "prod", credits: 400 }, { name: "dev", credits: 80 }, { name: "unknown", credits: 20 }], byFleet: [{ name: "prod-eu", credits: 400 }, { name: "nonprod-1", credits: 100 }], voiceMinutes: 12.5, canManageBudgets: true, memberBudgets: [...budgetsOf(name)].map(([member, b]) => budgetRow(b, member)) });
  if (url.pathname === `/api/v1/accounts/${ACCOUNT}/members`) return send(200, { account: ACCOUNTS[1], members: MEMBERS, invitations: [], canManageInvitations: true });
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
