// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { ControlApiError, createClient, getSecret, revokeSecretVersion } from "../src/index.js";

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const version = "0b1f6c5e-1d2a-4c3b-9e8f-7a6b5c4d3e2f";

describe("getSecret", () => {
  it("reads the versions of a secret and their state per environment", async () => {
    const secret = { id: "m1", versions: [{ versionId: version, environment: "dev", state: "SECRET_VERSION_STATE_GRANTED" }] };
    const seen: { url: string; method: string }[] = [];
    const client = createClient({
      baseUrl: "https://robotelos.test",
      fetch: async (request) => {
        seen.push({ url: request.url, method: request.method });
        return json(200, secret);
      },
    });
    const out = await getSecret(client, { accountId: "acme", id: "m1" });
    expect(out).toEqual(secret);
    expect(seen).toEqual([{ url: "https://robotelos.test/api/v1/accounts/acme/secrets/m1", method: "GET" }]);
  });

  it("throws a ControlApiError with status 404 for a secret with no granted version", async () => {
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async () => json(404, { code: 5, message: "no secret has this id" }) });
    const failure = await getSecret(client, { accountId: "acme", id: "m1" }).catch((e: unknown) => e);
    expect(failure).toBeInstanceOf(ControlApiError);
    expect((failure as ControlApiError).status).toBe(404);
  });

  it("encodes path segments", async () => {
    let url = "";
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async (r) => { url = r.url; return json(200, { id: "x" }); } });
    await getSecret(client, { accountId: "a b", id: "x y" });
    expect(url).toBe("https://robotelos.test/api/v1/accounts/a%20b/secrets/x%20y");
  });
});

describe("revokeSecretVersion", () => {
  it("posts an empty body to :revoke and returns the version with its state", async () => {
    const pending = { versionId: version, environment: "dev", state: "SECRET_VERSION_STATE_PENDING" };
    const seen: { url: string; method: string; body: string }[] = [];
    const client = createClient({
      baseUrl: "https://robotelos.test",
      fetch: async (request) => {
        seen.push({ url: request.url, method: request.method, body: await request.text() });
        return json(200, pending);
      },
    });
    const out = await revokeSecretVersion(client, { accountId: "acme", id: "m1", versionId: version });
    expect(out).toEqual(pending);
    expect(seen).toHaveLength(1);
    expect(seen[0]!.method).toBe("POST");
    expect(seen[0]!.url).toBe(`https://robotelos.test/api/v1/accounts/acme/secrets/m1/versions/${version}:revoke`);
    expect(JSON.parse(seen[0]!.body)).toEqual({});
  });

  it("throws a ControlApiError with status 403 when the member lacks the manage permission", async () => {
    const client = createClient({ baseUrl: "https://robotelos.test", fetch: async () => json(403, { code: 7, message: "permission denied" }) });
    const failure = await revokeSecretVersion(client, { accountId: "acme", id: "m1", versionId: version }).catch((e: unknown) => e);
    expect(failure).toBeInstanceOf(ControlApiError);
    expect((failure as ControlApiError).status).toBe(403);
  });
});
