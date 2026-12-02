// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The contract test: @robotelos/control-api against the real Control API (scripts/sdk-contract.ps1 starts PostgreSQL,
// Keycloak and the control plane, and nothing else). It proves that the generated types, the JSON field names and the
// hand-written helpers (versionLock, lockQuery, paginate, ControlApiError) agree with what the server does.

import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { ControlApiError, createClient, lockBody, lockQuery, paginate, unwrap, versionLock } from "../src/index.js";
import { signIn } from "./session.js";

const baseUrl = process.env["ROBOTELOS_CONTRACT_BASE_URL"];
if (!baseUrl) throw new Error("ROBOTELOS_CONTRACT_BASE_URL is not set: run scripts/sdk-contract.ps1 (or `make sdk-contract`).");
// The published local development user of the Keycloak realm (the value ui/e2e/support/global-setup.ts also uses).
const email = "alex@example.test";
const password = process.env["PLAYWRIGHT_ALEX_PASSWORD"] ?? "RobotelosLocal-Alex1!";

const run = `${Date.now().toString(36)}${Math.floor(Math.random() * 1296).toString(36)}`;
let counter = 0;
const unique = (kind: string) => `sdkc-${kind}-${run}-${++counter}`;

let client: ReturnType<typeof createClient>;
let account: string;
const cleanups: Array<{ what: string; run: () => Promise<unknown> }> = [];

/** Runs `call`, which must fail with a ControlApiError, and returns that error. */
async function failure(call: () => Promise<unknown>): Promise<ControlApiError> {
  try {
    await call();
  } catch (error) {
    if (error instanceof ControlApiError) return error;
    throw error;
  }
  throw new Error("the call was expected to fail and succeeded");
}

/** Walks every page with `paginate` and returns the pages. */
async function pagesOf<Page extends { nextPageToken?: string | undefined }>(
  fetchPage: (request: { pageToken?: string; pageSize?: number }) => Promise<Page>,
  pageSize: number,
): Promise<Page[]> {
  const pages: Page[] = [];
  for await (const page of paginate(fetchPage, { pageSize })) pages.push(page);
  return pages;
}

beforeAll(async () => {
  const session = await signIn(baseUrl, email, password);
  client = createClient({ baseUrl, headers: session.headers });
  const created = unwrap(await client.POST("/api/v1/accounts", { body: { name: unique("account") } }));
  account = created.id ?? "";
  expect(account).not.toBe("");
});

/**
 * Deletes what the tests created, newest first. A 404 counts as done (a test deleted it itself). A failure is thrown
 * when `strict`, else only reported: the last test is strict, afterAll covers a run that stopped half way.
 */
async function runCleanups(strict: boolean): Promise<void> {
  const failed: string[] = [];
  for (const cleanup of cleanups.splice(0).reverse()) {
    try {
      const status = ((await cleanup.run()) as { response?: Response }).response?.status ?? 200;
      if (status >= 400 && status !== 404) failed.push(`${cleanup.what}: HTTP ${status}`);
    } catch (error) {
      failed.push(`${cleanup.what}: ${error instanceof Error ? error.message : String(error)}`);
    }
  }
  if (failed.length === 0) return;
  if (strict) throw new Error(`cleanup failed: ${failed.join("; ")}`);
  console.warn(`cleanup failed: ${failed.join("; ")}`);
}

afterAll(async () => {
  if (client) await runCleanups(false);
});

describe("accounts", () => {
  it("reads the current user and the account the test created", async () => {
    const me = unwrap(await client.GET("/api/v1/users/me"));
    expect(me.userId).toBeTruthy();
    expect(me.email).toBe(email);
    expect(me.activeAccountId).toBeTruthy();
    const accounts = unwrap(await client.GET("/api/v1/accounts")).accounts ?? [];
    const mine = accounts.find((candidate) => candidate.id === account);
    expect(mine?.name).toContain(`-${run}-`);
    expect(mine?.slug).toBeTruthy();
  });

  it("updates the signed-in user's personal account name", async () => {
    const accounts = unwrap(await client.GET("/api/v1/accounts")).accounts ?? [];
    const personal = accounts.find((candidate) => candidate.isPersonalAccount === true);
    expect(personal?.id).toBeTruthy();
    const previousName = personal!.name ?? "";
    const nextName = unique("profile");
    const updated = unwrap(await client.PATCH("/api/v1/users/me/personal-account", { body: { name: nextName } }));
    expect(updated.isPersonalAccount).toBe(true);
    expect(updated.name).toBe(nextName);
    cleanups.push({
      what: "personal account name",
      run: async () => client.PATCH("/api/v1/users/me/personal-account", { body: { name: previousName } }),
    });
  });

  it("refuses personal account deletion when confirm email does not match", async () => {
    const error = await failure(async () =>
      unwrap(
        await client.DELETE("/api/v1/users/me/personal-account", {
          body: { confirmEmail: "not-the-signed-in-email@example.test" },
        }),
      ),
    );
    expect(error.status).toBeGreaterThanOrEqual(400);
    expect(error.status).toBeLessThan(500);
  });

  it("updates the signed-in user's personal account picture URL", async () => {
    const pictureUrl = "https://example.test/avatar-contract.png";
    const updated = unwrap(await client.PATCH("/api/v1/users/me/personal-account", { body: { pictureUrl } }));
    expect(updated.pictureUrl).toBe(pictureUrl);
    cleanups.push({
      what: "personal account picture",
      run: async () => client.PATCH("/api/v1/users/me/personal-account", { body: { pictureUrl: "" } }),
    });
  });

  it("answers an unknown model with a ControlApiError", async () => {
    const error = await failure(async () =>
      unwrap(await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: { accountId: account, modelId: "00000000-0000-0000-0000-000000000000" } } })),
    );
    expect(error.status).toBe(404);
    expect(error.grpcCodeName).toBe("NOT_FOUND");
    expect(error.isVersionConflict).toBe(false);
  });
});

describe("models", () => {
  const spec = (name: string) => ({ name, provider: "openai", providerModelId: "gpt-4.1", authStrategy: "api_key" });

  it("creates, updates with a version, refuses a stale version, pages, archives and deletes", async () => {
    const path = { accountId: account };
    const created = [];
    for (let i = 0; i < 3; i++) {
      const model = unwrap(await client.POST("/api/v1/accounts/{accountId}/models", { params: { path }, body: { spec: spec(unique("model")) } }));
      expect(model.id).toBeTruthy();
      expect(model.version).toBe(1);
      expect(model.versionId).toBeTruthy();
      cleanups.push({
        what: `model ${model.id}`,
        run: () => client.DELETE("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: { ...path, modelId: model.id ?? "" }, query: lockQuery(versionLock({ force: true })) } }),
      });
      created.push(model);
    }
    const first = created[0]!;
    const modelPath = { ...path, modelId: first.id ?? "" };

    const renamed = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/models/{modelId}", {
        params: { path: modelPath },
        body: { spec: { ...spec(`${first.name}-b`), providerModelId: "gpt-4.1-mini" }, ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(renamed.version).toBe(2);
    expect(renamed.providerModelId).toBe("gpt-4.1-mini");

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/models/{modelId}", {
          params: { path: modelPath },
          body: { spec: spec(`${first.name}-c`), expectedVersion: 1 },
        }),
      ),
    );
    expect(stale.status).toBe(409);
    expect(stale.grpcCodeName).toBe("ABORTED");
    expect(stale.isVersionConflict).toBe(true);

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/models", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      1,
    );
    expect(pages.length).toBeGreaterThanOrEqual(3);
    expect(pages.every((page) => (page.models ?? []).length <= 1)).toBe(true);
    expect(pages.flatMap((page) => (page.models ?? []).map((model) => model.id)).sort()).toEqual(created.map((model) => model.id).sort());

    const archived = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/models/{modelId}:archive", { params: { path: modelPath, query: lockQuery(versionLock({ expectedVersion: 2 })) } }),
    );
    expect(archived.isActive).toBe(false);
    const visible = unwrap(await client.GET("/api/v1/accounts/{accountId}/models", { params: { path, query: { pageSize: 100 } } })).models ?? [];
    expect(visible.map((model) => model.id)).not.toContain(first.id);
    const all = unwrap(await client.GET("/api/v1/accounts/{accountId}/models", { params: { path, query: { pageSize: 100, includeArchived: true } } })).models ?? [];
    expect(all.map((model) => model.id)).toContain(first.id);

    const current = unwrap(await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: modelPath } }));
    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: modelPath, query: lockQuery(versionLock({ expectedVersion: current.version ?? 0 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: modelPath } })));
    expect(gone.status).toBe(404);
  });
});

describe("prompts", () => {
  const spec = (name: string, content = `Hello from ${name}`) => ({
    name, description: "", promptType: "chat", scope: "team", content, args: [], features: {},
  });

  it("creates, updates with a version, refuses a stale version, pages and deletes", async () => {
    const path = { accountId: account };
    const created = [];
    for (let i = 0; i < 3; i++) {
      const saved = unwrap(await client.POST("/api/v1/accounts/{accountId}/prompts", { params: { path }, body: { spec: spec(unique("prompt")) } }));
      const prompt = saved.prompt!;
      expect(prompt.id).toBeTruthy();
      expect(prompt.version).toBe(1);
      cleanups.push({
        what: `prompt ${prompt.id}`,
        run: () => client.DELETE("/api/v1/accounts/{accountId}/prompts/{promptId}", { params: { path: { ...path, promptId: prompt.id ?? "" }, query: { force: true } } }),
      });
      created.push(prompt);
    }
    const first = created[0]!;
    const promptPath = { ...path, promptId: first.id ?? "" };

    const updated = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/prompts/{promptId}", {
        params: { path: promptPath },
        body: { spec: spec(first.name ?? "", "Changed content"), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    ).prompt!;
    expect(updated.version).toBe(2);
    expect(updated.content).toBe("Changed content");
    expect(updated.versionCount).toBe(2);

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/prompts/{promptId}", {
          params: { path: promptPath },
          body: { spec: spec(first.name ?? "", "Stale"), expectedVersion: 1 },
        }),
      ),
    );
    expect(stale.isVersionConflict).toBe(true);
    expect(stale.status).toBe(409);

    const versions = unwrap(await client.GET("/api/v1/accounts/{accountId}/prompts/{promptId}/versions", { params: { path: promptPath } })).versions ?? [];
    expect(versions.map((version) => version.version).sort()).toEqual([1, 2]);

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/prompts", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      2,
    );
    expect(pages.length).toBeGreaterThanOrEqual(2);
    expect(pages.flatMap((page) => (page.prompts ?? []).map((prompt) => prompt.id)).sort()).toEqual(created.map((prompt) => prompt.id).sort());

    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/prompts/{promptId}", { params: { path: promptPath, query: lockQuery(versionLock({ expectedVersion: 2 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/prompts/{promptId}", { params: { path: promptPath } })));
    expect(gone.status).toBe(404);
  });
});

describe("skills", () => {
  const spec = (name: string, instructions = `Help with ${name}`) => ({
    name,
    description: `Description of the skill that is called ${name.length} characters long`,
    scope: "team",
    instructions,
    modality: "text",
    channels: ["web"],
    examples: ["one", "two", "three", "four", "five"],
    features: {},
    toolIds: [],
  });

  it("creates, updates with a version, refuses a stale version, pages and deletes", async () => {
    const path = { accountId: account };
    const created = [];
    for (let i = 0; i < 3; i++) {
      const skill = unwrap(await client.POST("/api/v1/accounts/{accountId}/skills", { params: { path }, body: { spec: spec(unique("skill")) } }));
      expect(skill.id).toBeTruthy();
      expect(skill.version).toBe(1);
      cleanups.push({
        what: `skill ${skill.id}`,
        run: () => client.DELETE("/api/v1/accounts/{accountId}/skills/{skillId}", { params: { path: { ...path, skillId: skill.id ?? "" }, query: { force: true } } }),
      });
      created.push(skill);
    }
    const first = created[0]!;
    const skillPath = { ...path, skillId: first.id ?? "" };

    const updated = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/skills/{skillId}", {
        params: { path: skillPath },
        body: { spec: spec(first.name ?? "", "Changed instructions"), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(updated.version).toBe(2);
    expect(updated.instructions).toBe("Changed instructions");

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/skills/{skillId}", {
          params: { path: skillPath },
          body: { spec: spec(first.name ?? "", "Stale"), expectedVersion: 1 },
        }),
      ),
    );
    expect(stale.isVersionConflict).toBe(true);

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/skills", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      2,
    );
    expect(pages.length).toBeGreaterThanOrEqual(2);
    expect(pages.flatMap((page) => (page.skills ?? []).map((skill) => skill.id)).sort()).toEqual(created.map((skill) => skill.id).sort());

    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/skills/{skillId}", { params: { path: skillPath, query: lockQuery(versionLock({ expectedVersion: 2 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/skills/{skillId}", { params: { path: skillPath } })));
    expect(gone.status).toBe(404);
  });
});

describe("mcp_servers", () => {
  // Only transport, authType, authConfig and forwardUserToken make a new version of a server; a title does not.
  const spec = (name: string, forwardUserToken = false) => ({ name, transport: "streamable_http", authType: "none", forwardUserToken });
  const initialBinding = { environment: "all", url: "http://localhost:3030/mcp" };

  it("creates, updates with a version, refuses a stale version, pages, archives and deletes", async () => {
    const path = { accountId: account };
    const created = [];
    for (let i = 0; i < 3; i++) {
      const server = unwrap(await client.POST("/api/v1/accounts/{accountId}/mcp-servers", { params: { path }, body: { spec: spec(unique("mcp")), initialBinding } }));
      expect(server.id).toBeTruthy();
      expect(server.version).toBe(1);
      cleanups.push({
        what: `MCP server ${server.id}`,
        run: () => client.DELETE("/api/v1/accounts/{accountId}/mcp-servers/{serverId}", { params: { path: { ...path, serverId: server.id ?? "" }, query: { force: true } } }),
      });
      created.push(server);
    }
    const first = created[0]!;
    const serverPath = { ...path, serverId: first.id ?? "" };

    const binding = unwrap(await client.GET("/api/v1/accounts/{accountId}/mcp-servers/{serverId}/bindings/{environment}", { params: { path: { ...serverPath, environment: "all" } } }));
    expect(binding.url).toBe(initialBinding.url);

    const updated = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/mcp-servers/{serverId}", {
        params: { path: serverPath },
        body: { spec: spec(first.name ?? "", true), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(updated.version).toBe(2);
    expect(updated.forwardUserToken).toBe(true);

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/mcp-servers/{serverId}", {
          params: { path: serverPath },
          body: { spec: spec(first.name ?? "", false), expectedVersion: 1 },
        }),
      ),
    );
    expect(stale.isVersionConflict).toBe(true);

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/mcp-servers", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      1,
    );
    expect(pages.length).toBeGreaterThanOrEqual(3);
    expect(pages.flatMap((page) => (page.servers ?? []).map((server) => server.id)).sort()).toEqual(created.map((server) => server.id).sort());

    const archived = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/mcp-servers/{serverId}:archive", { params: { path: serverPath, query: lockQuery(versionLock({ expectedVersion: 2 })) } }),
    );
    expect(archived.archivedAt).toBeTruthy();

    const current = unwrap(await client.GET("/api/v1/accounts/{accountId}/mcp-servers/{serverId}", { params: { path: serverPath } }));
    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/mcp-servers/{serverId}", { params: { path: serverPath, query: lockQuery(versionLock({ expectedVersion: current.version ?? 0 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/mcp-servers/{serverId}", { params: { path: serverPath } })));
    expect(gone.status).toBe(404);
  });
});

describe("platform (agents)", () => {
  it("creates agents that pin a model and a prompt, updates with a version, refuses a stale one, pages and deletes", async () => {
    const path = { accountId: account };
    const model = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/models", { params: { path }, body: { spec: { name: unique("agent-model"), provider: "openai", providerModelId: "gpt-4.1", authStrategy: "api_key" } } }),
    );
    cleanups.push({ what: `model ${model.id}`, run: () => client.DELETE("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: { ...path, modelId: model.id ?? "" }, query: { force: true } } }) });
    const prompt = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/prompts", {
        params: { path },
        body: { spec: { name: unique("agent-prompt"), description: "", promptType: "completion", scope: "team", content: "You are a helpful assistant.", args: [], features: {} } },
      }),
    ).prompt!;
    cleanups.push({ what: `prompt ${prompt.id}`, run: () => client.DELETE("/api/v1/accounts/{accountId}/prompts/{promptId}", { params: { path: { ...path, promptId: prompt.id ?? "" }, query: { force: true } } }) });
    const pins = { modelVersionId: model.versionId ?? "", promptVersionId: prompt.versionId ?? "" };
    expect(pins.modelVersionId).not.toBe("");
    expect(pins.promptVersionId).not.toBe("");

    const created = [];
    for (let i = 0; i < 3; i++) {
      const made = unwrap(
        await client.POST("/api/v1/accounts/{accountId}/agents", {
          params: { path },
          body: { name: unique("agent"), description: "Created by the SDK contract test", category: "testing", scope: "team", spec: pins },
        }),
      );
      const agent = made.agent!;
      expect(agent.id).toBeTruthy();
      expect(made.draft?.spec?.modelVersionId).toBe(pins.modelVersionId);
      cleanups.push({
        what: `agent ${agent.id}`,
        run: () => client.DELETE("/api/v1/accounts/{accountId}/agents/{agentId}", { params: { path: { ...path, agentId: agent.id ?? "" }, query: { force: true } } }),
      });
      created.push(made);
    }
    const first = created[0]!.agent!;
    const agentPath = { ...path, agentId: first.id ?? "" };

    const revision = created[0]!.draft?.revision ?? "0";
    const version = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/agents/{agentId}/releases", { params: { path: agentPath }, body: { expectedRevision: revision } }),
    );
    expect(version.number).toBe(1);

    // int64 on the wire: no request int64 is echoed back in a success response, so the request side is checked through the
    // error that echoes it. expectedRevision is above 2^53 (not a safe JS integer); the draft is at a small revision, so
    // the call is refused with 409 and the message and the ErrorInfo metadata hold the attempted value exactly
    // (agents.go %d, platformapi.go conflictStatus). The response side is only checked for its type (a string), at a
    // revision far below 2^53: a value above 2^53 in a success response is NOT exercised.
    const huge = "9007199254740993";
    expect(Number.isSafeInteger(Number(huge))).toBe(false);
    const hugeConflict = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/agents/{agentId}/draft", {
          params: { path: agentPath },
          body: { expectedRevision: huge, spec: { ...pins, temperature: 0.3 } },
        }),
      ),
    );
    expect(hugeConflict.status).toBe(409);
    expect(hugeConflict.isVersionConflict).toBe(true);
    expect(hugeConflict.errorInfo?.metadata?.["attempted_version"]).toBe(huge);
    expect(hugeConflict.message).toContain(huge);
    expect(typeof created[0]!.draft?.revision).toBe("string");
    const draftNow = unwrap(await client.GET("/api/v1/accounts/{accountId}/agents/{agentId}/draft", { params: { path: agentPath } }));
    expect(typeof draftNow.revision).toBe("string");

    // Creating the version moved the version of the agent, so the version the create answered with is stale now.
    const current = unwrap(await client.GET("/api/v1/accounts/{accountId}/agents/{agentId}", { params: { path: agentPath } }));
    expect(current.version).toBeGreaterThan(first.version ?? 0);
    const renamed = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/agents/{agentId}", {
        params: { path: agentPath },
        body: { name: `${first.name}-b`, description: "Changed", category: "testing", ...lockBody(versionLock({ expectedVersion: current.version ?? 0 })) },
      }),
    );
    expect(renamed.name).toBe(`${first.name}-b`);
    expect(renamed.description).toBe("Changed");

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/agents/{agentId}", {
          params: { path: agentPath },
          body: { name: `${first.name}-c`, description: "Stale", category: "testing", expectedVersion: first.version ?? 0 },
        }),
      ),
    );
    expect(stale.isVersionConflict).toBe(true);
    expect(stale.status).toBe(409);

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/agents", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      1,
    );
    expect(pages.length).toBeGreaterThanOrEqual(3);
    expect(pages.flatMap((page) => (page.agents ?? []).map((agent) => agent.id)).sort()).toEqual(created.map((made) => made.agent?.id).sort());

    const latest = unwrap(await client.GET("/api/v1/accounts/{accountId}/agents/{agentId}", { params: { path: agentPath } }));
    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/agents/{agentId}", { params: { path: agentPath, query: lockQuery(versionLock({ expectedVersion: latest.version ?? 0 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/agents/{agentId}", { params: { path: agentPath } })));
    expect(gone.status).toBe(404);
  });

  it("refuses to delete a model that an agent release pins, even with force (FAILED_PRECONDITION)", async () => {
    const path = { accountId: account };
    const model = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/models", { params: { path }, body: { spec: { name: unique("pinned-model"), provider: "openai", providerModelId: "gpt-4.1", authStrategy: "api_key" } } }),
    );
    // Cleanups run newest first: the agent (and its releases) goes before the model.
    cleanups.push({ what: `model ${model.id}`, run: () => client.DELETE("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: { ...path, modelId: model.id ?? "" }, query: { force: true } } }) });
    const made = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/agents", {
        params: { path },
        body: { name: unique("pinning-agent"), description: "Pins a model", category: "testing", scope: "team", spec: { modelVersionId: model.versionId ?? "" } },
      }),
    );
    const agentId = made.agent?.id ?? "";
    expect(agentId).not.toBe("");
    cleanups.push({ what: `agent ${agentId}`, run: () => client.DELETE("/api/v1/accounts/{accountId}/agents/{agentId}", { params: { path: { ...path, agentId }, query: { force: true } } }) });
    const version = unwrap(
      await client.POST("/api/v1/accounts/{accountId}/agents/{agentId}/releases", { params: { path: { ...path, agentId } }, body: { expectedRevision: made.draft?.revision ?? "0" } }),
    );
    expect(version.number).toBe(1);

    const refused = await failure(async () =>
      unwrap(await client.DELETE("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: { ...path, modelId: model.id ?? "" }, query: { force: true } } })),
    );
    expect(refused.status).toBe(400);
    expect(refused.grpcCode).toBe(9);
    expect(refused.grpcCodeName).toBe("FAILED_PRECONDITION");
    expect(refused.isVersionConflict).toBe(false);
    // The model is still there.
    expect(unwrap(await client.GET("/api/v1/accounts/{accountId}/models/{modelId}", { params: { path: { ...path, modelId: model.id ?? "" } } })).id).toBe(model.id);
  });

  it("lists the fleets", async () => {
    const fleets = unwrap(await client.GET("/api/v1/fleets"));
    expect(Array.isArray(fleets.fleets ?? [])).toBe(true);
  });
});

describe("personas", () => {
  const spec = (name: string, tone = "Polite") => ({
    name, description: `Persona ${name}`, scope: "team", language: "English", tone, traits: ["patient"], speech: { style: "casual", pauseMs: 200 },
  });

  const create = async (name: string) => {
    const path = { accountId: account };
    const persona = unwrap(await client.POST("/api/v1/accounts/{accountId}/personas", { params: { path }, body: { spec: spec(name) } }));
    cleanups.push({
      what: `persona ${persona.id}`,
      run: () => client.DELETE("/api/v1/accounts/{accountId}/personas/{personaId}", { params: { path: { ...path, personaId: persona.id ?? "" }, query: { force: true } } }),
    });
    return persona;
  };

  it("creates, gets, pages, updates with a version, refuses a stale version, duplicates and deletes", async () => {
    const path = { accountId: account };
    const created = [];
    for (let i = 0; i < 3; i++) {
      const persona = await create(unique("persona"));
      expect(persona.id).toBeTruthy();
      expect(persona.version).toBe(1);
      created.push(persona);
    }
    const first = created[0]!;
    const personaPath = { ...path, personaId: first.id ?? "" };

    const fetched = unwrap(await client.GET("/api/v1/accounts/{accountId}/personas/{personaId}", { params: { path: personaPath } }));
    expect(fetched.name).toBe(first.name);
    expect(fetched.traits).toEqual(["patient"]);
    expect(fetched.speech?.pauseMs).toBe(200);

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/personas", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      1,
    );
    expect(pages.length).toBeGreaterThanOrEqual(3);
    expect(pages.every((page) => (page.personas ?? []).length <= 1)).toBe(true);
    expect(pages.flatMap((page) => (page.personas ?? []).map((persona) => persona.id)).sort()).toEqual(created.map((persona) => persona.id).sort());

    const updated = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/personas/{personaId}", {
        params: { path: personaPath },
        body: { spec: spec(first.name ?? "", "Direct"), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(updated.version).toBe(2);
    expect(updated.tone).toBe("Direct");

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/personas/{personaId}", {
          params: { path: personaPath },
          body: { spec: spec(first.name ?? "", "Professional"), expectedVersion: 1 },
        }),
      ),
    );
    expect(stale.status).toBe(409);
    expect(stale.isVersionConflict).toBe(true);

    const copy = unwrap(await client.POST("/api/v1/accounts/{accountId}/personas/{personaId}:duplicate", { params: { path: personaPath } }));
    cleanups.push({
      what: `persona ${copy.id}`,
      run: () => client.DELETE("/api/v1/accounts/{accountId}/personas/{personaId}", { params: { path: { ...path, personaId: copy.id ?? "" }, query: { force: true } } }),
    });
    expect(copy.id).not.toBe(first.id);
    expect(copy.name).toBe(`${first.name}-copy`);
    expect(copy.tone).toBe("Direct");
    expect(copy.version).toBe(1);

    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/personas/{personaId}", { params: { path: personaPath, query: lockQuery(versionLock({ expectedVersion: 2 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/personas/{personaId}", { params: { path: personaPath } })));
    expect(gone.status).toBe(404);
  });

  it("keeps the version on a no-op update", async () => {
    const name = unique("persona-noop");
    const persona = await create(name);
    const personaPath = { accountId: account, personaId: persona.id ?? "" };
    const saved = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/personas/{personaId}", {
        params: { path: personaPath },
        body: { spec: spec(name), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(saved.version).toBe(1);
  });
});

describe("mock users", () => {
  const spec = (name: string, description = `Mock user ${name}`) => ({ name, description, userId: `${name}-id`, actorKind: "customer", scope: "team" });

  const create = async (name: string) => {
    const path = { accountId: account };
    const user = unwrap(await client.POST("/api/v1/accounts/{accountId}/mock-users", { params: { path }, body: { spec: spec(name) } }));
    cleanups.push({
      what: `mock user ${user.id}`,
      run: () => client.DELETE("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", { params: { path: { ...path, mockUserId: user.id ?? "" }, query: { force: true } } }),
    });
    return user;
  };

  it("creates, gets, pages, updates with a version, refuses a stale version, duplicates and deletes", async () => {
    const path = { accountId: account };
    const created = [];
    for (let i = 0; i < 3; i++) {
      const user = await create(unique("mock-user"));
      expect(user.id).toBeTruthy();
      expect(user.version).toBe(1);
      created.push(user);
    }
    const first = created[0]!;
    const userPath = { ...path, mockUserId: first.id ?? "" };

    const fetched = unwrap(await client.GET("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", { params: { path: userPath } }));
    expect(fetched.userId).toBe(`${first.name}-id`);
    expect(fetched.actorKind).toBe("customer");

    const pages = await pagesOf(
      async (request) =>
        unwrap(await client.GET("/api/v1/accounts/{accountId}/mock-users", { params: { path, query: { pageSize: request.pageSize, pageToken: request.pageToken } } })),
      1,
    );
    expect(pages.length).toBeGreaterThanOrEqual(3);
    expect(pages.every((page) => (page.mockUsers ?? []).length <= 1)).toBe(true);
    expect(pages.flatMap((page) => (page.mockUsers ?? []).map((user) => user.id)).sort()).toEqual(created.map((user) => user.id).sort());

    const updated = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", {
        params: { path: userPath },
        body: { spec: spec(first.name ?? "", "Changed"), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(updated.version).toBe(2);
    expect(updated.description).toBe("Changed");

    const stale = await failure(async () =>
      unwrap(
        await client.PUT("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", {
          params: { path: userPath },
          body: { spec: spec(first.name ?? "", "Stale"), expectedVersion: 1 },
        }),
      ),
    );
    expect(stale.status).toBe(409);
    expect(stale.isVersionConflict).toBe(true);

    const copy = unwrap(await client.POST("/api/v1/accounts/{accountId}/mock-users/{mockUserId}:duplicate", { params: { path: userPath } }));
    cleanups.push({
      what: `mock user ${copy.id}`,
      run: () => client.DELETE("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", { params: { path: { ...path, mockUserId: copy.id ?? "" }, query: { force: true } } }),
    });
    expect(copy.id).not.toBe(first.id);
    expect(copy.name).toBe(`${first.name}-copy`);
    expect(copy.userId).toBe(`${first.name}-id-copy`);
    expect(copy.version).toBe(1);

    unwrap(await client.DELETE("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", { params: { path: userPath, query: lockQuery(versionLock({ expectedVersion: 2 })) } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", { params: { path: userPath } })));
    expect(gone.status).toBe(404);
  });

  it("keeps the version on a no-op update", async () => {
    const name = unique("mock-user-noop");
    const user = await create(name);
    const userPath = { accountId: account, mockUserId: user.id ?? "" };
    const saved = unwrap(
      await client.PUT("/api/v1/accounts/{accountId}/mock-users/{mockUserId}", {
        params: { path: userPath },
        body: { spec: spec(name), ...lockBody(versionLock({ expectedVersion: 1 })) },
      }),
    );
    expect(saved.version).toBe(1);
  });
});

describe("PlatformAdmin", () => {
  it("knows the user is a platform admin and lists accounts", async () => {
    expect(unwrap(await client.GET("/api/v1/admin/status")).isPlatformAdmin).toBe(true);
    const listed = unwrap(await client.GET("/api/v1/admin/accounts", { params: { query: { query: `-${run}-`, pageSize: 50 } } }));
    expect((listed.accounts ?? []).map((candidate) => candidate.id)).toContain(account);
  });

  it("creates a team account and deletes it with its slug", async () => {
    const name = unique("admin-account");
    const created = unwrap(await client.POST("/api/v1/admin/accounts", { body: { name, slug: name, ownerEmail: email } }));
    expect(created.id).toBeTruthy();
    expect(created.slug).toBe(name);
    const id = created.id ?? "";
    const fetched = unwrap(await client.GET("/api/v1/admin/accounts/{accountId}", { params: { path: { accountId: id } } }));
    expect(fetched.account?.id).toBe(id);
    unwrap(await client.DELETE("/api/v1/admin/accounts/{accountId}", { params: { path: { accountId: id }, query: { confirmSlug: name } } }));
    const gone = await failure(async () => unwrap(await client.GET("/api/v1/admin/accounts/{accountId}", { params: { path: { accountId: id } } })));
    expect(gone.status).toBe(404);
  });

  it("deletes the account of the test once the tests have deleted what they created", async () => {
    await runCleanups(true);
    const accounts = unwrap(await client.GET("/api/v1/accounts")).accounts ?? [];
    const slug = accounts.find((candidate) => candidate.id === account)?.slug ?? "";
    expect(slug).not.toBe("");
    unwrap(await client.DELETE("/api/v1/admin/accounts/{accountId}", { params: { path: { accountId: account }, query: { confirmSlug: slug } } }));
    const left = unwrap(await client.GET("/api/v1/accounts")).accounts ?? [];
    expect(left.map((candidate) => candidate.id)).not.toContain(account);
  });
});
