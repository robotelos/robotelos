import { type Locator, type Page, expect, test } from '@playwright/test';

import { waitForHydration } from '../support/navigation';
import { controlApi } from '../support/stack';
import { promptsApi } from '../prompts/support/prompts-api';

// The account list and account page (filter by name and select one), run against
// the Go control plane. The identity journeys of the earlier TypeScript admin spec (ban, reactivate, delete a user, impersonate) are not here:
// the identity provider owns them. The writes of the platform accounts page come with their own specs.
test.describe('Admin accounts', () => {
  test.describe.configure({ mode: 'serial', timeout: 90_000 });

  test('lists the accounts and searches them by the owner email', async ({ page }) => {
    await page.goto('/admin/accounts');
    const filter = page.locator('[data-test="admin-accounts-table-filter-input"]').first();
    await expect(filter).toBeVisible({ timeout: 60_000 });
    await waitForHydration(filter);

    await filter.fill('alex@example.test');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/query=alex%40example\.test/);

    // Alex owns his personal account and every team the other tests make for him: the search finds them all.
    const row = page.getByRole('row').filter({ hasText: 'alex@example.test' }).filter({ hasText: 'Personal' });
    await expect(row).toHaveCount(1);
  });

  test('filters by account type', async ({ page }) => {
    await page.goto('/admin/accounts?account_type=personal');
    const rows = page.getByRole('row').filter({ hasText: '@' });
    await expect(rows.first()).toBeVisible({ timeout: 60_000 });
    for (const row of await rows.all()) {
      await expect(row).toContainText('Personal');
    }

    await page.goto('/admin/accounts?account_type=team');
    await expect(page.getByRole('row').filter({ hasText: 'Personal' })).toHaveCount(0);
  });

  test('opens an account and shows its members and their roles', async ({ page }) => {
    await page.goto('/admin/accounts?query=alex%40example.test&account_type=personal');
    const link = page.getByRole('row').filter({ hasText: 'alex@example.test' }).first().getByRole('link').first();
    await expect(link).toBeVisible({ timeout: 60_000 });
    await waitForHydration(link);
    await link.click();
    await page.waitForURL(/\/admin\/accounts\/[0-9a-f-]{36}/);

    await expect(page.getByText('Personal Account')).toBeVisible();
    const member = page.getByRole('row').filter({ hasText: 'alex@example.test' });
    await expect(member).toContainText('owner');
    await expect(member).toContainText('Primary owner');
  });

  test('an account that does not exist is a 404', async ({ page }) => {
    const response = await page.goto('/admin/accounts/00000000-0000-0000-0000-00000000dead');
    expect(response?.status()).toBe(404);
  });
});

// "Closed Admin Onboarding" on the Go control plane: a platform administrator creates a company
// team for an existing user and invites someone. Nothing is sent by email here: the invitation's link is shown once.
test.describe('Admin account onboarding', () => {
  // Alone, this journey passes without a retry. The suite runs files in parallel against one Next.js dev server,
  // and when several workers make it compile routes at the same moment it reloads the page, which ends a journey that
  // spans several routes. Each attempt creates a team of its own, so a retry is safe (CI retries twice as well).
  test.describe.configure({ mode: 'serial', timeout: 90_000, retries: 2 });

  async function openDialog(page: Page, triggerTestId: string, form: Locator) {
    await expect(async () => {
      if (!(await form.isVisible().catch(() => false))) {
        await page.getByTestId(triggerTestId).click({ timeout: 5_000 });
      }
      await expect(form).toBeVisible({ timeout: 3_000 });
    }).toPass({ timeout: 30_000 });
  }

  test('creates a company team, invites a member who accepts, and changes the role', async ({ page, browser, baseURL }) => {
    // Three sessions and the first compile of the join route in the Next.js dev server.
    test.setTimeout(240_000);
    const teamName = `company-${Math.random().toString(36).slice(2, 10)}`;
    await page.goto('/admin/accounts');
    const trigger = page.getByTestId('admin-create-team-account-button');
    await expect(trigger).toBeVisible({ timeout: 60_000 });
    await waitForHydration(trigger);

    const form = page.getByTestId('admin-create-team-account-form');
    await openDialog(page, 'admin-create-team-account-button', form);
    await page.getByTestId('admin-team-name-input').fill(teamName);
    await page.getByTestId('admin-team-slug-input').fill(teamName);
    await page.getByTestId('admin-team-owner-email-input').fill('alex@example.test');
    await expect(page.getByTestId('admin-team-owner-email-input')).toHaveValue('alex@example.test');
    await form.getByRole('button', { name: 'Create Company Team' }).click();
    await page.waitForURL(/\/admin\/accounts\/[0-9a-f-]{36}/, { timeout: 30_000 });

    await expect(page.getByText('Team Account')).toBeVisible();
    await expect(page.getByRole('row', { name: /alex@example\.test/ })).toBeVisible();

    const inviteForm = page.getByTestId('admin-invite-users-form');
    await waitForHydration(page.getByTestId('admin-invite-users-button'));
    await openDialog(page, 'admin-invite-users-button', inviteForm);
    await page.getByTestId('admin-invite-email-input').fill('sam@example.test');
    await expect(page.getByTestId('admin-invite-email-input')).toHaveValue('sam@example.test');
    await inviteForm.getByRole('button', { name: 'Create Invites' }).click({ timeout: 20_000 });

    const link = page.getByTestId('invitation-link');
    await expect(link).toBeVisible({ timeout: 30_000 });
    await expect(link).toContainText('sam@example.test');
    await expect(link.getByRole('textbox')).toHaveValue(/\/join\?token=[A-Za-z0-9_-]{43}$/);
    const invitationURL = await link.getByRole('textbox').inputValue();

    // Sam signs in as another user in a context of his own and accepts.
    const member = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
    try {
      const memberPage = await member.newPage();
      await memberPage.goto(invitationURL);
      await memberPage.getByRole('link', { name: /Continue with your identity provider/ }).click();
      await memberPage.locator('#username').fill('sam@example.test');
      await memberPage.locator('#password').fill(process.env.PLAYWRIGHT_SAM_PASSWORD ?? 'RobotelosLocal-Sam1!');
      await memberPage.locator('#kc-login').click();
      await expect(memberPage.getByRole('heading', { name: new RegExp(`Join ${teamName}`) })).toBeVisible({ timeout: 90_000 });
      await memberPage.getByRole('button', { name: /Continue as sam@example.test/ }).click({ timeout: 20_000 });
      // Accepting takes the person on into the account; the administrator's page then shows the new member.
      await memberPage.waitForURL((url) => !url.pathname.startsWith('/join'), { timeout: 60_000 });
    } finally {
      await member.close().catch(() => undefined);
    }

    // The administrator sees the new member and changes the role.
    await page.reload();
    const row = page.getByRole('row', { name: /sam@example\.test/ });
    await expect(row).toContainText('developer');
    const change = row.getByTestId('admin-change-role-trigger');
    await waitForHydration(change);
    const dialog = page.getByTestId('admin-update-member-role-dialog');
    await expect(async () => {
      if (!(await dialog.isVisible().catch(() => false))) await change.click({ timeout: 5_000 });
      await expect(dialog).toBeVisible({ timeout: 3_000 });
    }).toPass({ timeout: 30_000 });
    await dialog.getByTestId('admin-member-role-select').click();
    await page.getByRole('option', { name: 'maintainer' }).click();
    await dialog.getByTestId('admin-member-role-save').click();
    await expect(page.getByRole('row', { name: /sam@example\.test/ })).toContainText('maintainer');

    // The owner who created the team is the primary owner: there is no role to change for them.
    await expect(page.getByRole('row', { name: /alex@example\.test/ })).toContainText('Primary owner');
    await expect(page.getByRole('row', { name: /alex@example\.test/ }).getByTestId('admin-change-role-trigger')).toHaveCount(0);
  });

  test('refuses an owner who is not a user, with the reason', async ({ page }) => {
    await page.goto('/admin/accounts');
    const trigger = page.getByTestId('admin-create-team-account-button');
    await expect(trigger).toBeVisible({ timeout: 60_000 });
    await waitForHydration(trigger);

    const form = page.getByTestId('admin-create-team-account-form');
    await openDialog(page, 'admin-create-team-account-button', form);
    await page.getByTestId('admin-team-name-input').fill('Ghost Team');
    await page.getByTestId('admin-team-owner-email-input').fill('nobody@example.test');
    await expect(page.getByTestId('admin-team-owner-email-input')).toHaveValue('nobody@example.test');
    await form.getByRole('button', { name: 'Create Company Team' }).click();

    await expect(form.getByText(/no user has that email/i)).toBeVisible({ timeout: 30_000 });
    await expect(page).toHaveURL(/\/admin\/accounts\/?(\?.*)?$/);
  });
});

// "delete team account flow": the typed CONFIRM, the dialog that stays open on a wrong one, and
// the redirect to the list. Go deletes only an account that owns nothing, so the flow also covers the refusal that lists
// what an account still owns. The teams are made through the API, as the live tests do.
test.describe('Admin account deletion', () => {
  test.describe.configure({ mode: 'serial', timeout: 90_000, retries: 2 });

  async function openDelete(page: Page, accountId: string) {
    await page.goto(`/admin/accounts/${accountId}`);
    const trigger = page.getByTestId('admin-delete-account-button');
    await expect(trigger).toBeVisible({ timeout: 60_000 });
    await waitForHydration(trigger);
    const heading = page.getByRole('heading', { name: 'Delete Account' });
    await expect(async () => {
      if (!(await heading.isVisible().catch(() => false))) await trigger.click({ timeout: 5_000 });
      await expect(heading).toBeVisible({ timeout: 3_000 });
    }).toPass({ timeout: 30_000 });
  }

  test('deletes a team that owns nothing after CONFIRM is typed', async ({ page, request, baseURL }) => {
    const accountId = await controlApi(request, baseURL!).freshProject('delete');
    await openDelete(page, accountId);

    // A wrong confirmation does not delete: the dialog stays open.
    await page.fill('[placeholder="Type CONFIRM to confirm"]', 'WRONG');
    await page.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Delete Account' })).toBeVisible();

    await page.fill('[placeholder="Type CONFIRM to confirm"]', 'CONFIRM');
    await page.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(page).toHaveURL(/\/admin\/accounts\/?(\?.*)?$/, { timeout: 60_000 });

    const response = await page.goto(`/admin/accounts/${accountId}`);
    expect(response?.status()).toBe(404);
  });

  test('refuses a team that owns something and says what', async ({ page, request, baseURL }) => {
    const accountId = await controlApi(request, baseURL!).freshProject('delete-owned');
    await promptsApi(request, baseURL!).create(accountId, `owned-${Date.now().toString(36)}`);
    await openDelete(page, accountId);

    await page.fill('[placeholder="Type CONFIRM to confirm"]', 'CONFIRM');
    await page.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(page.getByTestId('admin-delete-account-error')).toContainText(/still owns: .*prompts/, { timeout: 30_000 });

    // The account is still there.
    const response = await page.goto(`/admin/accounts/${accountId}`);
    expect(response?.status()).toBe(200);
  });
});
