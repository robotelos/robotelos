import { expect, test } from '@playwright/test';

import { AgentsPageObject } from './support/agents.po';

test.describe('Workspace agents CRUD', () => {
  test.describe.configure({ mode: 'serial' });

  test('agent description persists after reload', async ({ page }) => {
    const agents = new AgentsPageObject(page);
    await agents.setup();

    const name = agents.generateName('agent-desc-reload');
    const description =
      'Playwright description persistence marker — reload should keep this text';
    await agents.createAgent({
      name,
      description,
      category: 'testing',
    });

    await agents.expectAgentDescriptionAfterReload(description);
    await agents.expectVisible(name);
  });

  test('update agent shows validation when name is cleared', async ({
    page,
  }) => {
    const agents = new AgentsPageObject(page);
    await agents.setup();

    const name = agents.generateName('agent-val');
    await agents.createAgent({
      name,
      description: 'For validation e2e',
      category: 'testing',
    });

    await agents.openAgentEditor(name);
    await page.getByTestId('agent-edit-name-input').fill('');
    // #1880: the bar above the page saves; an emptied name is a change.
    await page.getByTestId('agent-unsaved-changes-save').click();

    await expect(page.getByText('Name is required').first()).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText(/Changes saved/i)).toHaveCount(0);
  });

  test('saving edits keeps a draft until the user creates a version', async ({
    page,
  }) => {
    const agents = new AgentsPageObject(page);
    await agents.setup();

    const name = agents.generateName('version-bump-agent');
    await agents.createAgent({
      name,
      description: 'Agent for version bump e2e',
      category: 'testing',
    });

    await agents.expectCurrentAgentReleaseLabel(1);

    const nextName = agents.generateName('version-bump-agent-updated');
    await agents.updateAgent(name, nextName, 'testing-v2');

    // A rename and a category are not part of a version: they leave the draft alone,
    // and version 1 still holds every saved change.
    await agents.expectEveryChangeReleased(1);
    await agents.expectReleaseVersions([1]);
    await agents.expectCurrentAgentReleaseLabel(1);

    // A change of what a version holds (the model settings) writes the draft.
    const agentPath = /^(\/workspace\/[^/]+\/agents\/[^/?#]+)/.exec(
      new URL(page.url()).pathname,
    )?.[1];
    expect(agentPath).toBeTruthy();
    await page.goto(`${agentPath}/settings/model`);
    await expect(page.locator('#temperature')).toBeVisible({ timeout: 30_000 });
    await page.locator('#temperature').fill('1.4');
    await page.getByTestId('agent-unsaved-changes-save').click();
    await expect(page.getByText(/Changes saved/i).first()).toBeVisible();

    // Saving wrote the draft: version 1 is still the only one, and the header still
    // names it.
    await agents.expectUnreleasedChanges();
    await agents.expectReleaseVersions([1]);
    await agents.expectCurrentAgentReleaseLabel(1);

    // Create version snapshots the draft into version 2, once.
    await agents.createVersion(2);
    await agents.expectReleaseVersions([1, 2]);
    await agents.expectEveryChangeReleased(2);
    await agents.expectCurrentAgentReleaseLabel(2);
    await agents.expectVisible(nextName);
  });
});
