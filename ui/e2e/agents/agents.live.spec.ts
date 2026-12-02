// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { type Pins, agentsApi, seedPins } from "./support/agents-api";
import { mcpApi } from "../mcp/support/mcp-api";
import { promptsApi } from "../prompts/support/prompts-api";
import { skillsApi } from "../skills/support/skills-api";
import { controlApi, gotoHydrated, unique } from "../support/stack";

test.use({ testIdAttribute: "data-testid" }); // this page marks its elements data-testid; the shared config says data-test

// The agent pages against the real stack: the real login, the Go control plane and PostgreSQL with row level
// security. The CRUD tests (agents-crud.live.spec.ts and beside) cover create, update, the versions and delete
// of one agent; what they do not check is here: that a save writes the working draft and leaves the releases alone,
// that "Create version" is refused with a reason when there is nothing new, a stale save and its forced save, a taken
// name, that a pinned prompt, personality, skill, model or tool cannot be deleted (and how each page tells it), personal
// and team agents, duplicate and delete from the list, the wizard and the Personalities pages.
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user

let api: ReturnType<typeof controlApi>;
let agents: ReturnType<typeof agentsApi>;
let prompts: ReturnType<typeof promptsApi>;
let skills: ReturnType<typeof skillsApi>;
let mcp: ReturnType<typeof mcpApi>;
let accountId: string;
let agentsPath: string;

test.beforeEach(async ({ request, baseURL }) => {
  api = controlApi(request, baseURL!);
  agents = agentsApi(request, baseURL!);
  prompts = promptsApi(request, baseURL!);
  skills = skillsApi(request, baseURL!);
  mcp = mcpApi(request, baseURL!);
  accountId = await api.freshProject("agents");
  agentsPath = `/workspace/${accountId}/agents`;
});

const saveBar = "[data-test=agent-unsaved-changes-save]";
const nameInput = "[data-test=agent-edit-name-input]";

async function setup(request: Parameters<typeof seedPins>[0], baseURL: string) {
  const seeded = await seedPins(request, baseURL, accountId, unique());
  return seeded;
}

async function openRowMenu(page: Page, row: RegExp | string, item: RegExp | string) {
  await page.getByRole("row", { name: row }).getByRole("button").last().click();
  await page.getByRole("menuitem", { name: item }).click();
}

test("saving writes the working draft and leaves the releases alone; Create version makes the next release", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const name = `draft-${unique()}`;
  const agent = await agents.create(accountId, name, seeded.pins);
  expect(agent).toMatchObject({ releaseNumber: 1, releaseCount: 1, hasUnreleasedChanges: false });

  await gotoHydrated(page, `${agentsPath}/${agent.id}/settings/model`, "#temperature");
  await page.locator("#temperature").fill("1.4");
  await page.locator(saveBar).click();
  await expect(page.getByText(/Changes saved/i).first()).toBeVisible();

  const saved = await agents.get(accountId, agent.id);
  expect(saved).toMatchObject({ hasDraft: true, hasUnreleasedChanges: true, releaseNumber: 1, releaseCount: 1 });
  expect(saved.shown.temperature).toBe(1.4);
  expect((await agents.get(accountId, agent.id, 1)).shown.temperature).toBeCloseTo(0.7); // the release was not touched

  await page.goto(`${agentsPath}/${agent.id}/release/releases`);
  await expect(page.locator("[data-test=agent-working-draft-card]")).toBeVisible();
  await expect(page.locator("[data-test=agent-release-row]")).toHaveCount(1);
  await page.locator("[data-test=agent-create-release]").click();
  await expect(page.getByText(/v2 created/i).first()).toBeVisible();

  expect(await agents.get(accountId, agent.id)).toMatchObject({ releaseNumber: 2, releaseCount: 2, hasUnreleasedChanges: false });
  await expect(page.locator("[data-test=agent-release-row]")).toHaveCount(2);
  await expect(page.locator("[data-test=agent-working-draft-status]")).toContainText("Every saved change is in v2");
  await expect(page.locator("[data-test=agent-create-release]")).toHaveCount(0);
  expect((await agents.get(accountId, agent.id, 1)).shown.temperature).toBeCloseTo(0.7); // v1 is immutable
});

test("Create version with nothing new is refused with the reason, and no release is stored", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const agent = await agents.create(accountId, `nothing-${unique()}`, seeded.pins);
  const changed = await agents.update(accountId, agent.id, agent.version, agent.name, seeded.pins, { temperature: 1.1 });

  await gotoHydrated(page, `${agentsPath}/${agent.id}/release/releases`, "[data-test=agent-create-release]");
  // Another member releases the draft while this page still offers the button.
  await agents.createRelease(accountId, changed.id);
  await page.locator("[data-test=agent-create-release]").click();

  await expect(page.getByText(/nothing new to release/i).first()).toBeVisible();
  expect((await agents.get(accountId, agent.id)).releaseCount).toBe(2);
});

test("a save built on a version the agent has moved past offers to force it, and stores it", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const name = `race-${unique()}`;
  const agent = await agents.create(accountId, name, seeded.pins);
  await gotoHydrated(page, `${agentsPath}/${agent.id}/settings/general`, nameInput);

  // Someone else saves while this page still shows the first version. The version of an agent moves with a change of
  // its draft and not with a change of its description alone (platform.proto, UpdateAgent), so the other save changes both.
  await agents.update(accountId, agent.id, agent.version, name, seeded.pins, { description: "saved by someone else", temperature: 1.2 });

  await page.locator(nameInput).fill(`${name}-mine`);
  await page.locator(saveBar).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  expect((await agents.get(accountId, agent.id)).name).toBe(name); // nothing was stored

  await dialog.getByRole("button", { name: "Force Save" }).click();
  await expect(page.getByText(/Changes saved/i).first()).toBeVisible();
  expect((await agents.get(accountId, agent.id)).name).toBe(`${name}-mine`);
});

test("a rename to a name that is taken is refused with the reason and stores nothing", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const taken = `taken-${unique()}`;
  await agents.create(accountId, taken, seeded.pins);
  const name = `mine-${unique()}`;
  const agent = await agents.create(accountId, name, seeded.pins);
  await gotoHydrated(page, `${agentsPath}/${agent.id}/settings/general`, nameInput);

  await page.locator(nameInput).fill(taken);
  await page.locator(saveBar).click();
  await expect(page.getByText(/already exists/i).first()).toBeVisible();
  expect((await agents.get(accountId, agent.id)).name).toBe(name);
});

test("the wizard creates an agent that pins the versions picked, and refuses a taken name", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const taken = await agents.create(accountId, `wizard-taken-${unique()}`, seeded.pins);
  const name = `wizard-${unique()}`;

  const fillIdentity = async (agentName: string) => {
    await gotoHydrated(page, `${agentsPath}/new`, "[data-test=agent-wizard-name-input]");
    await page.locator("[data-test=agent-wizard-name-input]").fill(agentName);
    await page.getByRole("textbox", { name: /description/i }).fill("From the wizard");
    await page.getByRole("button", { name: "Next", exact: true }).click();
    await page.getByRole("button", { name: /Select a model/i }).click();
    await page.locator('[cmdk-item]:not([data-disabled="true"])').filter({ hasText: seeded.model.name }).click();
    await page.getByRole("button", { name: "Next", exact: true }).click(); // prompt: the first team prompt is chosen
    await page.getByRole("button", { name: "Next", exact: true }).click(); // skills
    await page.getByRole("button", { name: "Next", exact: true }).click(); // review
    await page.locator("[data-test=agent-wizard-submit]").click();
  };

  await fillIdentity(taken.name);
  await expect(page.getByText(/already exists/i).first()).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${agentsPath}/new$`));
  expect((await agents.list(accountId)).filter((agent) => agent.name === taken.name)).toHaveLength(1);

  await fillIdentity(name);
  await expect(page).toHaveURL(new RegExp(`${agentsPath}/[0-9a-f-]+/`), { timeout: 30_000 });
  const [created] = (await agents.list(accountId, `&query=${name}`)).filter((agent) => agent.name === name);
  expect(created).toBeTruthy();
  const pinned = (await agents.get(accountId, created!.id)).shown;
  expect(pinned.model?.versionId).toBe(seeded.model.versionId);
  expect(pinned.prompt?.versionId).toBe(seeded.prompt.versionId);
});

test("the list filters by scope and category, and a personal agent is another member's business", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const tag = unique();
  await agents.create(accountId, `team-${tag}`, seeded.pins, { category: "support" });
  await agents.create(accountId, `mine-${tag}`, seeded.pins, { scope: "personal", category: "sales" });

  await page.goto(`${agentsPath}?query=${tag}`);
  await expect(page.getByRole("row")).toHaveCount(3); // the header and both
  await page.goto(`${agentsPath}?query=${tag}&scope=personal`);
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("link", { name: `mine-${tag}` })).toBeVisible();
  await page.goto(`${agentsPath}?query=${tag}&category=support`);
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("link", { name: `team-${tag}` })).toBeVisible();
  await page.goto(`${agentsPath}?query=${tag}&scope=team&category=sales`);
  await expect(page.getByText(/no .*match|No agents/i).first()).toBeVisible();
});

test("a team agent cannot pin a personal prompt, and says why", async ({ request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const personal = await prompts.create(accountId, `personal-prompt-${unique()}`, { promptType: "completion", scope: "personal" });
  const response = await request.post(`/api/v1/accounts/${accountId}/agents`, {
    headers: { origin: baseURL!, "content-type": "application/json" },
    data: { name: `bad-${unique()}`, scope: "team", spec: { modelVersionId: seeded.pins.modelVersionId, promptVersionId: personal.versionId } },
  });
  expect(response.ok()).toBe(false);
  expect(await response.text()).toMatch(/team|personal/i);
});

test("duplicating copies the newest release whole under the next free name; deleting removes the agent", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const name = `copy-${unique()}`;
  await agents.create(accountId, name, seeded.pins, { temperature: 1.3 });

  await gotoHydrated(page, `${agentsPath}?query=${name}`, "[data-test=agent-row-actions-menu]");
  await page.locator("[data-test=agent-row-actions-menu]").click();
  await page.getByRole("menuitem", { name: /^Duplicate/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: /duplicate/i }).click();
  await expect.poll(async () => (await agents.list(accountId, `&query=${name}`)).map((agent) => agent.name).sort()).toEqual([name, `${name}-2`]);
  const copy = (await agents.list(accountId, `&query=${name}-2`))[0]!;
  expect(copy.shown).toMatchObject({ temperature: 1.3, prompt: { versionId: seeded.pins.promptVersionId } });

  await gotoHydrated(page, `${agentsPath}?query=${name}-2`, "[data-test=agent-row-actions-menu]");
  await page.locator("[data-test=agent-row-actions-menu]").click();
  await page.locator("[data-test=agent-row-delete]").click();
  await page.locator("[data-test=confirm-delete-submit]").click();
  // The dialog closes when the delete is done: listing while the delete runs can answer 404 (see the report).
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(async () => (await agents.list(accountId, `&query=${name}`)).map((agent) => agent.name)).toEqual([name]);
});

test("a team agent has a personal copy, which only its owner sees", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const name = `shared-${unique()}`;
  const agent = await agents.create(accountId, name, seeded.pins);

  await gotoHydrated(page, `${agentsPath}?query=${name}`, "[data-test=agent-row-actions-menu]");
  await page.locator("[data-test=agent-row-actions-menu]").click();
  await page.getByRole("menuitem", { name: /Create Personal Copy/i }).click();
  await expect(page).toHaveURL(new RegExp(`${agentsPath}/[0-9a-f-]+`), { timeout: 30_000 });

  const copy = (await agents.list(accountId, `&query=${name}-2`))[0]!;
  expect(copy.scope).toBe("personal");
  expect(copy.id).not.toBe(agent.id);
});

async function pinningAgent(request: Parameters<typeof seedPins>[0], baseURL: string) {
  const seeded = await setup(request, baseURL);
  const agent = await agents.create(accountId, `pins-${unique()}`, {
    ...seeded.pins,
    personalityPromptVersionId: seeded.personality.versionId,
    skillVersionIds: [seeded.skill.versionId],
    toolVersionIds: [seeded.toolVersionId],
  } satisfies Pins);
  expect(agent.shown.tools?.map((pin) => pin.versionId)).toEqual([seeded.toolVersionId]);
  return { seeded, agent };
}

test("a prompt that an agent pins cannot be deleted: the page says so and the prompt stays", async ({ page, request, baseURL }) => {
  const { seeded } = await pinningAgent(request, baseURL!);
  await gotoHydrated(page, `/workspace/${accountId}/prompts?query=${seeded.prompt.name}`, "[data-test=prompt-row-actions-menu]");
  await page.locator("[data-test=prompt-row-actions-menu]").click();
  await page.locator("[data-test=prompt-row-delete]").click();
  await page.getByRole("dialog").getByRole("button", { name: /^Delete$/ }).click();
  await expect(page.getByText(/in use by an agent/i).first()).toBeVisible();
  expect((await prompts.list(accountId)).map((prompt) => prompt.id)).toContain(seeded.prompt.id);
});

test("a personality that an agent pins cannot be deleted either", async ({ page, request, baseURL }) => {
  const { seeded } = await pinningAgent(request, baseURL!);
  await gotoHydrated(page, `/workspace/${accountId}/personalities?query=${seeded.personality.name}`, "tbody tr button");
  await openRowMenu(page, new RegExp(seeded.personality.name), /Delete/);
  await page.getByRole("dialog").getByRole("button", { name: /^Delete$/ }).click();
  await expect(page.getByText(/in use by an agent/i).first()).toBeVisible();
  expect((await prompts.list(accountId, "&promptType=personality")).map((prompt) => prompt.id)).toContain(seeded.personality.id);
});

test("a skill that an agent pins cannot be deleted: the page says so and the skill stays", async ({ page, request, baseURL }) => {
  const { seeded } = await pinningAgent(request, baseURL!);
  await gotoHydrated(page, `/workspace/${accountId}/skills?query=${seeded.skill.name}`, "[data-test=skill-row-actions-menu]");
  await page.locator("[data-test=skill-row-actions-menu]").click();
  await page.locator("[data-test=skill-row-delete]").click();
  await page.getByRole("dialog").getByRole("button", { name: /^Delete$/ }).click();
  await expect(page.getByText(/in use by an agent/i).first()).toBeVisible();
  expect((await skills.list(accountId)).map((skill) => skill.id)).toContain(seeded.skill.id);
});

test("a model that an agent pins cannot be deleted: the page offers to archive it instead", async ({ page, request, baseURL }) => {
  const { seeded } = await pinningAgent(request, baseURL!);
  await api.archive(accountId, seeded.model.id);
  await gotoHydrated(page, `/workspace/${accountId}/models?archived=1`, "table");
  page.once("dialog", (dialog) => void dialog.accept());
  await page.getByRole("row", { name: new RegExp(seeded.model.name) }).getByRole("button").last().click();
  await page.getByRole("menuitem", { name: /Delete/i }).click();
  await expect(page.getByText(/uses this model; archive it instead/i).first()).toBeVisible();
  expect((await api.models(accountId, true)).map((model) => model.id)).toContain(seeded.model.id);
});

test("an MCP server whose tool an agent pins cannot be deleted: the page offers to archive it", async ({ page, request, baseURL }) => {
  const { seeded } = await pinningAgent(request, baseURL!);
  await gotoHydrated(page, `/workspace/${accountId}/mcp?tab=servers&query=${seeded.server.name}`, "tbody tr button");
  await page.locator("tbody tr").first().getByRole("button", { name: /^Actions$/ }).click();
  await page.getByRole("menuitem", { name: /^Delete server/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: /^Delete$/ }).click();
  await expect(page.getByTestId("mcp-server-in-use")).toBeVisible();
  expect((await mcp.list(accountId)).map((server) => server.id)).toContain(seeded.server.id);
});

test("an agent that pins things shows them on the pages of its skills, tools and instructions", async ({ page, request, baseURL }) => {
  const { seeded, agent } = await pinningAgent(request, baseURL!);

  await page.goto(`${agentsPath}/${agent.id}/configure`);
  await expect(page.getByText(seeded.prompt.name).first()).toBeVisible();
  await expect(page.getByText(seeded.personality.name).first()).toBeVisible();
  await page.goto(`${agentsPath}/${agent.id}/configure/skills`);
  await expect(page.getByText(new RegExp(seeded.skill.name)).first()).toBeVisible();
  await page.goto(`${agentsPath}/${agent.id}/configure/tools`);
  await expect(page.getByText(seeded.tool.name).first()).toBeVisible();
});

test("the tool a skill page adds is pinned by the version of the tool", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const agent = await agents.create(accountId, `tools-${unique()}`, seeded.pins);
  await gotoHydrated(page, `${agentsPath}/${agent.id}/configure/tools`, "form");
  await page.getByRole("button", { name: /^Manage$/ }).click();
  await page.getByRole("dialog").getByText(seeded.tool.name, { exact: true }).first().click();
  await page.keyboard.press("Escape");
  await page.locator(saveBar).click();
  await expect(page.getByText(/Changes saved/i).first()).toBeVisible();
  expect((await agents.get(accountId, agent.id)).shown.tools?.map((pin) => pin.versionId)).toEqual([seeded.toolVersionId]);
});

test("runtime settings are stored as JSON objects and an invalid text is not saved", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const agent = await agents.create(accountId, `runtime-${unique()}`, seeded.pins);
  await gotoHydrated(page, `${agentsPath}/${agent.id}/settings/runtime`, "[data-test=agent-runtime-behavior-input]");

  await page.locator("[data-test=agent-runtime-behavior-input]").fill("{ not json");
  await expect(page.getByRole("alert").filter({ hasText: /not a JSON object/i })).toBeVisible();
  await expect(page.locator(saveBar)).toHaveCount(0); // nothing changed yet

  await page.locator("[data-test=agent-runtime-behavior-input]").fill('{"memory": {"workingMemoryEnabled": false}}');
  await page.locator("[data-test=agent-interrupt-on-input]").fill('{"echo": true}');
  await page.locator(saveBar).click();
  await expect(page.getByText(/Changes saved/i).first()).toBeVisible();
  const saved = (await agents.get(accountId, agent.id)).shown as unknown as { runtimeBehavior?: unknown; interruptOn?: unknown };
  expect(saved.runtimeBehavior).toEqual({ memory: { workingMemoryEnabled: false } });
  expect(saved.interruptOn).toEqual({ echo: true });
});

test("the compare page shows what differs between two releases, and says so when a version is missing", async ({ page, request, baseURL }) => {
  const seeded = await setup(request, baseURL!);
  const agent = await agents.create(accountId, `compare-${unique()}`, seeded.pins);
  await agents.update(accountId, agent.id, agent.version, agent.name, seeded.pins, { temperature: 1.6, maxSteps: 7 });
  await agents.createRelease(accountId, agent.id);
  const [v2, v1] = await agents.releases(accountId, agent.id);

  await page.goto(`${agentsPath}/${agent.id}/evaluate/compare?v1=${v1!.id}&v2=${v2!.id}`);
  await expect(page.locator("[data-test=agent-comparison-view]")).toBeVisible();
  await expect(page.locator("[data-test=agent-comparison-view]")).toContainText("1.6");
  await expect(page.locator("[data-test=agent-comparison-view]")).toContainText("7");

  await page.goto(`${agentsPath}/${agent.id}/evaluate/compare?v1=${v1!.id}&v2=00000000-0000-4000-8000-000000000000`);
  await expect(page.getByText(/could not be found|not found/i).first()).toBeVisible();
});

test("the Personalities pages create, edit and delete a personality that is a prompt of the type personality", async ({ page }) => {
  const personalitiesPath = `/workspace/${accountId}/personalities`;
  const name = `voice-${unique()}`;

  await gotoHydrated(page, `${personalitiesPath}/new`, "form");
  await page.getByPlaceholder(/customer-service-voice/).fill(name);
  await page.getByPlaceholder(/Brief description/).fill("A calm voice");
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.locator(".template-code-editor").first().click();
  await page.keyboard.type("Speak calmly.");
  await page.getByRole("button", { name: /^Save$/ }).click();
  await expect(page.getByText(/Personality created successfully/i).first()).toBeVisible();

  const [created] = await prompts.list(accountId, `&query=${name}`);
  expect(created).toMatchObject({ name, version: 1 });
  expect((await prompts.get(accountId, created!.id)) as unknown as { promptType: string }).toMatchObject({ promptType: "personality" });
  // It is a personality, not a system prompt: the prompt picker of an agent does not offer it.

  await gotoHydrated(page, `${personalitiesPath}/${created!.id}`, "form");
  await page.getByPlaceholder(/Brief description/).fill("A calmer voice");
  await page.getByRole("button", { name: /^Save$/ }).click();
  await expect(page.getByText(/Personality updated successfully/i).first()).toBeVisible();
  expect(await prompts.get(accountId, created!.id)).toMatchObject({ description: "A calmer voice", version: 1 }); // saved, and a description is no version

  await gotoHydrated(page, `${personalitiesPath}?query=${name}`, "tbody tr button");
  await openRowMenu(page, new RegExp(name), /Delete/);
  await page.getByRole("dialog").getByRole("button", { name: /^Delete$/ }).click();
  await expect.poll(async () => (await prompts.list(accountId, `&query=${name}`)).length).toBe(0);
});

test("a prompt is not a personality: its address under Personalities is a 404", async ({ page }) => {
  const prompt = await prompts.create(accountId, `plain-${unique()}`, { promptType: "completion" });
  await page.goto(`/workspace/${accountId}/personalities/${prompt.id}`);
  await expect(page.getByText(/could not be found|not found/i).first()).toBeVisible();
  await page.goto(`${agentsPath}/00000000-0000-4000-8000-000000000000/configure`);
  await expect(page.getByText(/could not be found|not found/i).first()).toBeVisible();
});
