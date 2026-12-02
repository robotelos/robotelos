import { expect, test } from '@playwright/test';

const keycloak = process.env.ROBOTELOS_E2E_KEYCLOAK_URL ?? 'http://127.0.0.1:8081';

/**
 * Platform MCP OAuth clients, against the Go API, where Keycloak is the authorization
 * server.
 *
 * The stack is shared with the MCP connect
 * journey, which registers clients of its own, so the empty state cannot be asserted. What is checked:
 * the page is reachable and names the mechanism, the two empty messages are told apart, and the columns an operator
 * judges a stranger by are there. Also: a client registers itself with Keycloak by Dynamic Client Registration
 * (as Codex does), shows up pending, and is trusted, blocked, reset and deleted from the page.
 */
test.describe('Admin MCP OAuth clients', () => {
  test.describe.configure({ mode: 'serial' });

  test('is reachable and says where these rows come from', async ({ page }) => {
    await page.goto('/admin/mcp-oauth-clients', { waitUntil: 'load' });

    await expect(page).toHaveURL(/\/admin\/mcp-oauth-clients\/?(\?.*)?$/);

    await expect(page.getByRole('heading', { name: /mcp oauth clients/i, level: 1 })).toBeVisible({ timeout: 60_000 });

    // These rows are created by strangers, not by an operator. Naming the mechanism is what makes an unfamiliar client
    // id unalarming.
    await expect(page.getByText(/dynamic client registration/i)).toBeVisible();
  });

  test('distinguishes "none match the filters" from "none registered"', async ({ page }) => {
    await page.goto('/admin/mcp-oauth-clients?query=no-client-has-this-name', { waitUntil: 'load' });

    await expect(page.getByText('Self-registered clients')).toBeVisible({ timeout: 60_000 });

    // Filtered, so it must be the second message and not the first: swapping them tells an operator the opposite of the
    // truth about their own platform.
    await expect(page.getByText(/no clients match the current filters/i)).toBeVisible();
    await expect(page.getByText(/no clients have self-registered yet/i)).toHaveCount(0);
  });

  test('shows the columns an operator judges a stranger by', async ({ page }) => {
    await page.goto('/admin/mcp-oauth-clients', { waitUntil: 'load' });

    await expect(page.locator('[data-test="mcp-oauth-clients-table"]')).toBeVisible({ timeout: 60_000 });

    // Redirect URIs is the load-bearing one: it is where a token would be sent, so it is how a suspicious registration
    // is recognised at all. Access is what trusting a client changes.
    for (const name of [/redirect uris/i, /access/i, /sessions/i, /status/i]) {
      await expect(page.getByRole('columnheader', { name })).toBeVisible();
    }
  });

  test('a client that registers itself is reviewed: trust, block, reset, delete', async ({ page, request }) => {
    const name = `Codex e2e ${Date.now()}`;
    const registration = await request.post(`${keycloak}/realms/robotelos/clients-registrations/openid-connect`, {
      data: {
        client_name: name,
        redirect_uris: ['http://127.0.0.1:33444/callback'],
        grant_types: ['authorization_code', 'refresh_token'],
        response_types: ['code'],
        token_endpoint_auth_method: 'none',
      },
    });
    expect(registration.status()).toBe(201);

    await page.goto(`/admin/mcp-oauth-clients?query=${encodeURIComponent(name)}`, { waitUntil: 'load' });
    const row = page.getByRole('row').filter({ hasText: name });
    await expect(row).toBeVisible({ timeout: 60_000 });

    // A new client may read and nothing else.
    await expect(row.getByText('Pending review')).toBeVisible();
    await expect(row.getByText('Read only')).toBeVisible();
    await expect(row.getByText('http://127.0.0.1:33444/callback')).toBeVisible();

    await row.getByRole('button', { name: 'Trust', exact: true }).click();
    await expect(row.getByText('Trusted', { exact: true })).toBeVisible({ timeout: 30_000 });
    await expect(row.getByText('Read and write')).toBeVisible();

    await row.getByRole('button', { name: 'Block', exact: true }).click();
    await expect(row.getByText('Blocked', { exact: true })).toBeVisible({ timeout: 30_000 });

    await row.getByRole('button', { name: 'Reset', exact: true }).click();
    await expect(row.getByText('Pending review')).toBeVisible({ timeout: 30_000 });
    await expect(row.getByText('Read only')).toBeVisible();

    // Deleting asks first, and then the registration is gone.
    await row.getByRole('button', { name: new RegExp(`delete ${name}`, 'i') }).click();
    await page.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(page.getByRole('row').filter({ hasText: name })).toHaveCount(0, { timeout: 30_000 });
  });
});