// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { ControlApiError, createClient, revokeAgentRollout } from "../src/index.js";

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const revoked = { agentId: "a1", environment: "dev", generation: "4", spec: { version: 2, revoked: true }, status: { state: "REVOKED" } };

describe("revokeAgentRollout", () => {
  it("posts the generation the caller saw to :revoke and returns the rollout", async () => {
    const seen: { url: string; method: string; body: string }[] = [];
    const client = createClient({
      baseUrl: "https://robotelos.test",
      fetch: async (request) => {
        seen.push({ url: request.url, method: request.method, body: await request.text() });
        return json(200, revoked);
      },
    });
    const out = await revokeAgentRollout(client, { accountId: "acme", agentId: "a1", environment: "dev", expectedGeneration: "3" });
    expect(out).toEqual(revoked);
    expect(seen).toHaveLength(1);
    expect(seen[0]!.method).toBe("POST");
    expect(seen[0]!.url).toBe("https://robotelos.test/api/v1/accounts/acme/agents/a1/environments/dev/rollout:revoke");
    expect(JSON.parse(seen[0]!.body)).toEqual({ expectedGeneration: "3" });
  });

  it("sends an empty body when no generation is given", async () => {
    let body = "";
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async (r) => { body = await r.text(); return json(200, revoked); } });
    await revokeAgentRollout(client, { accountId: "acme", agentId: "a1", environment: "dev" });
    expect(JSON.parse(body)).toEqual({});
  });

  it("throws a ControlApiError with the status and the server's words for a stale generation", async () => {
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async () => json(409, { code: 10, message: "rollout is at generation 5, not 3" }) });
    const failure = await revokeAgentRollout(client, { accountId: "acme", agentId: "a1", environment: "dev", expectedGeneration: "3" }).catch((e: unknown) => e);
    expect(failure).toBeInstanceOf(ControlApiError);
    expect((failure as ControlApiError).status).toBe(409);
    expect((failure as ControlApiError).message).toContain("generation 5");
  });

  it("encodes path segments", async () => {
    let url = "";
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async (r) => { url = r.url; return json(200, revoked); } });
    await revokeAgentRollout(client, { accountId: "a b", agentId: "x/y", environment: "dev" });
    expect(url).toContain("/accounts/a%20b/agents/x%2Fy/");
  });
});
