// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The browser reaches the conversation protocol (RoboCoP) through the UI's own origin, at /robocop, so that no CORS and no
// second public address are needed. Only the two routes of the HTTP and server sent events binding pass: the stream
// (GET /v1/stream) and the requests (POST /v1/rpc). The request carries its own bearer token, the short lived
// conversation token the Control API issued, so the session cookie is not forwarded and cannot be used here.

import { createClient } from "@robotelos/control-api";

// GET /robocop/target names the environment and the fleet of the gateway behind /robocop (ROBOTELOS_PROTOCOL_ENVIRONMENT and
// ROBOTELOS_PROTOCOL_FLEET_ID): the browser asks the Control API for a conversation token for that gateway, and a token for
// any other environment or fleet is refused there. It is answered here, from the server's settings, and only to a request
// whose session cookie the Control API confirms (GET /api/v1/users/me); nothing is forwarded to the gateway.
const environments = new Set(["dev", "stg", "prod"]);
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export type ConversationTarget = { environment: string; fleetId: string };

/** conversationTarget reads the settings; undefined when either is missing or malformed. */
export function conversationTarget(env: Record<string, string | undefined> = process.env): ConversationTarget | undefined {
  const environment = env.ROBOTELOS_PROTOCOL_ENVIRONMENT?.trim() ?? "";
  const fleetId = env.ROBOTELOS_PROTOCOL_FLEET_ID?.trim() ?? "";
  if (!environments.has(environment) || !uuid.test(fleetId)) return undefined;
  return { environment, fleetId: fleetId.toLowerCase() };
}

/** signedIn asks the Control API, through the generated client, whether the request's session cookie belongs to a person. */
async function signedIn(request: Request, fetchImpl: typeof fetch, env: Record<string, string | undefined>): Promise<boolean> {
  const cookie = request.headers.get("cookie");
  if (!cookie) return false;
  const client = createClient({
    baseUrl: env.ROBOTELOS_WEB_API_URL ?? "http://127.0.0.1:8090",
    headers: { cookie },
    fetch: (outgoing: Request) => fetchImpl(outgoing),
  });
  try {
    const { response } = await client.GET("/api/v1/users/me", { signal: request.signal });
    return response.ok;
  } catch {
    return false;
  }
}

const allowed = new Map<string, string>([["/v1/stream", "GET"], ["/v1/rpc", "POST"]]);
const forwarded = ["authorization", "accept", "content-type", "robotelos-connection", "traceparent", "tracestate"];

export async function proxyRoboCoPRequest(
  request: Request,
  fetchImpl: typeof fetch = fetch,
  env: Record<string, string | undefined> = process.env,
): Promise<Response> {
  const incoming = new URL(request.url);
  const path = incoming.pathname.replace(/^\/robocop/, "");
  if (path === "/target" && request.method.toUpperCase() === "GET") {
    // Only a signed-in person learns which gateway this UI serves.
    if (!(await signedIn(request, fetchImpl, env))) return Response.json({ error: "unauthenticated" }, { status: 401, headers: { "cache-control": "no-store" } });
    const target = conversationTarget(env);
    if (!target) return Response.json({ error: "conversation_target_not_configured" }, { status: 503, headers: { "cache-control": "no-store" } });
    return Response.json(target, { headers: { "cache-control": "no-store" } });
  }
  if (allowed.get(path) !== request.method.toUpperCase()) return Response.json({ error: "not_found" }, { status: 404 });

  const headers = new Headers();
  for (const name of forwarded) {
    const value = request.headers.get(name);
    if (value) headers.set(name, value);
  }
  const body = request.method === "GET" ? undefined : await request.arrayBuffer();
  let upstream: Response;
  try {
    upstream = await fetchImpl(new URL(path, env.ROBOTELOS_PROTOCOL_URL ?? "http://127.0.0.1:8787"), {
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
