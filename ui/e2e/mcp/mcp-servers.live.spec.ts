import { type Page, expect, test } from '@playwright/test';

import {
  WORKSPACE_BASE,
  workspaceRoutePattern,
} from '../support/workspace-test-constants';

test.describe('Workspace MCP connection auth schemas', () => {
  test.describe.configure({ mode: 'serial' });

  async function openCreateForm(page: Page) {
    // Deep-link avoids flaking on cold starts while the servers tab waits for
    // data loaders + header (Connect Server link) to become interactive.
    await page.goto(`${WORKSPACE_BASE}/mcp/servers/new`, {
      waitUntil: 'load',
      timeout: 180_000,
    });
    await expect(page).toHaveURL(workspaceRoutePattern('mcp\\/servers\\/new'));
    await expect(page.getByTestId('mcp-server-name')).toBeVisible({
      timeout: 90_000,
    });
  }

  test('auth type selector exposes all supported schemas', async ({ page }) => {
    test.slow();
    await openCreateForm(page);

    const authTypeSelect = page.getByTestId('mcp-connection-auth-type');
    await expect(authTypeSelect).toBeVisible({ timeout: 30_000 });
    await expect(authTypeSelect).toBeEnabled({ timeout: 30_000 });
    await authTypeSelect.scrollIntoViewIfNeeded();

    // Keyboard open avoids flaky pointer hits during hydration / stacking contexts.
    await authTypeSelect.focus();
    await expect(authTypeSelect).toBeFocused();
    await page.keyboard.press('Enter');

    const authMenu = page.getByTestId('mcp-connection-auth-menu');
    await expect(authMenu).toBeVisible({ timeout: 20_000 });

    await expect(
      authMenu.getByRole('option', { name: /OAuth 2\.0/i }),
    ).toBeVisible();
    await expect(
      authMenu.getByRole('option', { name: /API Key/i }),
    ).toBeVisible();
    await expect(
      authMenu.getByRole('option', { name: /Basic Auth/i }),
    ).toBeVisible();
    await expect(
      authMenu.getByRole('option', { name: /^None$/i }),
    ).toBeVisible();

    // Do not click outside to close: with the menu open, the portaled layer can
    // intercept pointer events and this suite has no follow-up steps on the page.
  });
});
