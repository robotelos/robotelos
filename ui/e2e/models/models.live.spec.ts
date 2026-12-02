// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { controlApi, gotoHydrated, sql, storedCredential, unique } from "../support/stack";

// The models pages against the real stack: the real login, the Go control plane, PostgreSQL with row level
// security. Each test works in an account of its own, so the tests do not see each other's models.
// What the CRUD tests (models-crud.live.spec.ts) do not check is here: that the credential is stored
// as ciphertext and never comes back, what the user is told when the API refuses, the filters, and which
// account a page works in.
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user


let api: ReturnType<typeof controlApi>;
let accountId: string;
let modelsPath: string;

test.beforeEach(async ({ request, baseURL }) => {
  api = controlApi(request, baseURL!);
  accountId = await api.freshProject("models");
  modelsPath = `/workspace/${accountId}/models`;
});

// The credential is not part of any model version: the secret store holds it under the model's reference, the same for
// every version (docs/architecture/models-slice.md, "Credentials are references"). What the tests compare is the sealed file.
const credentialOf = (model: { id: string; secretRef?: string }) => storedCredential(accountId, model.secretRef ?? `secret://models/${model.id}`)?.ciphertext ?? "";

test("lists the models of the account and says only whether a credential is stored", async ({ page }) => {
  const name = `Production ${unique()}`;
  await api.seedModel(accountId, name);
  await api.seedModel(accountId, `Draft ${unique()}`, { provider: "anthropic", providerModelId: "claude-sonnet-5-5", credential: undefined });

  await page.goto(modelsPath);

  await expect(page.getByText(name)).toBeVisible();
  await expect(page.getByText("claude-sonnet-5-5")).toBeVisible();
  // The controls that call the model provider are not offered: the platform does not call providers yet.
  await expect(page.getByRole("button", { name: /Test all models/i })).toHaveCount(0);
});

test("adds a model: the key is stored as ciphertext, apart from the settings, and never comes back", async ({ page }) => {
  const name = `Support ${unique()}`;
  await gotoHydrated(page, `${modelsPath}/new`, "#name");
  await page.locator("#name").fill(name);
  await page.locator("#model_id").fill("gpt-4.1-mini");
  await page.locator("#apiKey").fill("sk-live-secret");
  await page.locator("#baseURL").fill("https://gateway.example.test/v1");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}$`));
  await expect(page.getByText(name)).toBeVisible();

  const [model] = await api.models(accountId);
  expect(model).toMatchObject({ name, providerModelId: "gpt-4.1-mini", provider: "openai", hasCredential: true, version: 1 });
  expect(model.authConfig).toEqual({ baseURL: "https://gateway.example.test/v1" });

  // In the secret store: ciphertext sealed under a key id, containing neither the key nor settings text.
  const stored = credentialOf(model);
  expect(stored.length).toBeGreaterThan(0);
  expect(Buffer.from(stored, "base64").toString("latin1")).not.toContain("sk-live-secret");
  expect(storedCredential(accountId, model.secretRef!)?.keyId).toMatch(/^file:/);
  expect(sql(`SELECT auth_config::text FROM ai_model_versions WHERE ai_model_id = '${model.id}'`)).not.toContain("sk-live-secret");

  // Neither the API nor the edit page ever returns it.
  expect(JSON.stringify(await api.model(accountId, model.id))).not.toContain("sk-live-secret");
  await gotoHydrated(page, `${modelsPath}/${model.id}`, "#name");
  await expect(page.locator("#apiKey")).toHaveValue("");
  await expect(page.locator("body")).not.toContainText("sk-live-secret");
});

test("a rename keeps the version and the credential, a new key replaces it", async ({ page }) => {
  const created = await api.seedModel(accountId, `Production ${unique()}`);
  const before = credentialOf(created);

  await gotoHydrated(page, `${modelsPath}/${created.id}`, "#name");
  await expect(page.locator("#apiKey")).toHaveAttribute("placeholder", /keep/i);
  const renamed = `Renamed ${unique()}`;
  await page.locator("#name").fill(renamed);
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}$`));
  expect(await api.model(accountId, created.id)).toMatchObject({ name: renamed, version: 1, hasCredential: true });
  expect(credentialOf(created)).toBe(before);

  await gotoHydrated(page, `${modelsPath}/${created.id}`, "#name");
  await page.locator("#model_id").fill("gpt-5");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}$`));
  expect(await api.model(accountId, created.id)).toMatchObject({ providerModelId: "gpt-5", version: 2, hasCredential: true });
  expect(credentialOf(created)).toBe(before); // the credential was carried over to the new version

  await gotoHydrated(page, `${modelsPath}/${created.id}`, "#name");
  await page.locator("#apiKey").fill("sk-rotated");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}$`));
  expect(await api.model(accountId, created.id)).toMatchObject({ version: 2, hasCredential: true }); // rotating the key is not a new version
  expect(credentialOf(created)).not.toBe(before);
});

test("archives and deletes a model from the list", async ({ page }) => {
  const name = `Production ${unique()}`;
  const created = await api.seedModel(accountId, name);
  await gotoHydrated(page, modelsPath, "table");
  await page.getByRole("row", { name: new RegExp(name) }).getByRole("button").last().click();
  await page.getByRole("menuitem", { name: /Archive/i }).click();
  await expect.poll(async () => (await api.model(accountId, created.id)).isActive).toBe(false);

  await page.goto(`${modelsPath}?archived=1`);
  await expect(page.getByText(name)).toBeVisible();
  page.once("dialog", (dialog) => void dialog.accept());
  await page.getByRole("row", { name: new RegExp(name) }).getByRole("button").last().click();
  await page.getByRole("menuitem", { name: /Delete/i }).click();
  await expect.poll(async () => (await api.models(accountId, true)).length).toBe(0);
  expect(sql(`SELECT count(*) FROM ai_model_versions WHERE ai_model_id = '${created.id}'`)).toBe("0");
});

test("tells the user why the API refused a model, not only that it did", async ({ page }) => {
  await gotoHydrated(page, `${modelsPath}/new`, "#name");
  await page.locator("#name").fill(`Azure ${unique()}`);
  await page.locator("#provider").click();
  await page.getByRole("option", { name: "Azure OpenAI" }).click();
  await page.locator("#model_id").fill("GPT4-UK");
  await page.locator("#apiKey").fill("sk-azure");
  await page.getByRole("button", { name: "Save" }).click();

  await expect(page.getByText(/provider azure needs baseURL/)).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}/new$`));
  expect(await api.models(accountId)).toHaveLength(0);
});

test("names a duplicate model name instead of a generic failure", async ({ page }) => {
  const name = `Production ${unique()}`;
  await api.seedModel(accountId, name);
  await gotoHydrated(page, `${modelsPath}/new`, "#name");
  await page.locator("#name").fill(name);
  await page.locator("#model_id").fill("gpt-4.1");
  await page.locator("#apiKey").fill("sk-x");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText(/a model with this name already exists/)).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}/new$`));
  expect(await api.models(accountId)).toHaveLength(1);
});

test("an update the API refuses keeps the user on the form with the reason", async ({ page }) => {
  const azure = await api.seedModel(accountId, `Azure ${unique()}`, {
    provider: "azure", providerModelId: "GPT4-UK", authConfig: { baseURL: "https://x.openai.azure.com", deploymentName: "d" },
  });
  await gotoHydrated(page, `${modelsPath}/${azure.id}`, "#name");
  await page.locator("#baseURL").fill("");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText(/provider azure needs baseURL/)).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}/${azure.id}$`));
  expect((await api.model(accountId, azure.id)).version).toBe(1);
});

test("a model that does not exist is a 404, not a crash", async ({ page }) => {
  expect((await page.goto(`${modelsPath}/00000000-0000-4000-8000-000000000000`))?.status()).toBe(404);
  expect((await page.goto(`${modelsPath}/not-a-uuid`))?.status()).toBe(404);
});

test("the list filters by provider, status and search text", async ({ page }) => {
  const [alpha, beta, gamma] = [`alpha-${unique()}`, `beta-${unique()}`, `gamma-${unique()}`];
  await api.seedModel(accountId, alpha);
  await api.seedModel(accountId, beta, { provider: "anthropic", providerModelId: "claude-x" });
  const archived = await api.seedModel(accountId, gamma);
  await api.archive(accountId, archived.id);

  await page.goto(`${modelsPath}?provider=anthropic`);
  await expect(page.getByText(beta)).toBeVisible();
  await expect(page.getByText(alpha)).toHaveCount(0);

  // An archived model is hidden until the list is asked for it.
  await page.goto(modelsPath);
  await expect(page.getByText(alpha)).toBeVisible();
  await expect(page.getByText(gamma)).toHaveCount(0);
  await page.goto(`${modelsPath}?archived=1&status=inactive`);
  await expect(page.getByText(gamma)).toBeVisible();
  await expect(page.getByText(alpha)).toHaveCount(0);

  await page.goto(`${modelsPath}?query=CLAUDE-X`);
  await expect(page.getByText(beta)).toBeVisible();
  await expect(page.getByText(alpha)).toHaveCount(0);
});

test("the list pages by fifteen and clamps a page past the end", async ({ page }) => {
  const names: string[] = [];
  for (let i = 0; i < 16; i += 1) {
    names.push(`paged-${String(i).padStart(2, "0")}-${unique()}`);
    await api.seedModel(accountId, names[i]);
  }
  await page.goto(modelsPath);
  await expect(page.getByText(names[0])).toBeVisible();
  await expect(page.getByText(names[15])).toHaveCount(0);
  await page.goto(`${modelsPath}?page=2`);
  await expect(page.getByText(names[15])).toBeVisible();
  await page.goto(`${modelsPath}?page=99`);
  await expect(page.getByText(names[15])).toBeVisible();
});

test("a model without a stored credential tells the user it has none", async ({ page }) => {
  const mute = await api.seedModel(accountId, `Mute ${unique()}`, { credential: undefined });
  expect(mute.hasCredential).toBe(false);
  await gotoHydrated(page, `${modelsPath}/${mute.id}`, "#name");
  await expect(page.getByRole("alert").first()).toBeVisible();
});

test("labels and capabilities are stored and read back", async ({ page }) => {
  const name = `Labelled ${unique()}`;
  await gotoHydrated(page, `${modelsPath}/new`, "#name");
  await page.locator("#name").fill(name);
  await page.locator("#model_id").fill("gpt-4.1");
  await page.locator("#apiKey").fill("sk-x");
  await page.getByRole("button", { name: /^Vision$/ }).click();
  await page.locator("textarea").first().fill("team=platform\nstage=dev");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}$`));

  const [model] = await api.models(accountId);
  expect(model.capabilities).toEqual(["vision"]);
  expect(model.labels).toEqual({ team: "platform", stage: "dev" });
});

// The pages must work in the account of the URL. Following the user's active account instead would show
// and change another account's models under this address.
test("a page works in the account of its URL, not in the user's active account", async ({ page }) => {
  const mine = `Mine ${unique()}`;
  await api.seedModel(accountId, mine);
  const other = await api.freshProject("other"); // becomes the active account
  const theirs = `Theirs ${unique()}`;
  await api.seedModel(other, theirs);
  await api.setActive(other);

  await page.goto(modelsPath); // the URL names the first account
  await expect(page.getByText(mine)).toBeVisible();
  await expect(page.getByText(theirs)).toHaveCount(0);

  await gotoHydrated(page, `${modelsPath}/new`, "#name");
  const added = `Added ${unique()}`;
  await page.locator("#name").fill(added);
  await page.locator("#model_id").fill("gpt-4.1");
  await page.locator("#apiKey").fill("sk-x");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(new RegExp(`${modelsPath}$`));
  expect((await api.models(accountId)).map((m) => m.name)).toContain(added);
  expect((await api.models(other)).map((m) => m.name)).not.toContain(added);
});

// The rules are declared on the messages and enforced for every transport; on the real stack the REST path
// shows it: a request that breaks one is refused with the field named, before any handler runs.
test("the API refuses a request that breaks a declared rule, naming the field", async ({ request, baseURL }) => {
  const post = (data: Record<string, unknown>) =>
    request.post(`/api/v1/accounts/${accountId}/models`, { headers: { origin: baseURL!, "content-type": "application/json" }, data: { spec: data } });
  const base = { name: `rules-${unique()}`, provider: "openai", providerModelId: "gpt-4.1", authStrategy: "api_key" };

  for (const [field, data] of Object.entries({
    provider: { ...base, provider: "acme" },
    name: { ...base, name: " padded " },
    context_window: { ...base, contextWindow: 0 },
    capabilities: { ...base, capabilities: ["telepathy"] },
    provider_model_id: { ...base, providerModelId: "   " },
  })) {
    const response = await post(data);
    expect(response.status(), field).toBe(400);
    expect(await response.text(), field).toContain(field);
  }
  expect(await api.models(accountId)).toHaveLength(0);
  expect((await post(base)).status()).toBe(200);
});
