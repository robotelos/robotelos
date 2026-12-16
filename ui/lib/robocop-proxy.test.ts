// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { proxyRoboCoPRequest } from "./robocop-proxy";

type Seen = { url: string; init: RequestInit };
function upstream(respond: (seen: Seen) => Response | Promise<Response>) {
  const seen: Seen[] = [];
  const fetchImpl = (async (url: URL | string, init: RequestInit) => {
    seen.push({ url: String(url), init });
    return respond({ url: String(url), init });
  }) as typeof fetch;
  return { seen, fetchImpl };
}
const req = (path: string, init: RequestInit = {}) => new Request(`http://ui.test/robocop${path}`, init);
const env = { ROBOTELOS_PROTOCOL_URL: "http://proto.internal:8787" };

describe("proxyRoboCoPRequest", () => {
  it("sends the stream request to the protocol server without the prefix and passes the token, not the cookie", async () => {
    const u = upstream(() => new Response("ok", { status: 200, headers: { "Content-Type": "text/event-stream" } }));
    const res = await proxyRoboCoPRequest(req("/v1/stream", { headers: { Authorization: "Bearer t", Accept: "text/event-stream", Cookie: "__Host-robotelos_session=secret", Host: "ui.test" } }), u.fetchImpl, env);
    expect(res.status).toBe(200);
    expect(u.seen[0]!.url).toBe("http://proto.internal:8787/v1/stream");
    const h = new Headers(u.seen[0]!.init.headers);
    expect(h.get("authorization")).toBe("Bearer t");
    expect(h.get("cookie")).toBeNull();
    expect(h.get("host")).toBeNull();
  });

  it("passes a request with its body and the connection header", async () => {
    const u = upstream(() => Response.json({ ok: true }));
    const body = JSON.stringify({ id: "1", op: "command", body: {} });
    await proxyRoboCoPRequest(req("/v1/rpc", { method: "POST", headers: { Authorization: "Bearer t", "Content-Type": "application/json", "Robotelos-Connection": "cn_1" }, body }), u.fetchImpl, env);
    expect(u.seen[0]!.url).toBe("http://proto.internal:8787/v1/rpc");
    expect(u.seen[0]!.init.method).toBe("POST");
    expect(new Headers(u.seen[0]!.init.headers).get("robotelos-connection")).toBe("cn_1");
    expect(new TextDecoder().decode(u.seen[0]!.init.body as ArrayBuffer)).toBe(body);
  });

  it("hands on the stream as it comes and tells proxies not to buffer it", async () => {
    let push!: (s: string) => void;
    const stream = new ReadableStream<Uint8Array>({ start(c) { push = (s) => c.enqueue(new TextEncoder().encode(s)); } });
    const u = upstream(() => new Response(stream, { headers: { "Content-Type": "text/event-stream" } }));
    const res = await proxyRoboCoPRequest(req("/v1/stream", { headers: { Authorization: "Bearer t" } }), u.fetchImpl, env);
    expect(res.headers.get("cache-control")).toContain("no-cache");
    expect(res.headers.get("x-accel-buffering")).toBe("no");
    const reader = res.body!.getReader();
    push("data: 1\n\n");
    expect(new TextDecoder().decode((await reader.read()).value)).toBe("data: 1\n\n");
    push("data: 2\n\n"); // the first chunk arrived while the stream is still open
    expect(new TextDecoder().decode((await reader.read()).value)).toBe("data: 2\n\n");
  });

  it("serves only the stream and the rpc, with their methods", async () => {
    const u = upstream(() => new Response("x"));
    for (const [path, method] of [["/v1/ws", "GET"], ["/v1/stream", "POST"], ["/v1/rpc", "GET"], ["/healthz", "GET"], ["/v1/stream/../ws", "GET"], ["/v1/rpc?x=1/../../ws", "DELETE"]] as const) {
      const res = await proxyRoboCoPRequest(req(path, { method }), u.fetchImpl, env);
      expect(res.status, `${method} ${path}`).toBe(404);
    }
    expect(u.seen).toHaveLength(0);
  });

  it("does not keep the former /mcop route as a compatibility alias", async () => {
    const u = upstream(() => new Response("x"));
    const res = await proxyRoboCoPRequest(new Request("http://ui.test/mcop/v1/stream"), u.fetchImpl, env);
    expect(res.status).toBe(404);
    expect(u.seen).toHaveLength(0);
  });

  it("answers 502 when the protocol server cannot be reached", async () => {
    const res = await proxyRoboCoPRequest(req("/v1/stream", { headers: { Authorization: "Bearer t" } }), (async () => { throw new Error("ECONNREFUSED"); }) as typeof fetch, env);
    expect(res.status).toBe(502);
    expect(await res.json()).toEqual({ error: "backend_unavailable" });
  });

  it("uses the local development address when none is configured", async () => {
    const u = upstream(() => new Response("x"));
    await proxyRoboCoPRequest(req("/v1/stream"), u.fetchImpl, {});
    expect(u.seen[0]!.url).toBe("http://127.0.0.1:8787/v1/stream");
  });
});

describe("the conversation target", () => {
  const fleet = "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f";
  const target = (environment?: string, fleetId?: string) => ({
    ...env, ROBOTELOS_WEB_API_URL: "http://cp.internal:8090", ROBOTELOS_PROTOCOL_ENVIRONMENT: environment, ROBOTELOS_PROTOCOL_FLEET_ID: fleetId,
  });
  const cookie = { Cookie: "__Host-robotelos_session=s1" };
  // The Control API as the generated client calls it: one Request per call. It knows one session.
  function controlAPI() {
    const seen: Request[] = [];
    const fetchImpl = (async (input: Request | string | URL, init?: RequestInit) => {
      const request = input instanceof Request ? input : new Request(input, init);
      seen.push(request);
      if (new URL(request.url).pathname !== "/api/v1/users/me") return new Response("never", { status: 500 });
      return request.headers.get("cookie") === cookie.Cookie
        ? Response.json({ userId: "u1", email: "u1@example.test" })
        : Response.json({ code: 16, message: "authentication required" }, { status: 401 });
    }) as typeof fetch;
    return { seen, fetchImpl };
  }

  it("names the environment and the fleet of the gateway to a signed-in person, from the server's settings", async () => {
    const api = controlAPI();
    const res = await proxyRoboCoPRequest(req("/target", { headers: cookie }), api.fetchImpl, target("stg", fleet.toUpperCase()));
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ environment: "stg", fleetId: fleet });
    expect(res.headers.get("cache-control")).toBe("no-store");
    expect(api.seen.map((r) => `${r.method} ${r.url}`)).toEqual(["GET http://cp.internal:8090/api/v1/users/me"]);
  });

  it("refuses a request without a session and asks nothing upstream", async () => {
    const api = controlAPI();
    const res = await proxyRoboCoPRequest(req("/target"), api.fetchImpl, target("dev", fleet));
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({ error: "unauthenticated" });
    expect(api.seen).toHaveLength(0);
  });

  it("refuses a session the Control API does not know", async () => {
    const api = controlAPI();
    const res = await proxyRoboCoPRequest(req("/target", { headers: { Cookie: "__Host-robotelos_session=forged" } }), api.fetchImpl, target("dev", fleet));
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({ error: "unauthenticated" });
  });

  it.each([
    ["no environment", undefined, fleet],
    ["local", "local", fleet],
    ["no fleet", "dev", undefined],
    ["fleet not an id", "dev", "nonprod-1"],
  ])("is not configured with %s", async (_name, environment, fleetId) => {
    const api = controlAPI();
    const res = await proxyRoboCoPRequest(req("/target", { headers: cookie }), api.fetchImpl, target(environment, fleetId));
    expect(res.status).toBe(503);
    expect(await res.json()).toEqual({ error: "conversation_target_not_configured" });
  });

  it("is read only", async () => {
    const api = controlAPI();
    const res = await proxyRoboCoPRequest(req("/target", { method: "POST", headers: cookie }), api.fetchImpl, target("dev", fleet));
    expect(res.status).toBe(404);
    expect(api.seen).toHaveLength(0);
  });
});
