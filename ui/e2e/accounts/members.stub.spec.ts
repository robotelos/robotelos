// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, stub, type Call } from "./support/stub";

// The members page at /workspace/<account>/members, on a stubbed Control API.

async function openMembers(page: import("@playwright/test").Page) {
  await page.goto(`/workspace/${ACCOUNT}/members`);
  await expect(page.getByText("Sam Maintainer")).toBeVisible();
}

test("the members table shows who is in the project, with their roles", async ({ page }) => {
  await stub(page);
  await openMembers(page);

  await expect(page.getByRole("heading", { name: "Members", level: 1 })).toBeVisible();
  const alex = page.getByRole("row", { name: /Alex Example/ });
  await expect(alex).toContainText("You");
  await expect(alex).toContainText("Owner");
  await expect(alex).toContainText("Primary Owner");
  await expect(page.getByRole("row", { name: /Sam Maintainer/ })).toContainText("Maintainer");
  // A member without a display name is shown by the part of the email before the @.
  await expect(page.getByRole("row", { name: /dee@example.test/ })).toContainText("dee");

  await page.getByPlaceholder("Search members").fill("maint");
  await expect(page.getByRole("row", { name: /Sam Maintainer/ })).toBeVisible();
  await expect(page.getByRole("table").getByText("Alex Example")).toHaveCount(0);
});

test("pending invitations show their status, expired ones apart", async ({ page }) => {
  await stub(page);
  await openMembers(page);

  await expect(page.getByRole("row", { name: /pat@example.test/ })).toContainText("Active");
  await expect(page.getByRole("row", { name: /old@example.test/ })).toContainText("Expired");
});

test("an invitation is created with the chosen role, and its link is shown to be copied", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls });
  await openMembers(page);

  await page.getByRole("button", { name: "Invite people" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "Bring people into your project" })).toBeVisible();
  await dialog.getByPlaceholder("member@email.com").fill("Newbie@Example.test");
  await dialog.getByRole("button", { name: "Send invitations" }).click();

  // Nothing is sent by mail: the dialog turns into the link of each invitation.
  await expect(dialog.getByRole("heading", { name: "Invitation links" })).toBeVisible();
  await expect(dialog.getByLabel("Invitation link for Newbie@Example.test")).toHaveValue(/\/join\?token=tok-Newbie$/);
  expect(calls).toEqual([{ method: "POST", path: `/api/v1/accounts/${ACCOUNT}/invitations`, body: { email: "Newbie@Example.test", accountRole: "developer" } }]);

  await dialog.getByRole("button", { name: "Close" }).first().click();
  // The list is read again and now has the invitation.
  await expect(page.getByRole("row", { name: /Newbie@Example.test/ })).toContainText("Developer");
});

test("a maintainer may invite to their own role and below, not to Owner", async ({ page }) => {
  await stub(page, { role: "maintainer" });
  await openMembers(page);

  await page.getByRole("button", { name: "Invite people" }).click();
  await page.getByRole("combobox").last().click();
  const options = page.getByRole("option");
  await expect(options).toHaveText(["Maintainer", "Developer", "Reporter", "Operator"]);
});

test("a refusal of the Control API is told, and no link is shown", async ({ page }) => {
  await stub(page, { refuse: { status: 403, message: "invitation not allowed" } });
  await openMembers(page);

  await page.getByRole("button", { name: "Invite people" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByPlaceholder("member@email.com").fill("nope@example.test");
  await dialog.getByRole("button", { name: "Send invitations" }).click();

  await expect(dialog.getByText("These invitations could not be created: nope@example.test")).toBeVisible();
  await expect(dialog.getByRole("heading", { name: "Invitation links" })).toHaveCount(0);
});

test("an invitation is revoked after a confirmation", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls });
  await openMembers(page);

  await page.getByRole("row", { name: /pat@example.test/ }).getByRole("button").click();
  await page.getByRole("menuitem", { name: "Remove Invitation" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("This removes the invitation");
  await dialog.getByRole("button", { name: "Delete Invitation" }).click();

  await expect(page.getByRole("row", { name: /pat@example.test/ })).toHaveCount(0);
  expect(calls).toEqual([{ method: "DELETE", path: `/api/v1/accounts/${ACCOUNT}/invitations/i-active`, body: null }]);
});

test("an expired invitation is renewed by inviting the same email and role again", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls });
  await openMembers(page);

  await page.getByRole("row", { name: /old@example.test/ }).getByRole("button").click();
  await page.getByRole("menuitem", { name: "Renew Invitation" }).click();
  const dialog = page.getByRole("alertdialog");
  await dialog.getByRole("button", { name: "Renew Invitation" }).click();

  await expect(dialog.getByLabel("Invitation link for old@example.test")).toHaveValue(/\/join\?token=tok-old$/);
  expect(calls).toEqual([{ method: "POST", path: `/api/v1/accounts/${ACCOUNT}/invitations`, body: { email: "old@example.test", accountRole: "reporter" } }]);
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(page.getByRole("row", { name: /old@example.test/ })).toContainText("Active");
});

test("a person who may not invite sees the people but no way to invite or revoke", async ({ page }) => {
  await stub(page, { role: "reporter", canManageInvitations: false });
  await openMembers(page);

  await expect(page.getByRole("button", { name: "Invite people" })).toHaveCount(0);
  await expect(page.getByRole("row", { name: /pat@example.test/ }).getByRole("button")).toHaveCount(0);
});

test("a project the person is not a member of says so", async ({ page }) => {
  await stub(page);
  // Registered after the stub, so it answers first.
  await page.route("**/api/v1/accounts/*/members", (route) => route.fulfill({ status: 404, json: { code: 5, message: "account not found" } }));
  await page.goto(`/workspace/${ACCOUNT}/members`);
  await expect(page.getByText("There is no such project, or you are not one of its members.")).toBeVisible();
});

test("in German the page speaks German", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await expect(page.getByRole("heading", { name: "Mitglieder", level: 1 })).toBeVisible();
  await expect(page.getByText("Verwalten Sie die Personen, die zu diesem Projekt gehören.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Personen einladen" })).toBeVisible();
  await expect(page.getByRole("row", { name: /pat@example.test/ })).toContainText("Aktiv");
  await expect(page.getByRole("row", { name: /old@example.test/ })).toContainText("Abgelaufen");
});
