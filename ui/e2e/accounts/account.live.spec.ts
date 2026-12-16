// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, type Page, expect, test } from "@playwright/test";

import { controlApi, unique } from "../support/stack";

// The account journey against the real stack: the real login, the Go control plane and PostgreSQL. The API is not
// answered from inside the browser. The tests cover the sign-in entry point, the refusal of a cross origin write, listing and
// switching and creating Projects (in the account selector of the workspace frame), inviting and revoking, accepting an
// invitation, the Agents route and the older conversations route with its token from the Control API. Identity
// setup, password reset and self-service sign-up are not part of this application and are not tested here.
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user

const signedOut = { storageState: { cookies: [], origins: [] } };

interface ApiAccount {
  id: string;
  name: string;
  slug: string;
  isPersonalAccount: boolean;
}

async function accounts(request: APIRequestContext): Promise<ApiAccount[]> {
  const response = await request.get("/api/v1/accounts");
  expect(response.ok(), await response.text()).toBe(true);
  return ((await response.json()) as { accounts?: ApiAccount[] }).accounts ?? [];
}

/** The account routes of the application name a Project by its slug; the workspace routes use its id. */
async function project(request: APIRequestContext, id: string): Promise<ApiAccount> {
  const found = (await accounts(request)).find((account) => account.id === id);
  expect(found, `account ${id} is listed`).toBeTruthy();
  return found!;
}

async function signInToLocalKeycloak(page: Page, email: string, password: string) {
  await page.locator("#username").fill(email);
  await page.locator("#password").fill(password);
  await page.locator("#kc-login").click();
}

test.describe("signed out", () => {
  test.use(signedOut);

  test("a visitor is offered the identity provider and nothing else", async ({ page }) => {
    await page.goto("/");
    await expect(page).toHaveURL(/\/auth\/sign-in$/);
    await expect(page.getByRole("heading", { name: "Log in to your account" })).toBeVisible();
    await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute("href", "/auth/login");
    await expect(page.getByRole("link", { name: /conversation demo/i })).toHaveCount(0);
  });

  test("a write that comes from another origin is refused at the Next.js boundary", async ({ request, baseURL }) => {
    const response = await request.post(`${baseURL}/api/v1/accounts`, { data: { name: "Cross origin attempt" }, headers: { Origin: "https://attacker.example" } });
    expect(response.status()).toBe(403);
    await expect(response.json()).resolves.toMatchObject({ error: "cross_origin_request" });
  });

  test("the conversations route asks a visitor to sign in and does not call the old session API", async ({ page }) => {
    const requested: string[] = [];
    page.on("request", (request) => requested.push(new URL(request.url()).pathname));
    await page.goto(`/workspace/${unique()}/conversations`);
    await expect(page.getByRole("heading", { name: "Sign in to continue" })).toBeVisible();
    expect(requested).toContain("/api/v1/users/me");
    expect(requested).not.toContain("/api/session");
  });
});

/** The account selector of the workspace frame; the click is repeated until React has attached to the button. */
async function openAccountSelector(page: Page) {
  const trigger = page.getByRole("combobox", { name: "Switch project" });
  await expect(async () => {
    await trigger.click();
    await expect(trigger).toHaveAttribute("aria-expanded", "true", { timeout: 1000 });
  }).toPass({ timeout: 15_000 });
}

/** Opens the invitation dialog of the members page and invites `email` with the role the dialog offers first. */
async function invite(page: Page, email: string) {
  await expect(async () => {
    await page.getByRole("button", { name: "Invite people" }).click();
    await expect(page.getByRole("dialog")).toBeVisible({ timeout: 1000 });
  }).toPass({ timeout: 15_000 });
  const dialog = page.getByRole("dialog");
  await dialog.getByPlaceholder("member@email.com").fill(email);
  await dialog.getByRole("button", { name: "Send invitations" }).click();
  return dialog;
}

async function activeAccount(request: APIRequestContext): Promise<string | undefined> {
  return ((await (await request.get("/api/v1/users/me")).json()) as { activeAccountId?: string }).activeAccountId;
}

test.describe("signed in", () => {
  test("Projects are listed, created, and the active account is switched and kept", async ({ page, request }) => {
    const name = `Browser test ${unique()}`;
    const personal = (await accounts(request)).find((account) => account.isPersonalAccount);
    expect(personal, "the user has a personal account").toBeTruthy();

    // The start page leads a signed-in person into the workspace frame; the Projects are in its account selector.
    await page.goto("/");
    await expect(page).toHaveURL(/\/workspace\/[^/]+\/deployments/);
    await expect(page.locator('a[href="/demo"]')).toHaveCount(0);
    await openAccountSelector(page);
    await expect(page.getByRole("option", { name: "Personal Account" })).toBeVisible();
    // The personal account is the entry above, not one of the Projects.
    await expect(page.locator("[data-test=account-selector-team]").filter({ hasText: personal!.name })).toHaveCount(0);

    await page.getByRole("button", { name: "New Project" }).click();
    const dialog = page.getByRole("dialog", { name: "Set up a project" });
    await dialog.getByLabel("Project name").fill(name);
    const created = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/v1/accounts" && response.request().method() === "POST");
    await dialog.getByRole("button", { name: "Create the project" }).click();
    expect((await created).status()).toBe(200);
    const projectId = ((await (await created).json()) as { id?: string }).id;
    expect(projectId).toBeTruthy();

    // The new Project is opened, is the active account, and is listed.
    await expect(page).toHaveURL(new RegExp(`/workspace/${projectId}/deployments`));
    await expect.poll(() => activeAccount(request)).toBe(projectId);
    await openAccountSelector(page);
    await expect(page.locator("[data-test=account-selector-team]").filter({ hasText: name })).toBeVisible();

    // Switching to the personal account makes it the active one, and a reload and the start page keep it.
    await page.getByRole("option", { name: "Personal Account" }).click();
    await expect(page).toHaveURL(new RegExp(`/workspace/${personal!.id}/`));
    await expect.poll(() => activeAccount(request)).toBe(personal!.id);
    await page.reload();
    expect(await activeAccount(request)).toBe(personal!.id);
    await page.goto("/");
    await expect(page).toHaveURL(new RegExp(`/workspace/${personal!.id}/deployments`));

    // And back to the Project by its entry in the selector.
    await openAccountSelector(page);
    await page.locator("[data-test=account-selector-team]").filter({ hasText: name }).click();
    await expect(page).toHaveURL(new RegExp(`/workspace/${projectId}/`));
    await expect.poll(() => activeAccount(request)).toBe(projectId);
  });

  test("an invitation is created from the members page and revoked again", async ({ page, request, baseURL }) => {
    const api = controlApi(request, baseURL!);
    const id = await api.freshProject("members");
    const { name } = await project(request, id);

    await page.goto(`/workspace/${id}/members`);
    await expect(page.getByRole("heading", { name: "Members", level: 1 })).toBeVisible();
    await expect(page.getByRole("combobox", { name: "Switch project" })).toContainText(name);

    const dialog = await invite(page, "sam@example.test");
    await expect(dialog.getByLabel("Invitation link for sam@example.test")).toHaveValue(/\/join\?token=/);
    await dialog.getByRole("button", { name: "Close" }).first().click();
    const row = page.getByRole("row", { name: /sam@example\.test/ });
    await expect(row).toBeVisible();

    await row.getByRole("button").click();
    await page.getByRole("menuitem", { name: "Remove Invitation" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete Invitation" }).click();
    await expect(page.getByRole("row", { name: /sam@example\.test/ })).toHaveCount(0);
  });

  test("the Agents route is the Agents page of the Project", async ({ page, request, baseURL }) => {
    const id = await controlApi(request, baseURL!).freshProject("agents");
    await page.goto(`/workspace/${id}/agents`);
    await expect(page.getByRole("heading", { name: "Agents", level: 1 })).toBeVisible();
  });

  test("the conversations route gets its token from the Control API, and the gateway accepts it", async ({ page, request, baseURL }) => {
    const id = await controlApi(request, baseURL!).freshProject("conversations");
    const requested: string[] = [];
    const tokenStatus: number[] = [];
    page.on("request", (r) => requested.push(new URL(r.url()).pathname));
    page.on("response", (r) => {
      if (new URL(r.url()).pathname === `/api/v1/accounts/${id}/conversation-token`) tokenStatus.push(r.status());
    });
    await page.goto(`/workspace/${(await project(request, id)).slug}/conversations`);
    // The stack runs the gateway on the control plane's secret, so the token the Control API issues is accepted: the older
    // conversation page connects through the /robocop proxy, shows no error and does not fall back to the old session API.
    await expect(page.locator(".statusLine")).toContainText("Connected to the Project conversation service");
    await expect(page.locator("p[role=alert]")).toHaveCount(0);
    // The development server runs effects twice, so the token may be asked for more than once.
    expect(tokenStatus.length).toBeGreaterThan(0);
    expect(new Set(tokenStatus)).toEqual(new Set([200]));
    expect(requested).not.toContain("/api/protocol/token");
    expect(requested).not.toContain("/api/session");
  });

  test("a member invited by the owner signs in as another user and accepts the invitation", async ({ page, request, baseURL, browser }) => {
    const api = controlApi(request, baseURL!);
    const id = await api.freshProject("join");
    const { name } = await project(request, id);
    await page.goto(`/workspace/${id}/members`);
    const link = (await invite(page, "sam@example.test")).getByLabel("Invitation link for sam@example.test");
    await expect(link).toHaveValue(/\/join\?token=/);
    const invitationURL = await link.inputValue();

    // A context of its own, signed out: the project's stored sign-in of the owner is applied to new contexts too.
    const member = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
    try {
      const memberPage = await member.newPage();
      await memberPage.goto(invitationURL);
      await memberPage.getByRole("link", { name: /Continue with your identity provider/ }).click();
      await signInToLocalKeycloak(memberPage, "sam@example.test", process.env.PLAYWRIGHT_SAM_PASSWORD ?? "RobotelosLocal-Sam1!");
      await expect(memberPage.getByRole("heading", { name: `Join ${name}` })).toBeVisible();
      await memberPage.getByRole("button", { name: "Continue as sam@example.test" }).click();
      // The member lands in the Project, which is now one of their accounts.
      await expect(memberPage).toHaveURL(new RegExp(`/workspace/${id}/deployments`));
      await expect(memberPage.getByRole("combobox", { name: "Switch project" })).toContainText(name);
    } finally {
      await member.close();
    }
  });
});
