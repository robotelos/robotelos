// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { MCP_MOCK_URL, mcpApi } from "./support/mcp-api";
import { skillsApi } from "../skills/support/skills-api";
import { controlApi, gotoHydrated, unique } from "../support/stack";

// The MCP server pages against the real stack: the real login, the Go control plane, PostgreSQL with row level
// security and the mock MCP server (runtime/cmd/mcpmock) that the control plane really calls. The CRUD
// tests (mcp-servers-crud.live.spec.ts and beside) cover the create, update, delete and tools paths; what they do
// not check is here: sync and health from the list, running a tool with and without a confirmation, what the
// user is told when the API refuses, the stale save, a server that skills use, and the tool selection of a skill.
test.use({ testIdAttribute: "data-testid" }); // this page marks its elements data-testid; the shared config says data-test
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user


let api: ReturnType<typeof controlApi>;
let mcp: ReturnType<typeof mcpApi>;
let skills: ReturnType<typeof skillsApi>;
let accountId: string;
let mcpPath: string;

test.beforeEach(async ({ request, baseURL }) => {
  api = controlApi(request, baseURL!);
  mcp = mcpApi(request, baseURL!);
  skills = skillsApi(request, baseURL!);
  accountId = await api.freshProject("mcp");
  mcpPath = `/workspace/${accountId}/mcp`;
});

const rowButtons = "tbody tr button";

async function openRowMenu(page: Page, item: RegExp | string) {
  await page.locator("tbody tr").first().getByRole("button", { name: /^Actions$/ }).click();
  await page.getByRole("menuitem", { name: item }).click();
}

test("sync and health checks run from the list and are recorded", async ({ page }) => {
  const name = `sync-${unique()}`;
  const created = await mcp.create(accountId, name);
  expect(created.toolCount ?? 0).toBe(0);

  await gotoHydrated(page, `${mcpPath}?tab=servers&query=${name}`, rowButtons);
  await openRowMenu(page, /^Sync Tools$/);
  await expect(page.getByText(/Tools synced/i).first()).toBeVisible();
  await expect.poll(async () => (await mcp.get(accountId, created.id)).toolCount).toBe(6);

  await openRowMenu(page, /^Check health$/);
  await expect(page.getByText(/Health checked: healthy/i).first()).toBeVisible();
  expect((await mcp.binding(accountId, created.id)).status).toBe("healthy"); // the health is recorded on the binding
});

test("the tools tab lists the synced tools with their approval, filtered by server", async ({ page }) => {
  const { server } = await mcp.seedServer(accountId, `tools-${unique()}`);
  await mcp.seedServer(accountId, `other-${unique()}`);

  await gotoHydrated(page, `${mcpPath}?tab=tools&server_id=${server.id}`, "tbody tr a");
  await expect(page.locator("tbody tr")).toHaveCount(6);
  await expect(page.locator("tbody tr").filter({ hasText: "echo" }).first()).toContainText("Auto-approved");
  await expect(page.locator("tbody tr").filter({ hasText: "fail" }).first()).toContainText("Requires approval");
});

test("a tool that only reads runs at once, and shows what the server answered", async ({ page }) => {
  const { tool } = await mcp.seedServer(accountId, `read-${unique()}`, "echo");
  await gotoHydrated(page, `${mcpPath}/tools/${tool.id}/test`, "[data-test=mcp-tool-execute]");
  await expect(page.locator("[data-test=mcp-tool-confirm]")).toHaveCount(0);

  await page.getByRole("button", { name: "Raw JSON" }).first().click();
  await page.locator("textarea").first().fill('{"message":"hello from the test"}');
  await page.locator("[data-test=mcp-tool-execute]").click();
  await expect(page.locator("[data-test=mcp-tool-result]")).toContainText("hello from the test");
});

test("a tool that may change data waits for a confirmation, and a failure is shown as a failure", async ({ page }) => {
  const { tool } = await mcp.seedServer(accountId, `write-${unique()}`, "fail");
  await gotoHydrated(page, `${mcpPath}/tools/${tool.id}/test`, "[data-test=mcp-tool-execute]");

  const execute = page.locator("[data-test=mcp-tool-execute]");
  await expect(execute).toBeDisabled();
  await page.locator("[data-test=mcp-tool-confirm]").click();
  await expect(execute).toBeEnabled();
  await execute.click();

  await expect(page.locator("[data-test=mcp-tool-execution-error]")).toContainText("the tool failed on purpose");
  await expect(page.locator("[data-test=mcp-tool-outcome-unknown]")).toHaveCount(0);
  await expect(page.locator("[data-test=mcp-tool-result]")).toHaveCount(0);
});

test("a name that is taken is refused with the reason, and stores no second server", async ({ page }) => {
  const name = `taken-${unique()}`;
  await mcp.create(accountId, name);
  await gotoHydrated(page, `${mcpPath}/servers/new`, "[data-test=mcp-server-name]");
  await page.locator("[data-test=mcp-server-name]").fill(name);
  await page.locator("[data-test=mcp-server-url]").fill(MCP_MOCK_URL);
  await page.locator("[data-test=mcp-connect-submit]").click();
  await expect(page.getByText(/already exists/i).first()).toBeVisible();
  expect((await mcp.list(accountId)).filter((server) => server.name === name)).toHaveLength(1);
});

test("a server at an address the platform may not call is saved, and the user is told why it could not be synced", async ({ page }) => {
  const name = `blocked-${unique()}`;
  await gotoHydrated(page, `${mcpPath}/servers/new`, "[data-test=mcp-server-name]");
  await page.locator("[data-test=mcp-server-name]").fill(name);
  await page.locator("[data-test=mcp-server-url]").fill("http://169.254.169.254/mcp");
  await page.locator("[data-test=mcp-connect-submit]").click();
  await expect(page.getByText(/could not be synced.*not allowed/i).first()).toBeVisible();
  await expect.poll(async () => (await mcp.list(accountId)).filter((server) => server.name === name).length).toBe(1);
});

test("a server whose tools a skill allows is not deleted: the user is told, and archives it instead", async ({ page }) => {
  const { server, tool } = await mcp.seedServer(accountId, `used-${unique()}`);
  const skill = await skills.create(accountId, `uses-${unique()}`, { toolIds: [tool.id] });
  expect(skill.toolIds).toEqual([tool.id]);

  await gotoHydrated(page, `${mcpPath}?tab=servers&query=${server.name}`, rowButtons);
  await openRowMenu(page, /^Delete server/);
  await page.getByRole("dialog").getByRole("button", { name: /^Delete$/ }).click();
  await expect(page.getByTestId("mcp-server-in-use")).toBeVisible();
  expect((await mcp.list(accountId)).map((s) => s.id)).toContain(server.id); // nothing was deleted

  await page.getByTestId("mcp-archive-instead").click();
  await expect.poll(async () => (await mcp.list(accountId)).map((s) => s.id)).not.toContain(server.id);
  expect((await mcp.list(accountId, true)).find((s) => s.id === server.id)?.archivedAt).toBeTruthy();
  expect((await skills.get(accountId, skill.id)).toolIds).toEqual([tool.id]); // the skill keeps its tool
});

test("disconnecting hides a server, the disconnected filter shows it, and reconnecting brings it back", async ({ page }) => {
  const created = await mcp.create(accountId, `hide-${unique()}`);
  await gotoHydrated(page, `${mcpPath}?tab=servers&query=${created.name}`, rowButtons);
  await openRowMenu(page, /^Disconnect$/);
  await page.getByRole("dialog").getByRole("button", { name: /^Disconnect$/ }).click();
  await expect(page.getByText(/disconnected/i).first()).toBeVisible();
  await expect.poll(async () => (await mcp.list(accountId)).length).toBe(0);

  await gotoHydrated(page, `${mcpPath}?tab=servers&status=disconnected&query=${created.name}`, rowButtons);
  await openRowMenu(page, /^Reconnect$/);
  await expect(page.getByText(/reconnected/i).first()).toBeVisible();
  await expect.poll(async () => (await mcp.list(accountId)).map((s) => s.id)).toEqual([created.id]);
});

test("a save built on a version the server has moved past offers to force it", async ({ page }) => {
  const name = `race-${unique()}`;
  const created = await mcp.create(accountId, name);
  await gotoHydrated(page, `${mcpPath}/servers/${created.id}`, "[data-test=mcp-connection-auth-type], form input");

  // Someone else changes what a version holds (a sync changes the catalog) while this page still shows the first.
  await mcp.sync(accountId, created.id);
  expect((await mcp.get(accountId, created.id)).version).toBeGreaterThan(created.version);

  await page.getByLabel(/Server Name/i).fill(`${name}-mine`);
  await page.getByRole("button", { name: /^Save$/ }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  expect((await mcp.get(accountId, created.id)).name).toBe(name); // nothing was stored

  await dialog.getByRole("button", { name: "Force Save" }).click();
  await expect.poll(async () => (await mcp.get(accountId, created.id)).name).toBe(`${name}-mine`);
});

test("the stored secret is never shown, and an empty field keeps it", async ({ page }) => {
  const name = `secret-${unique()}`;
  const created = await mcp.create(accountId, name, { authType: "api_key", authConfig: { header: "X-Api-Key" } });
  // The secret belongs to the binding and goes in through the credential intake.
  expect((await mcp.setSecret(accountId, created.id, "super-secret-value")).hasCredential).toBe(true);
  await gotoHydrated(page, `${mcpPath}/servers/${created.id}`, "form input");
  await expect(page.getByLabel(/^API Key$/)).toHaveValue("");
  await expect(page.locator("body")).not.toContainText("super-secret-value");

  await page.getByLabel(/Display Title/i).fill("A title");
  await page.getByRole("button", { name: /^Save$/ }).click();
  // A title is not part of a version: it is saved and the version stays.
  await expect.poll(async () => (await mcp.get(accountId, created.id)).title).toBe("A title");
  expect((await mcp.get(accountId, created.id)).version).toBe(created.version);
  expect((await mcp.binding(accountId, created.id)).hasCredential).toBe(true);
});

test("the wizard of a skill offers the synced tools, and the skill stores the ones that were chosen", async ({ page }) => {
  const { tool } = await mcp.seedServer(accountId, `offer-${unique()}`, "echo");
  await gotoHydrated(page, `/workspace/${accountId}/skills/new`, "[data-test=skill-wizard-name-input]");
  const name = `with-tools-${unique()}`;
  await page.locator("[data-test=skill-wizard-name-input]").fill(name);
  await page.getByRole("textbox", { name: /description/i }).fill("From the wizard");
  await page.getByRole("checkbox").first().click();
  const next = page.getByRole("button", { name: "Next", exact: true });
  await next.click();
  await page.locator(".template-code-editor").first().click();
  await page.keyboard.type("Wizard instructions");
  await next.click();
  const inputs = page.getByPlaceholder(/Enter an example interaction/i);
  for (let i = 0; i < 5; i++) await inputs.nth(i).fill(`example ${i}`);
  await next.click();

  const selector = page.locator("[data-test=skill-tools-selector]");
  await expect(selector).toContainText("Echo");
  await selector.getByText("Echo", { exact: true }).click();
  await expect(selector).toContainText("1 tool(s) selected");
  await page.locator("[data-test=skill-wizard-submit]").click();
  await expect(page.getByText(/Skill created successfully/i).first()).toBeVisible();

  const [created] = await skills.list(accountId, `&query=${name}`);
  expect(created!.toolIds).toEqual([tool.id]);
});

test("a skill keeps a tool whose server was archived since, and the editor says so instead of dropping it", async ({ page }) => {
  const { server, tool } = await mcp.seedServer(accountId, `gone-${unique()}`, "echo");
  const skill = await skills.create(accountId, `keeps-${unique()}`, { toolIds: [tool.id] });
  await mcp.archive(accountId, server.id);

  await gotoHydrated(page, `/workspace/${accountId}/skills/${skill.id}`, "[data-test=skill-edit-name-input]");
  await expect(page.locator("[data-test=skill-tools-selector]")).toContainText("server disconnected");
  await page.locator("[data-test=skill-edit-form-submit]").click();
  await expect(page.getByText(/Skill updated successfully/i)).toBeVisible();
  expect(await skills.get(accountId, skill.id)).toMatchObject({ version: 1, toolIds: [tool.id] }); // the same set stores no version
});
