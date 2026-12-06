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
const env = { ROBOCOP_GATEWAY_URL: "http://proto.internal:8787" };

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

  it("rejects paths outside the RoboCoP namespace", async () => {
    const u = upstream(() => new Response("x"));
    for (const path of ["/v1/stream", "/other/v1/stream"]) {
      const res = await proxyRoboCoPRequest(new Request(`http://ui.test${path}`), u.fetchImpl, env);
      expect(res.status).toBe(404);
    }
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
