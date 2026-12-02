import { expect, test } from '@playwright/test';

/**
 * Platform voice catalog, against the Go API.
 *
 * Deliberately covers only the **empty-catalog** paths, and deliberately writes
 * nothing:
 *
 *  * Empty is the day-one state on every environment — no sync has run — so it
 *    is the state a first user actually meets, and the one worth guarding.
 *  * No curation writes and no provider calls, so the spec is safe to run
 *    against a shared local stack and never reaches a provider.
 *
 * The approve/withdraw flows need seeded `voice_catalog` rows; those belong in a
 * follow-up spec once seed data exists.
 */
test.describe('Admin voice catalog', () => {
  test.describe.configure({ mode: 'serial' });

  test('is reachable and explains itself', async ({ page }) => {
    await page.goto('/admin/voice-catalog', { waitUntil: 'load' });

    // The Control API enforces platform-admin access before it returns catalog data.
    await expect(page).toHaveURL(/\/admin\/voice-catalog\/?(\?.*)?$/);

    await expect(
      page.getByRole('heading', { name: /voice catalog/i, level: 1 }),
    ).toBeVisible({ timeout: 60_000 });

    // The page has to say why curation exists, not just show a table.
    await expect(
      page.getByText(/only select voices approved here/i),
    ).toBeVisible();
  });

  test('reports an unsynced catalog instead of an empty table', async ({
    page,
  }) => {
    await page.goto('/admin/voice-catalog', { waitUntil: 'load' });

    await expect(page.getByText(/never synced/i)).toBeVisible({
      timeout: 60_000,
    });

    // A bare empty table would leave an admin guessing; the row says what to do.
    await expect(
      page.getByText(/the catalog is empty\. run a sync/i),
    ).toBeVisible();
  });

  test('states that a sync never changes approvals', async ({ page }) => {
    await page.goto('/admin/voice-catalog', { waitUntil: 'load' });

    // Both are real service behaviours an admin would otherwise have to guess.
    await expect(
      page.getByText(/never approves or un-approves a voice/i),
    ).toBeVisible({ timeout: 60_000 });
    await expect(
      page.getByText(/failed sync leaves the catalog unchanged/i),
    ).toBeVisible();
  });

  test('shows the URL a sync calls, read-only', async ({ page }) => {
    await page.goto('/admin/voice-catalog', { waitUntil: 'load' });

    // A wrong data-residency host fails as a plain 401 that looks like a bad key; the URL is the quick diagnosis.
    await expect(page.getByTestId('voice-sync-endpoint')).toHaveText(/^https?:\/\/.+\/v1\/voices$/, { timeout: 60_000 });
  });

  test('product offerings the filters and keeps bulk curation disabled with no selection', async ({
    page,
  }) => {
    await page.goto('/admin/voice-catalog', { waitUntil: 'load' });

    await expect(page.getByRole('combobox', { name: /provider/i })).toBeVisible(
      { timeout: 60_000 },
    );
    await expect(
      page.getByRole('combobox', { name: /language/i }),
    ).toBeVisible();
    await expect(page.getByPlaceholder(/search by name/i)).toBeVisible();

    // Bulk approve is the control that makes curation practical; with nothing
    // selected it must not be clickable.
    await expect(
      page.getByRole('button', { name: /approve selected/i }),
    ).toBeDisabled();
    await expect(
      page.getByRole('button', { name: /remove approval/i }),
    ).toBeDisabled();
  });
});
