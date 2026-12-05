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
