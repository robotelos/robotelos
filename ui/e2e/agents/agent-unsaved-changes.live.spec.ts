import { expect, test } from '@playwright/test';

import { gotoAndWaitForPage } from '../support/navigation';
import {
  WORKSPACE_PUBLISHER_BASE,
  WORKSPACE_PUBLISHER_SLUG,
  publisherRoutePattern,
} from '../support/workspace-test-constants';
import { createWorkspaceAgent } from './support/agents-api';
import { AgentsPageObject } from './support/agents.po';

/**
 * #1880: an agent's unsaved changes are kept while you move between its
 * pages and after a reload, marked with a dot on the menu entry, and saved
 * together from one bar.
 *
 * @covers /agents/[id]/settings/general
 * @covers /agents/[id]/settings/model
 */
test.describe('an agent’s unsaved changes are kept and saved together (#1880)', () => {

  // The description is on Settings › General (#1881). The two tests below open an agent that this stack does not have
  // (70000000-0000-0000-0000-000000000001): each creates its own through the Control
  // API (a team agent with a description, a model, a prompt and one version) and opens that one.
  async function seededAgent(
    request: Parameters<typeof createWorkspaceAgent>[0],
    baseURL: string,
  ) {
    const agent = await createWorkspaceAgent(
      request,
      baseURL,
      WORKSPACE_PUBLISHER_SLUG,
      'unsaved-agent',
    );
    return {
      id: agent.id,
      generalPage: `${WORKSPACE_PUBLISHER_BASE}/agents/${agent.id}/settings/general`,
    };
  }

  // Saving makes a new agent version, so this one runs on an agent of its own
  // that it deletes again, not on the seeded one every other spec shares.
  test('AC1–AC3: changes on two pages survive moving and a reload, then one save keeps both', async ({
    page,
  }) => {
    const agents = new AgentsPageObject(page);
    await agents.setup();
    const name = agents.generateName('agent-unsaved');
    await agents.createAgent({
      name,
      description: 'Agent made by the unsaved-changes spec',
      category: 'testing',
    });

    try {
      await agents.openAgentEditor(name);
      const description = page.getByTestId('agent-description-input');
      const bar = page.getByTestId('agent-unsaved-changes-bar');
      const generalDot = page
        .getByTestId('section-frame-item-general')
        .getByTestId('section-frame-item-mark');
      const modelDot = page
        .getByTestId('section-frame-item-model')
        .getByTestId('section-frame-item-mark');
      const changed = 'Changed by the unsaved-changes spec';
      // A reload with unsaved changes asks (beforeunload); here it goes
      // ahead, so the test sees the reloaded page, not the one that stayed.
      page.on('dialog', (dialog) => {
        if (dialog.type() === 'beforeunload') void dialog.accept();
      });

      // Nothing to save yet: no bar, no dot.
      await expect(bar).toHaveCount(0);
      await expect(generalDot).toHaveCount(0);

      await description.fill(changed);
      await expect(bar).toBeVisible();
      await expect(generalDot).toBeVisible();
      await expect(modelDot).toHaveCount(0);

      // Another page of the same agent: no question, the change goes along,
      // and a change there is marked on its own entry.
      await page.getByTestId('section-frame-item-model').click();
      const temperature = page.getByLabel(/Temperature|Temperatur/i);
      await expect(temperature).toBeVisible();
      await temperature.fill('0.3');
      await temperature.blur();
      await expect(generalDot).toBeVisible();
      await expect(modelDot).toBeVisible();

      // A reload of the tab keeps both.
      await Promise.all([page.waitForEvent('load'), page.reload()]);
      await expect(temperature).toHaveValue('0.3');
      await expect(bar).toBeVisible();
      await page.getByTestId('section-frame-item-general').click();
      await expect(description).toHaveValue(changed);

      // One save from either page; then nothing is left, on both entries.
      await page.getByTestId('agent-unsaved-changes-save').click();
      await expect(bar).toHaveCount(0);
      await expect(generalDot).toHaveCount(0);
      await expect(modelDot).toHaveCount(0);

      // Both are saved, not only the page that was open.
      await Promise.all([page.waitForEvent('load'), page.reload()]);
      await expect(description).toHaveValue(changed);
      await page.getByTestId('section-frame-item-model').click();
      await expect(temperature).toHaveValue('0.3');
    } finally {
      await agents.deleteAgent(name);
    }
  });

  test('AC3: discard drops the change after asking', async ({
    page,
    request,
    baseURL,
  }) => {
    const { id, generalPage } = await seededAgent(request, baseURL!);
    const description = page.getByTestId('agent-description-input');
    const bar = page.getByTestId('agent-unsaved-changes-bar');

    await gotoAndWaitForPage({
      page,
      url: generalPage,
      urlPattern: publisherRoutePattern(`agents/${id}/settings/general`),
      ready: description,
    });
    const original = await description.inputValue();

    await description.fill(`${original} (discard me)`);
    await page.getByTestId('agent-unsaved-changes-discard').click();
    await page.getByTestId('agent-unsaved-changes-discard-confirm').click();

    await expect(bar).toHaveCount(0);
    await expect(description).toHaveValue(original);
  });

  test('AC4: leaving the agent with a change asks first', async ({
    page,
    request,
    baseURL,
  }) => {
    const { id, generalPage } = await seededAgent(request, baseURL!);
    const description = page.getByTestId('agent-description-input');

    await gotoAndWaitForPage({
      page,
      url: generalPage,
      urlPattern: publisherRoutePattern(`agents/${id}/settings/general`),
      ready: description,
    });
    const original = await description.inputValue();
    await description.fill(`${original} (leave?)`);

    // Answering "stay" keeps the page and the change.
    page.once('dialog', (dialog) => void dialog.dismiss());
    await page.getByTestId('agent-header-agents').click();
    await expect(page).toHaveURL(/\/settings\/general/);
    await expect(description).toHaveValue(`${original} (leave?)`);

    // Answering "leave" drops it: the agent opens without the change.
    page.once('dialog', (dialog) => void dialog.accept());
    await page.getByTestId('agent-header-agents').click();
    await expect(page).not.toHaveURL(/\/settings\/general/);
    await page.goto(generalPage);
    await expect(description).toHaveValue(original);
  });
});
