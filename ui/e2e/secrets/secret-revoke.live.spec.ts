// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIResponse, type Page, type Response, expect } from "@playwright/test";

import { mcpApi } from "../mcp/support/mcp-api";
import { test } from "../support/member-session";
import { addMember, controlApi, removeMember, revocationCount, seedSecretVersions, sql, unique } from "../support/stack";

// Revoking a fleet secret version from the model page and the MCP server page, against the real stack
// (robotelos/robotelos#332). The UI stack has no fleet agent, so a revoked version stays PENDING: the test asserts that and
// that it equals the API's read, and never waits for REVOKED. The fleet and the version records are seeded in the database
// (an intake grant would write them); each credential is a clearly fake marker stored through the credential intake, which
// keeps it sealed. The spec works in a fresh account of its own and ends the membership it gives, so no other spec sees it.
test.describe.configure({ mode: "serial" });

const marker = `sk-e2e-fake-credential-${unique()}`;
const mcpMarker = `sk-e2e-fake-mcp-credential-${unique()}`;
const SAM = "sam@example.test";
let accountId = "";
let modelId = "";
let versions: Record<string, string> = {};

/** Records the body of every /api response the page receives; `bodies()` waits until each one has been read. */
function recordApiBodies(page: Page): { bodies: () => Promise<string[]> } {
  const reads: Promise<string | undefined>[] = [];
  page.on("response", (response: Response) => {
    if (new URL(response.url()).pathname.startsWith("/api/")) reads.push(response.text().catch(() => undefined));
  });
  return { bodies: async () => (await Promise.all(reads)).filter((t): t is string => t !== undefined) };
}

/**
 * A refusal by the Control API: 403 with the gateway's status body, code 7 (PERMISSION_DENIED). The Next.js proxy's own
 * refusal of a cross-origin write is also a 403, but with `{error: "cross_origin_request"}`, so the body tells them apart.
 */
async function expectPermissionDenied(response: Response | APIResponse) {
  expect(response.status()).toBe(403);
  const body = (await response.json()) as { code?: number; error?: string };
  expect(body.error).toBeUndefined();
  expect(body.code).toBe(7);
}

const row = (page: Page, environment: string) => page.locator(`[data-test="secret-version"][data-environment="${environment}"]`);

test.beforeAll(async ({ request, baseURL }) => {
  const api = controlApi(request, baseURL!);
  accountId = await api.freshProject("secret-revoke");
  const model = await api.seedModel(accountId, `secret-revoke-${unique()}`, { credential: marker });
  modelId = model.id;
  expect(model.secretRef).toBe(`secret://models/${model.id}`);
  versions = seedSecretVersions(accountId, model.secretRef!, ["dev", "prod"]);
});

test("a member who manages models revokes a version after confirming, and the page shows the state the API reads", async ({ page, request }) => {
  const recorded = recordApiBodies(page);
  await page.goto(`/workspace/${accountId}/models/${modelId}`);
  await expect(row(page, "dev")).toHaveAttribute("data-state", "GRANTED");
  await expect(row(page, "prod")).toHaveAttribute("data-state", "GRANTED");

  await row(page, "dev").getByRole("button", { name: /Revoke version/ }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toBeVisible();
  // The safe answer holds the focus.
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
  const revoked = page.waitForResponse((r) => r.url().endsWith(`/versions/${versions.dev}:revoke`));
  await dialog.getByRole("button", { name: "Revoke" }).click();
  const response = await revoked;
  expect(response.status()).toBe(200);
  const revokeBody = await response.text();

  await expect(row(page, "dev")).toHaveAttribute("data-state", "PENDING");
  await expect(row(page, "dev").getByTestId("secret-version-state")).toHaveText("PENDING");
  await expect(row(page, "prod")).toHaveAttribute("data-state", "GRANTED");

  // The page shows what the API reads (and what `robotelos get secret` prints), per environment.
  const read = await request.get(`/api/v1/accounts/${accountId}/secrets/${modelId}`);
  expect(read.ok()).toBe(true);
  const secret = (await read.json()) as { versions: { versionId: string; environment: string; state: string }[] };
  const state = (environment: string) => secret.versions.find((v) => v.environment === environment)?.state;
  expect(state("dev")).toBe("SECRET_VERSION_STATE_PENDING");
  expect(state("prod")).toBe("SECRET_VERSION_STATE_GRANTED");
  expect(revocationCount(accountId, versions.dev)).toBe(1);

  // No value anywhere: not in the page, its HTML, the revoke response, any API response or the audit record.
  expect(await page.locator("body").innerText()).not.toContain(marker);
  expect(await page.content()).not.toContain(marker);
  expect(revokeBody).not.toContain(marker);
  const bodies = await recorded.bodies();
  expect(bodies.length).toBeGreaterThan(0);
  for (const body of bodies) expect(body).not.toContain(marker);
  const audit = sql(`SELECT count(*) FROM audit_events WHERE account_id = '${accountId}' AND action = 'secret.revoke' AND resource_id = 'secret://models/${modelId}'`);
  expect(Number(audit)).toBe(1);
  expect(sql(`SELECT count(*) FROM audit_events WHERE detail::text LIKE '%${marker}%'`)).toBe("0");
});

test("the MCP server page shows the versions of its binding's credential, and a revoke there shows the state the API reads", async ({ page, request, baseURL }) => {
  const mcp = mcpApi(request, baseURL!);
  const server = await mcp.create(accountId, `secret-revoke-${unique()}`, { authType: "api_key", authConfig: { header: "X-Api-Key" } });
  const binding = await mcp.setSecret(accountId, server.id, mcpMarker);
  expect(binding.hasCredential).toBe(true);
  const bindingId = binding.id;
  // The credential of a binding is a fleet secret whose id is the binding id.
  expect(binding.secretRef).toBe(`secret://mcp-bindings/${bindingId}`);
  const mcpVersions = seedSecretVersions(accountId, binding.secretRef!, ["dev", "prod"]);

  const recorded = recordApiBodies(page);
  await page.goto(`/workspace/${accountId}/mcp/servers/${server.id}`);
  // The card is mounted for the binding, under the binding's label.
  const list = page.locator(`[data-test="secret-version-list"][data-secret="${bindingId}"]`);
  await expect(list).toBeVisible();
  await expect(list.getByRole("heading", { name: "Binding: all environments" })).toBeVisible();
  const mcpRow = (environment: string) => list.locator(`[data-test="secret-version"][data-environment="${environment}"]`);
  await expect(mcpRow("dev")).toHaveAttribute("data-state", "GRANTED");
  await expect(mcpRow("prod")).toHaveAttribute("data-state", "GRANTED");

  await mcpRow("dev").getByRole("button", { name: /Revoke version/ }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText(`Version ${mcpVersions.dev} in dev`);
  const revoked = page.waitForResponse((r) => r.url().endsWith(`/secrets/${bindingId}/versions/${mcpVersions.dev}:revoke`));
  await dialog.getByRole("button", { name: "Revoke" }).click();
  const response = await revoked;
  expect(response.status()).toBe(200);
  const revokeBody = await response.text();

  await expect(mcpRow("dev")).toHaveAttribute("data-state", "PENDING");
  await expect(mcpRow("dev").getByTestId("secret-version-state")).toHaveText("PENDING");
  await expect(mcpRow("prod")).toHaveAttribute("data-state", "GRANTED");

  const read = await request.get(`/api/v1/accounts/${accountId}/secrets/${bindingId}`);
  expect(read.ok()).toBe(true);
  const secret = (await read.json()) as { versions: { versionId: string; environment: string; state: string }[] };
  const state = (environment: string) => secret.versions.find((v) => v.environment === environment)?.state;
  expect(state("dev")).toBe("SECRET_VERSION_STATE_PENDING");
  expect(state("prod")).toBe("SECRET_VERSION_STATE_GRANTED");
  expect(revocationCount(accountId, mcpVersions.dev)).toBe(1);

  expect(await page.locator("body").innerText()).not.toContain(mcpMarker);
  expect(await page.content()).not.toContain(mcpMarker);
  expect(revokeBody).not.toContain(mcpMarker);
  const bodies = await recorded.bodies();
  expect(bodies.length).toBeGreaterThan(0);
  for (const body of bodies) expect(body).not.toContain(mcpMarker);
  expect(sql(`SELECT count(*) FROM audit_events WHERE detail::text LIKE '%${mcpMarker}%'`)).toBe("0");
});

test.describe("a member without the manage permission", () => {
  // Signed in as sam@example.test (the fixture signs Sam in; the global setup signs in the owner only).
  test("is refused by the server, through the page and through the API, and no revocation is written", async ({ memberContext, baseURL }) => {
    const page = await memberContext.newPage();
    addMember(accountId, SAM, "developer"); // reads models, does not manage them
    try {
      await page.goto(`/workspace/${accountId}/models/${modelId}`);
      await expect(row(page, "prod")).toHaveAttribute("data-state", "GRANTED");

      // The button is there for every member: the server decides.
      await row(page, "prod").getByRole("button", { name: /Revoke version/ }).click();
      const dialog = page.getByRole("alertdialog");
      await expect(dialog).toContainText(`Version ${versions.prod} in prod`);
      const refused = page.waitForResponse((r) => r.url().endsWith(`/versions/${versions.prod}:revoke`));
      await dialog.getByRole("button", { name: "Revoke" }).click();
      await expectPermissionDenied(await refused);
      // The refusal is shown in the dialog and names the missing permission.
      const error = dialog.getByTestId("secret-revoke-error");
      await expect(error).toBeVisible();
      await expect(error).toContainText("the manage permission of the resource is missing");

      // Cancel drops the refusal: reopening the dialog shows no old error.
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await expect(dialog).toBeHidden();
      await expect(page.getByTestId("secret-revoke-error")).toHaveCount(0);
      await row(page, "prod").getByRole("button", { name: /Revoke version/ }).click();
      await expect(dialog).toBeVisible();
      await expect(page.getByTestId("secret-revoke-error")).toHaveCount(0);
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await expect(row(page, "prod")).toHaveAttribute("data-state", "GRANTED");

      const direct = await memberContext.request.post(`/api/v1/accounts/${accountId}/secrets/${modelId}/versions/${versions.prod}:revoke`, {
        headers: { origin: baseURL!, "content-type": "application/json" }, data: {},
      });
      await expectPermissionDenied(direct);
      expect(await direct.text()).not.toContain(marker);
      expect(revocationCount(accountId, versions.prod)).toBe(0);
    } finally {
      removeMember(accountId, SAM);
    }
  });
});
