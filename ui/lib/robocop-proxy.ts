// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The browser reaches the conversation protocol (RoboCoP) through the UI's own origin, at /robocop, so that no CORS and no
// second public address are needed. Only the two routes of the HTTP and server sent events binding pass: the stream
// (GET /v1/stream) and the requests (POST /v1/rpc). The request carries its own bearer token, the short lived
// conversation token the Control API issued, so the session cookie is not forwarded and cannot be used here.

const proxyPrefix = "/robocop";
const allowed = new Map<string, string>([["/v1/stream", "GET"], ["/v1/rpc", "POST"]]);
const forwarded = ["authorization", "accept", "content-type", "robotelos-connection", "traceparent", "tracestate"];

export async function proxyRoboCoPRequest(
  request: Request,
  fetchImpl: typeof fetch = fetch,
  env: Record<string, string | undefined> = process.env,
): Promise<Response> {
  const incoming = new URL(request.url);
  const path = incoming.pathname.startsWith(proxyPrefix + "/") ? incoming.pathname.slice(proxyPrefix.length) : "";
  if (allowed.get(path) !== request.method.toUpperCase()) return Response.json({ error: "not_found" }, { status: 404 });

  const headers = new Headers();
  for (const name of forwarded) {
    const value = request.headers.get(name);
    if (value) headers.set(name, value);
  }
  const body = request.method === "GET" ? undefined : await request.arrayBuffer();
  let upstream: Response;
  try {
    upstream = await fetchImpl(new URL(path, env.ROBOCOP_GATEWAY_URL ?? "http://127.0.0.1:8787"), {
      method: request.method, headers, body, cache: "no-store", redirect: "manual", signal: request.signal,
    });
  } catch {
    return Response.json({ error: "backend_unavailable" }, { status: 502 });
  }
  const out = new Headers();
  const type = upstream.headers.get("content-type");
  if (type) out.set("content-type", type);
  // The stream must reach the browser as it is written.
  out.set("cache-control", "no-cache, no-transform");
  out.set("x-accel-buffering", "no");
  return new Response(upstream.status === 204 ? null : upstream.body, { status: upstream.status, statusText: upstream.statusText, headers: out });
}
