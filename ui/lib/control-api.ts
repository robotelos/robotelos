// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { headers } from "next/headers";

/** A failed Control API call: the HTTP status and the message the gateway rendered from the gRPC status. */
export class ControlApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    /** The google.rpc.Status details the gateway rendered (ErrorInfo, BadRequest, ...). */
    readonly details: readonly Record<string, unknown>[] = [],
    /** The gRPC code the gateway rendered (google.rpc.Code): 9 is FAILED_PRECONDITION, which arrives as HTTP 400. */
    readonly grpcCode?: number,
  ) {
    super(message);
    this.name = "ControlApiError";
  }
}

const upstreamOrigin = () => process.env.ROBOTELOS_WEB_API_URL ?? "http://127.0.0.1:8090";

/**
 * Calls the Control API from a server component or server action as the signed-in user. The browser
 * session cookie is forwarded and never leaves the server; every data operation is one REST call of the
 * generated gateway (docs/adr/0012), nothing here is page specific.
 */
export async function controlApi<T>(path: string, init: { method?: string; body?: unknown } = {}): Promise<T> {
  const incoming = await headers();
  const method = init.method ?? "GET";
  const requestHeaders = new Headers({ accept: "application/json" });
  const cookie = incoming.get("cookie");
  if (cookie) requestHeaders.set("cookie", cookie);
  if (method !== "GET") {
    requestHeaders.set("content-type", "application/json");
    // The Go side refuses a write whose Origin is not its own web origin.
    requestHeaders.set("origin", process.env.ROBOTELOS_WEB_ORIGIN ?? `${incoming.get("x-forwarded-proto") ?? "http"}://${incoming.get("host") ?? "localhost:3000"}`);
  }

  let response: Response;
  try {
    response = await fetch(new URL(path, upstreamOrigin()), {
      method,
      headers: requestHeaders,
      body: init.body === undefined ? undefined : JSON.stringify(init.body),
      cache: "no-store",
    });
  } catch {
    throw new ControlApiError(502, "The Control API is not reachable.");
  }
  if (!response.ok) {
    let message = response.statusText || "The Control API refused the request.";
    let details: Record<string, unknown>[] = [];
    let grpcCode: number | undefined;
    try {
      const body = (await response.json()) as { code?: number; message?: string; details?: Record<string, unknown>[] };
      if (body.message) message = body.message;
      if (Array.isArray(body.details)) details = body.details;
      if (typeof body.code === "number") grpcCode = body.code;
    } catch {
      // The body was not JSON; the status text stands.
    }
    throw new ControlApiError(response.status, message, details, grpcCode);
  }
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

/**
 * Writes a credential value to the credential intake (PUT /api/v1/accounts/{account}/credentials/{reference},
 * ADR 0016): the one place a value enters the platform, never the Control API's own messages. The reference is
 * the `secretRef` a model or an MCP binding returns (`secret://models/<id>`). A rotation is a second write. The
 * value is sent as plain text, is never logged here and never returned.
 */
export async function putCredential(accountId: string, secretRef: string, value: string): Promise<void> {
  const incoming = await headers();
  const requestHeaders = new Headers({
    accept: "application/json",
    "content-type": "text/plain",
    origin: process.env.ROBOTELOS_WEB_ORIGIN ?? `${incoming.get("x-forwarded-proto") ?? "http"}://${incoming.get("host") ?? "localhost:3000"}`,
  });
  const cookie = incoming.get("cookie");
  if (cookie) requestHeaders.set("cookie", cookie);
  const reference = secretRef.replace(/^secret:\/\//, "").split("/").map(encodeURIComponent).join("/");
  let response: Response;
  try {
    response = await fetch(new URL(`/api/v1/accounts/${encodeURIComponent(accountId)}/credentials/${reference}`, upstreamOrigin()), {
      method: "PUT",
      headers: requestHeaders,
      body: value,
      cache: "no-store",
    });
  } catch {
    throw new ControlApiError(502, "The credential intake is not reachable.");
  }
  if (response.ok) return;
  let message = response.statusText || "The credential intake refused the value.";
  try {
    const body = (await response.json()) as { error?: string; message?: string };
    message = body.error ?? body.message ?? message;
  } catch {
    // The body was not JSON; the status text stands.
  }
  throw new ControlApiError(response.status, message);
}
