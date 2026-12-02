// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createHash, randomBytes } from "node:crypto";

import { type APIRequestContext, expect, test } from "@playwright/test";

// What Claude or Codex does to use the Robotelos MCP server, done by hand against the real stack: find the authorization
// server from the MCP server, register as a client (RFC 7591), sign a person in with the authorization code flow and
// PKCE, and call the MCP server with the token. Nothing is mocked: Keycloak is the authorization server, the MCP server
// verifies the token and forwards it to the Control API.

const mcpUrl = process.env.ROBOTELOS_E2E_MCP_URL ?? "http://127.0.0.1:8793";
const callback = "http://127.0.0.1:33333/callback";

const signedOut = { storageState: { cookies: [], origins: [] } };
test.use(signedOut);

function pkce() {
  const verifier = randomBytes(32).toString("base64url");
  return { verifier, challenge: createHash("sha256").update(verifier).digest("base64url") };
}

// A streamable HTTP response is JSON or one server-sent event; the message is the same.
async function rpc(request: APIRequestContext, token: string, body: object, session?: string) {
  const response = await request.post(`${mcpUrl}/mcp`, {
    headers: {
      Authorization: `Bearer ${token}`,
      Accept: "application/json, text/event-stream",
      "Content-Type": "application/json",
      ...(session ? { "Mcp-Session-Id": session } : {}),
    },
    data: body,
  });
  const text = await response.text();
  const data = text.split("\n").find((line) => line.startsWith("data:"))?.slice(5).trim() ?? text;
  return { status: response.status(), session: response.headers()["mcp-session-id"], message: data ? (JSON.parse(data) as { result?: Record<string, unknown>; error?: unknown }) : {} };
}

test.describe("An MCP client uses the Robotelos MCP server", () => {
  test.describe.configure({ mode: "serial", timeout: 120_000 });

  let metadata: { issuer: string; authorization_endpoint: string; token_endpoint: string; registration_endpoint: string };
  let clientId = "";

  test("the MCP server names its authorization server and refuses a call without a token", async ({ request }) => {
    const unauthorized = await request.post(`${mcpUrl}/mcp`, { headers: { Accept: "application/json, text/event-stream", "Content-Type": "application/json" }, data: { jsonrpc: "2.0", id: 1, method: "initialize", params: {} } });
    expect(unauthorized.status()).toBe(401);
    expect(unauthorized.headers()["www-authenticate"]).toContain("resource_metadata");

    const resource = await (await request.get(`${mcpUrl}/.well-known/oauth-protected-resource`)).json();
    const [issuer] = resource.authorization_servers as string[];
    expect(issuer).toMatch(/\/realms\/robotelos$/);

    metadata = await (await request.get(`${issuer}/.well-known/openid-configuration`)).json();
    expect(metadata.registration_endpoint).toContain("/clients-registrations/openid-connect");
  });

  test("a client registers itself, a person signs in, and the token opens the MCP server", async ({ page, request }) => {
    // Dynamic client registration, as Codex does it: a public client with a loopback redirect.
    const registration = await request.post(metadata.registration_endpoint, {
      data: { client_name: `MCP e2e ${Date.now()}`, redirect_uris: [callback], grant_types: ["authorization_code", "refresh_token"], response_types: ["code"], token_endpoint_auth_method: "none" },
    });
    expect(registration.status()).toBe(201);
    clientId = (await registration.json()).client_id as string;

    // The authorization code flow with PKCE; the redirect to the loopback callback is read from the request, since nothing listens there.
    const { verifier, challenge } = pkce();
    const state = randomBytes(8).toString("hex");
    let callbackUrl = "";
    page.on("request", (seen) => {
      if (seen.url().startsWith(callback)) callbackUrl = seen.url();
    });
    const authorize = new URL(metadata.authorization_endpoint);
    for (const [key, value] of Object.entries({ client_id: clientId, redirect_uri: callback, response_type: "code", scope: "openid", state, code_challenge: challenge, code_challenge_method: "S256", resource: mcpUrl })) {
      authorize.searchParams.set(key, value);
    }
    await page.goto(authorize.toString());
    await page.locator("#username").fill("alex@example.test");
    await page.locator("#password").fill(process.env.PLAYWRIGHT_ALEX_PASSWORD ?? "RobotelosLocal-Alex1!");
    await page.locator("#kc-login").click();
    // A client that registered itself needs the person's consent.
    const consent = page.locator("#kc-login");
    await Promise.race([page.waitForURL(/127\.0\.0\.1:33333\/callback/), consent.waitFor({ state: "visible", timeout: 15_000 }).then(() => consent.click())]).catch(() => undefined);
    await expect.poll(() => callbackUrl, { timeout: 30_000 }).not.toBe("");
    const returned = new URL(callbackUrl);
    expect(returned.searchParams.get("error"), returned.searchParams.get("error_description") ?? "").toBeNull();
    expect(returned.searchParams.get("state")).toBe(state);
    const code = returned.searchParams.get("code") ?? "";
    expect(code).not.toBe("");

    const token = await request.post(metadata.token_endpoint, { form: { grant_type: "authorization_code", client_id: clientId, code, redirect_uri: callback, code_verifier: verifier } });
    expect(token.status()).toBe(200);
    const { access_token: accessToken } = (await token.json()) as { access_token: string };
    const claims = JSON.parse(Buffer.from(accessToken.split(".")[1]!, "base64url").toString()) as { aud: string | string[]; azp: string; scope: string };
    expect([claims.aud].flat()).toContain("robotelos-api");
    expect(claims.azp).toBe(clientId);
    // A client that registered itself may read and nothing else until an administrator trusts it.
    expect(claims.scope.split(" ")).toContain("mcp:read");
    expect(claims.scope.split(" ")).not.toContain("mcp:write");

    // The MCP server accepts the token, and the tools run as the person who signed in.
    const initialized = await rpc(request, accessToken, { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "e2e", version: "1" } } });
    expect(initialized.status).toBe(200);
    const tools = await rpc(request, accessToken, { jsonrpc: "2.0", id: 2, method: "tools/list", params: {} }, initialized.session);
    const names = ((tools.message.result?.tools ?? []) as { name: string }[]).map((tool) => tool.name);
    expect(names).toEqual(expect.arrayContaining(["list_models", "list_prompts", "list_skills"]));
    const accounts = await rpc(request, accessToken, { jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "list_accounts", arguments: {} } }, initialized.session);
    expect(JSON.stringify(accounts.message.result)).toContain("Alex Example");
    // ... and a tool that changes something is refused, with the reason and not as a server error.
    const refused = await rpc(request, accessToken, { jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "create_account", arguments: { name: "Should not exist" } } }, initialized.session);
    expect(refused.message.result?.isError).toBe(true);
    expect(JSON.stringify(refused.message.result)).toContain("mcp:write");
  });

  test("a client cannot register itself with write access", async ({ request }) => {
    const refused = await request.post(metadata.registration_endpoint, {
      data: { client_name: "Greedy", redirect_uris: [callback], grant_types: ["authorization_code"], response_types: ["code"], token_endpoint_auth_method: "none", scope: "mcp:write" },
    });
    expect(refused.status()).toBeGreaterThanOrEqual(400);
  });
  test("a client whose redirect address is not trusted cannot register", async ({ request }) => {
    const refused = await request.post(metadata.registration_endpoint, {
      data: { client_name: "Untrusted", redirect_uris: ["https://evil.example/callback"], grant_types: ["authorization_code"], response_types: ["code"], token_endpoint_auth_method: "none" },
    });
    expect(refused.status()).toBe(403);
  });
});
