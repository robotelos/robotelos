// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

const user = {
  user_id: "11111111-1111-4111-8111-111111111111",
  email: "alex@example.test",
  display_name: "Alex Example",
};

const projectAccount = {
  id: "22222222-2222-4222-8222-222222222222",
  name: "Northwind",
  slug: "northwind",
  is_personal_account: false,
  account_role: "owner",
};

test("loads conversation identity and account from Control API resources", async ({ page }) => {
  const requestedPaths: string[] = [];
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    requestedPaths.push(path);
    if (path === "/api/v1/users/me") {
      await route.fulfill({ json: { userId: user.user_id, email: user.email, displayName: user.display_name, activeAccountId: projectAccount.id } });
      return;
    }
    if (path === "/api/v1/accounts") {
      await route.fulfill({ json: { accounts: [{ id: projectAccount.id, name: projectAccount.name, slug: projectAccount.slug, isPersonalAccount: false, accountRole: "owner" }] } });
      return;
    }
    if (path === `/api/v1/accounts/${projectAccount.id}/conversation-token` && request.method() === "POST") {
      await route.fulfill({ status: 400, json: { code: 9, message: "conversation access is not configured", details: [] } });
      return;
    }
    await route.fulfill({ status: 404 });
  });

  await page.goto(`/workspace/${projectAccount.slug}/conversations`);
  await expect(page.locator("p[role=alert]")).toContainText("Conversation access is not configured on the Go API.");
  expect(requestedPaths).toContain(`/api/v1/accounts/${projectAccount.id}/conversation-token`);
  expect(requestedPaths).not.toContain("/api/protocol/token");
  expect(requestedPaths).toContain("/api/v1/users/me");
  expect(requestedPaths).toContain("/api/v1/accounts");
  expect(requestedPaths).not.toContain("/api/session");
});
