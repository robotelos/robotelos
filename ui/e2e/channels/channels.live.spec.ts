// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from '@playwright/test';

import { gotoAndWaitForPage, waitForHydration } from '../support/navigation';
import {
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../support/workspace-test-constants';

// Browser tests for the Channels page: they cover what the page does.
test.describe('Workspace channels', () => {
  test.describe.configure({ mode: 'serial' });
  // The first visit of a route compiles it in the Next.js dev server, then the form has to hydrate.
  test.describe.configure({ timeout: 90_000 });

  const addButton = (page: Page) => page.getByRole('button', { name: /Add channel/i });
  const rowOf = (page: Page, text: string) => page.getByRole('row').filter({ hasText: text }).first();

  async function gotoList(page: Page) {
    await gotoAndWaitForPage({
      page,
      url: `${WORKSPACE_BASE}/channels`,
      urlPattern: workspaceRoutePattern('channels(?:\\?|$)'),
      ready: addButton(page),
    });
    await waitForHydration(addButton(page));
  }

  async function openCreateDialog(page: Page) {
    const dialog = page.getByRole('dialog');
    await expect(async () => {
      if (!(await dialog.isVisible().catch(() => false))) {
        await addButton(page).click({ timeout: 5_000 });
      }
      await expect(dialog).toBeVisible({ timeout: 3_000 });
    }).toPass({ timeout: 30_000 });
    return dialog;
  }

  test('a workspace starts with the default channels in their order', async ({ page }) => {
    await gotoList(page);
    const keys = page.getByRole('row').locator('td:first-child span.font-mono');
    await expect(keys.nth(0)).toHaveText('app');
    await expect(keys.nth(1)).toHaveText('web');
    await expect(keys.nth(2)).toHaveText('phone');
    await expect(keys.nth(3)).toHaveText('ivr');
  });

  test('an owner adds a channel, changes its name and removes it', async ({ page }) => {
    const key = createCrudName('chan').toLowerCase().replace(/[^a-z0-9_]/g, '_').replace(/^[^a-z]+/, 'c');
    const name = `Name ${key}`;
    await gotoList(page);

    const dialog = await openCreateDialog(page);
    await dialog.getByLabel(/Channel key/i).fill(key);
    await dialog.getByLabel(/Display name/i).fill(name);
    await expect(dialog.getByLabel(/Channel key/i)).toHaveValue(key);
    await dialog.getByRole('button', { name: /^Save$/i }).click();
    await expect(page.getByText('Channel created')).toBeVisible({ timeout: 15_000 });
    await expect(rowOf(page, key)).toContainText(name);
    await expect(rowOf(page, key)).toContainText('On');

    // Edit: the key is shown but cannot change; the name and the enabled flag can.
    await rowOf(page, key).getByRole('button').click();
    await page.getByRole('menuitem', { name: /Edit/i }).click();
    const edit = page.getByRole('dialog');
    await expect(edit.getByText(key)).toBeVisible();
    await expect(edit.getByLabel(/Channel key/i)).toHaveCount(0);
    const renamed = `${name} renamed`;
    await edit.getByLabel(/Display name/i).fill(renamed);
    await edit.getByLabel(/Enabled/i).click();
    await edit.getByRole('button', { name: /^Save$/i }).click();
    await expect(page.getByText('Channel updated')).toBeVisible({ timeout: 15_000 });
    await expect(rowOf(page, key)).toContainText(renamed);
    await expect(rowOf(page, key)).toContainText('Off');

    await rowOf(page, key).getByRole('button').click();
    await page.getByRole('menuitem', { name: /Delete/i }).click();
    await page.getByTestId('confirm-delete-submit').click();
    await expect(page.getByText('Channel removed')).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole('row').filter({ hasText: key })).toHaveCount(0);
  });

  test('the skill editor offers the enabled channels of the workspace and no others', async ({ page }) => {
    const key = `skillch_${Date.now().toString(36)}`;
    const skillChannel = (key: string) => page.locator('label').filter({ hasText: `(${key})` });
    const openWizard = async () => {
      await gotoAndWaitForPage({
        page,
        url: `${WORKSPACE_BASE}/skills/new`,
        urlPattern: workspaceRoutePattern('skills\/new'),
        ready: page.getByTestId('skill-wizard-name-input'),
      });
    };

    await gotoList(page);
    const dialog = await openCreateDialog(page);
    await dialog.getByLabel(/Channel key/i).fill(key);
    await dialog.getByLabel(/Display name/i).fill('Skill channel');
    await expect(dialog.getByLabel(/Channel key/i)).toHaveValue(key);
    await dialog.getByRole('button', { name: /^Save$/i }).click();
    await expect(page.getByText('Channel created')).toBeVisible({ timeout: 15_000 });

    await openWizard();
    await expect(skillChannel(key)).toBeVisible();
    await expect(skillChannel('web')).toBeVisible();
    // Channels the workspace never configured are not offered.
    await expect(skillChannel('whatsapp')).toHaveCount(0);
    await expect(skillChannel('slack')).toHaveCount(0);

    await gotoList(page);
    await rowOf(page, key).getByRole('button').click();
    await page.getByRole('menuitem', { name: /Edit/i }).click();
    const edit = page.getByRole('dialog');
    await edit.getByLabel(/Enabled/i).click();
    await edit.getByRole('button', { name: /^Save$/i }).click();
    await expect(page.getByText('Channel updated')).toBeVisible({ timeout: 15_000 });

    await openWizard();
    await expect(skillChannel('web')).toBeVisible();
    await expect(skillChannel(key)).toHaveCount(0);
  });

  test('a key that is already in use is refused with its reason', async ({ page }) => {
    await gotoList(page);
    const dialog = await openCreateDialog(page);
    await dialog.getByLabel(/Channel key/i).fill('web');
    await dialog.getByLabel(/Display name/i).fill('Web again');
    await expect(dialog.getByLabel(/Channel key/i)).toHaveValue('web');
    await dialog.getByRole('button', { name: /^Save$/i }).click();
    await expect(page.getByText(/already exists/i)).toBeVisible({ timeout: 15_000 });
    await expect(dialog).toBeVisible();
  });
});
