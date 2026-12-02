import { Page, expect } from '@playwright/test';

import { eventually, gotoAndWaitForPage, waitForHydration } from '../../support/navigation';
import {
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class MockUsersPageObject {
  constructor(private readonly page: Page) {}

  generateName(prefix = 'mock-user') {
    return createCrudName(prefix);
  }

  generateUserId(prefix = 'mock-user-id') {
    return createCrudName(prefix);
  }

  async setup() {
    await this.gotoList();
  }

  async gotoList() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/tests/mock_users`,
      urlPattern: workspaceRoutePattern('tests\\/mock_users(?:\\?|$)'),
      ready: this.page.getByRole('button', {
        name: /New Mock User|Neuer Mock-Benutzer/i,
      }),
    });
  }

  async gotoFiltered(name: string) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/tests/mock_users?query=${encodeURIComponent(name)}`,
      urlPattern: workspaceRoutePattern('tests\\/mock_users(?:\\?|$)'),
      ready: this.page.getByRole('button', {
        name: /New Mock User|Neuer Mock-Benutzer/i,
      }),
    });
  }

  async createMockUser(
    name: string,
    userId: string,
    description?: string,
    options?: { scope?: 'team' | 'personal' },
  ) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/tests/mock_users/new`,
      urlPattern: workspaceRoutePattern('tests\\/mock_users\\/new'),
      ready: this.page.getByPlaceholder('Enter mock user name'),
    });
    await waitForHydration(this.page.getByPlaceholder('Enter mock user name'));

    // A click before React hydrates opens nothing, and a controlled field filled before it is reset.
    // So choose the visibility first, clicking until its list opens: that proves the form is live.
    const visibility = this.page.getByRole('combobox', { name: /Workspace visibility/i });
    const choice = this.page.getByRole('option', {
      name: options?.scope === 'personal' ? /^Personal$/i : /^Team$/i,
    });
    await expect(async () => {
      if (!(await choice.isVisible().catch(() => false))) {
        await visibility.click({ timeout: 10_000 });
      }
      await expect(choice).toBeVisible({ timeout: 5_000 });
    }).toPass({ timeout: 60_000, intervals: [500, 1_000, 2_000] });
    await choice.click();

    const nameField = this.page.getByPlaceholder('Enter mock user name');
    await nameField.fill(name);
    await expect(nameField).toHaveValue(name);

    await this.page
      .getByPlaceholder('Enter user ID for bot to use')
      .fill(userId);

    if (description) {
      await this.page
        .getByPlaceholder('Enter description (optional)')
        .fill(description);
    }

    // A reload by the dev server (a route compiled late) empties the form, and a submit then goes out as a
    // plain GET. Confirm what was typed still stands.
    await expect(nameField).toHaveValue(name);
    await expect(this.page.getByPlaceholder('Enter user ID for bot to use')).toHaveValue(userId);
    await this.page.waitForTimeout(300);
    await this.page.locator('form button[type="submit"]').click();

    await expect(async () => {
      const onList = workspaceRoutePattern('tests\\/mock_users(?:\\?|$)').test(
        this.page.url(),
      );
      if (onList) {
        return;
      }
      const rootError = this.page.locator('.text-red-600').first();
      if (await rootError.isVisible().catch(() => false)) {
        throw new Error(
          `Mock user create failed: ${(await rootError.textContent()) ?? 'unknown error'}`,
        );
      }
      const toastError = this.page
        .locator('[data-sonner-toast][data-type="error"]')
        .first();
      if (await toastError.isVisible().catch(() => false)) {
        throw new Error(
          `Mock user create failed: ${(await toastError.textContent()) ?? 'unknown error'}`,
        );
      }
      throw new Error(`Still on create page: ${this.page.url()}`);
    }).toPass({
      timeout: 60_000,
      intervals: [500, 1_000, 2_000],
    });
  }

  async updateMockUser(name: string, newName: string) {
    await this.gotoFiltered(name);

    const href = await this.page
      .getByRole('link', { name })
      .getAttribute('href');
    expect(href).toBeTruthy();
    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('tests\\/mock_users\\/[a-zA-Z0-9-]+'),
      ready: this.page.getByPlaceholder('Enter mock user name'),
    });
    await waitForHydration(this.page.getByPlaceholder('Enter mock user name'));

    // Filled again until it holds: React resets a controlled field that was filled before it hydrated.
    const nameField = this.page.getByPlaceholder('Enter mock user name');
    await expect(async () => {
      await nameField.fill(newName);
      await this.page.waitForTimeout(500);
      await expect(nameField).toHaveValue(newName, { timeout: 1_000 });
    }).toPass({ timeout: 30_000 });
    await this.page.locator('button[type="submit"]').click();

    await expect(
      this.page.getByText(/Mock user updated successfully/i),
    ).toBeVisible({ timeout: 15000 });
  }

  async deleteMockUser(name: string) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name });
    await waitForHydration(row.getByRole('button'));
    await row.getByRole('button').click();
    await this.page.getByRole('menuitem', { name: /Delete/i }).click();
    await this.page.getByRole('button', { name: /^Delete$/i }).click();
    await this.page.waitForSelector('[role="dialog"]', {
      state: 'detached',
      timeout: 15000,
    });
  }

  async expectVisible(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name).first()).toBeVisible();
    });
  }

  async expectHidden(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name)).toHaveCount(0);
    });
  }

  async expectListVisibility(name: string, label: 'Team' | 'Personal') {
    await eventually(async () => {
      await this.gotoFiltered(name);
      const row = this.page.getByRole('row').filter({ hasText: name }).first();
      await expect(row.getByText(label, { exact: true })).toBeVisible();
    });
  }

  /** Version column index matches `mock-users-table` column order. */
  async expectMockUserListVersion(name: string, version: number) {
    await this.gotoFiltered(name);
    const row = this.page.getByRole('row').filter({ hasText: name });
    await expect(row.getByTestId('mock-user-row-version')).toHaveText(
      String(version),
    );
  }
}
