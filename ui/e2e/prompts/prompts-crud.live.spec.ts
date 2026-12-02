import { expect, test } from '@playwright/test';

import {
  gotoPromptVersionComparePage,
  parseWorkspaceEntityId,
  readPromptVersionUuid,
} from '../support/version-compare-helpers';
import { PromptsPageObject } from './support/prompts.po';

test.describe('Workspace prompts CRUD', () => {
  test.describe.configure({ mode: 'serial' });

  test('user can create a prompt', async ({ page }) => {
    const prompts = new PromptsPageObject(page);
    await prompts.setup();

    const name = prompts.generateName('create-pr');
    const bodyMarker = `persist-prompt-${Date.now()}`;
    await prompts.createPrompt(
      name,
      `This is a prompt created by Playwright.\n${bodyMarker}`,
    );

    await prompts.expectPromptVisible(name);
    await prompts.expectPersistedPromptTemplate(name, bodyMarker);
  });

  test('update prompt shows validation when name is cleared', async ({
    page,
  }) => {
    const prompts = new PromptsPageObject(page);
    await prompts.setup();

    const name = prompts.generateName('prompt-val');
    await prompts.createPrompt(name, 'Content for validation e2e.');

    await prompts.openPromptEditor(name);
    await page.getByTestId('prompt-edit-name-input').fill('');
    await page.getByTestId('prompt-edit-form-submit').click();

    await expect(page.getByText('Name is required').first()).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText(/Prompt updated successfully/i)).toHaveCount(0);
  });

  test('saving prompt details creates a new prompt version', async ({
    page,
  }) => {
    test.setTimeout(90_000); // create, save twice, reopen: slow on a loaded machine
    const prompts = new PromptsPageObject(page);
    await prompts.setup();

    const name = prompts.generateName('prompt-version-bump');
    await prompts.createPrompt(name, 'Prompt content for version bump e2e.');

    await prompts.openPromptEditor(name);
    await prompts.expectPromptEditorCurrentVersion(1);

    // Only a change of what a version holds (the template) creates one.
    await page.locator('.template-code-editor .cm-content').first().click();
    await page.keyboard.press('ControlOrMeta+End');
    await page.keyboard.type(' plus an added sentence');
    await prompts.savePromptEditor();
    await prompts.expectPromptEditorCurrentVersion(2);

    // A rename alone is not a new version.
    const nextName = prompts.generateName('prompt-version-bump-2');
    await page.getByTestId('prompt-edit-name-input').fill(nextName);
    await prompts.savePromptEditor();
    await prompts.expectPromptVisible(nextName);
    // Open it again from the list, so the version is the server's and not the page's stale value.
    await prompts.openPromptEditor(nextName);
    await prompts.expectPromptEditorCurrentVersion(2);
  });

  test('prompt version compare page loads from query params', async ({
    page,
  }) => {
    test.setTimeout(90_000); // create, save twice, reopen: slow on a loaded machine
    const prompts = new PromptsPageObject(page);
    await prompts.setup();

    const name = prompts.generateName('prompt-compare-url');
    await prompts.createPrompt(name, 'Prompt compare baseline content.');

    await prompts.openPromptEditor(name);
    await prompts.expectPromptEditorCurrentVersion(1);

    await page.locator('.template-code-editor .cm-content').first().click();
    await page.keyboard.press('ControlOrMeta+End');
    await page.keyboard.type(' plus an added sentence');
    await prompts.savePromptEditor();
    await prompts.expectPromptEditorCurrentVersion(2);

    const promptId = parseWorkspaceEntityId(page.url(), 'prompts');
    const v1 = await readPromptVersionUuid(page, 1);
    const v2 = await readPromptVersionUuid(page, 2);

    await gotoPromptVersionComparePage({
      page,
      promptId,
      versionId1: v1,
      versionId2: v2,
    });

    await expect(page.getByTestId('prompt-comparison-view')).toBeVisible();
  });

  test('user can delete a prompt', async ({ page }) => {
    const prompts = new PromptsPageObject(page);
    await prompts.setup();

    const name = prompts.generateName('delete-pr');
    await prompts.createPrompt(name, 'Prompt to be deleted.');

    await prompts.deletePrompt(name);
    await prompts.expectPromptHidden(name);
  });
});
