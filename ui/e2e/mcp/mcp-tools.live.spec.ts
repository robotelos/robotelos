// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { WORKSPACE_BASE, workspaceRoutePattern } from "../support/workspace-test-constants";

test.describe("workspace MCP tools", () => {
  test.describe.configure({ mode: "serial" });

  test("tools tab lists tools and opens the test page of one", async ({ page }) => {
    await page.goto(WORKSPACE_BASE + "/mcp?tab=tools", { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(workspaceRoutePattern("mcp\\?tab=tools"));

    const inspectButtons = page.getByRole("button", { name: /view details/i });
    const testLinks = page.getByRole("link", { name: /test tool/i });

    // Without any registered tool the tab only needs to show its heading.
    if ((await inspectButtons.count()) === 0) {
      await expect(page.getByText(/MCP Tools|Tools/i).first()).toBeVisible();
      return;
    }

    await expect(inspectButtons.first()).toBeVisible();
    await testLinks.first().click();
    await expect(page).toHaveURL(workspaceRoutePattern("mcp\/tools\/.+\/test"));
    expect(page.url()).not.toContain("[account]");

    const manifest = page.getByRole("link", { name: /^Manifest$/ });
    if (await manifest.isVisible()) {
      await manifest.click();
      await expect(page).toHaveURL(workspaceRoutePattern("mcp\/tools\/.+\/compensation"));
      expect(page.url()).not.toContain("[account]");
    }
  });
});
