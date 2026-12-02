import { expect, test } from '@playwright/test';

import {
  gotoSkillVersionComparePage,
  parseWorkspaceEntityId,
  readSkillVersionUuid,
} from '../support/version-compare-helpers';
import { SkillsPageObject } from './support/skills.po';

test.describe('Workspace skills CRUD', () => {
  test.describe.configure({ mode: 'serial' });

  test('user can create a skill', async ({ page }) => {
    const skills = new SkillsPageObject(page);
    await skills.setup();

    const name = skills.generateName('create-skill');
    const instructionMarker = `persist-skill-${Date.now()}`;
    await skills.createSkill({
      name,
      description: 'Test skill created via Playwright',
      instructions: `You are a helpful assistant.\n${instructionMarker}`,
    });

    await skills.expectSkillVisible(name);
    await skills.expectPersistedSkillInstructions(name, instructionMarker);
  });

  test('update skill shows validation for invalid name pattern', async ({
    page,
  }) => {
    const skills = new SkillsPageObject(page);
    await skills.setup();

    const name = skills.generateName('skill-val');
    await skills.createSkill({
      name,
      description: 'For validation',
      instructions: 'You are a helpful assistant.',
    });

    await skills.openSkillEditor(name);
    // Native `required` on the name input blocks submit when empty; use a value that fails Zod regex instead.
    // Edit form label is not wired with htmlFor, so use the registered field name like other skill editor tests.
    await page.getByTestId('skill-edit-name-input').fill('Invalid_Name!');
    await page.getByTestId('skill-edit-form-submit').click();

    await expect(
      page.getByText(/Name must contain only lowercase/i).first(),
    ).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(/Skill updated successfully/i)).toHaveCount(0);
  });

  test('saving skill details creates a new skill version', async ({ page }) => {
    test.setTimeout(90_000); // create, save twice, reopen: slow on a loaded machine
    const skills = new SkillsPageObject(page);
    await skills.setup();

    const name = skills.generateName('skill-version-bump');
    await skills.createSkill({
      name,
      description: 'Skill for version bump e2e',
      instructions: 'You are a helpful assistant.',
    });

    await skills.openSkillEditor(name);
    await skills.expectSkillEditorCurrentVersion(1);

    // Only a change of what a version holds (here an example) creates one.
    await page
      .getByPlaceholder(/e.g., Example 1/i)
      .first()
      .fill('A changed example interaction');
    await skills.saveSkillEditor();
    // The page may leave for the list after a save: open the editor again.
    await skills.openSkillEditor(name);
    await skills.expectSkillEditorCurrentVersion(2);

    // A rename alone is not a new version.
    const nextName = skills.generateName('skill-version-bump-2');
    await page.getByTestId('skill-edit-name-input').fill(nextName);
    await skills.saveSkillEditor();
    await skills.expectSkillVisible(nextName);
    // Open it again from the list, so the version is the server's and not the page's stale value.
    await skills.openSkillEditor(nextName);
    await skills.expectSkillEditorCurrentVersion(2);
  });

  test('skill version compare page loads from query params', async ({
    page,
  }) => {
    test.setTimeout(90_000); // create, save twice, reopen: slow on a loaded machine
    const skills = new SkillsPageObject(page);
    await skills.setup();

    const name = skills.generateName('skill-compare-url');
    await skills.createSkill({
      name,
      description: 'Skill for compare URL e2e',
      instructions: 'You are a helpful assistant.',
    });

    await skills.openSkillEditor(name);
    await skills.expectSkillEditorCurrentVersion(1);

    await page
      .getByPlaceholder(/e.g., Example 1/i)
      .first()
      .fill('A changed example interaction');
    await skills.saveSkillEditor();
    // The page may leave for the list after a save: open the editor again.
    await skills.openSkillEditor(name);
    await skills.expectSkillEditorCurrentVersion(2);

    const skillId = parseWorkspaceEntityId(page.url(), 'skills');
    const v1 = await readSkillVersionUuid(page, 1);
    const v2 = await readSkillVersionUuid(page, 2);

    await gotoSkillVersionComparePage({
      page,
      skillId,
      versionId1: v1,
      versionId2: v2,
    });

    await expect(page.getByTestId('skill-comparison-view')).toBeVisible();
  });

  test('user can delete a skill', async ({ page }) => {
    const skills = new SkillsPageObject(page);
    await skills.setup();

    const name = skills.generateName('delete-skill');
    await skills.createSkill({
      name,
      description: 'Skill to be deleted',
      instructions: 'You are a helpful assistant.',
    });

    await skills.deleteSkill(name);
    await skills.expectSkillHidden(name);
  });
});
