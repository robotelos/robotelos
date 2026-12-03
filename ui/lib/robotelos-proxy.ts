// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

const forwardedHeaders = ["connection", "content-length", "host", "keep-alive", "te", "trailer", "transfer-encoding", "upgrade"];
const writeMethods = new Set(["POST", "PUT", "PATCH", "DELETE"]);

function forbidden(): Response {
  return Response.json({ error: "cross_origin_request" }, { status: 403 });
}

export async function proxyRobotelosRequest(request: Request): Promise<Response> {
  const incomingURL = new URL(request.url);
  const trustedOrigin = process.env.ROBOTELOS_WEB_ORIGIN ?? incomingURL.origin;
  const protectedMutation = writeMethods.has(request.method.toUpperCase()) &&
    (incomingURL.pathname.startsWith("/api/") || incomingURL.pathname === "/auth/logout");
  if (protectedMutation && request.headers.get("origin") !== trustedOrigin) {
    return forbidden();
  }

  const upstreamOrigin = process.env.ROBOTELOS_WEB_API_URL ?? "http://127.0.0.1:8090";
  // Set the path on the upstream URL itself: resolving it against the upstream (new URL(path, base)) would let a path
  // that starts with "//" name another host, and the request would carry the person's session cookie there.
  const upstreamURL = new URL(upstreamOrigin);
  upstreamURL.pathname = incomingURL.pathname;
  upstreamURL.search = incomingURL.search;
  if (upstreamURL.origin !== new URL(upstreamOrigin).origin) return forbidden();
  const headers = new Headers(request.headers);
  for (const name of forwardedHeaders) headers.delete(name);

  let body: ArrayBuffer | undefined;
  if (request.method !== "GET" && request.method !== "HEAD") {
    body = await request.arrayBuffer();
  }

  let upstream: Response;
  try {
    upstream = await fetch(upstreamURL, {
      method: request.method,
      headers,
      body,
      cache: "no-store",
      redirect: "manual",
      signal: request.signal,
    });
  } catch {
    return Response.json({ error: "backend_unavailable" }, { status: 502 });
  }

  const responseHeaders = new Headers(upstream.headers);
  const cookies = upstream.headers.getSetCookie();
  if (cookies.length > 0) {
    responseHeaders.delete("set-cookie");
    for (const cookie of cookies) responseHeaders.append("set-cookie", cookie);
  }
  const responseBody = upstream.status === 204 || upstream.status === 304 ? null : upstream.body;
  return new Response(responseBody, {
    status: upstream.status,
    statusText: upstream.statusText,
    headers: responseHeaders,
  });
}
