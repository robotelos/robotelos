// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from '@playwright/test';

import { gotoAndWaitForPage } from '../support/navigation';
import {
  WORKSPACE_BASE,
  WORKSPACE_SLUG,
  workspaceRoutePattern,
} from '../support/workspace-test-constants';
import { agentsApi, createWorkspaceAgent } from './support/agents-api';

/**
 * An agent is offered through A2A from Settings › General: the Visibility switch writes
 * `visibility` (internal or public) onto the agent, and the card hint shows where the card
 * is served once the agent is public and saved. A change reaches the card with the next release.
 *
 * @covers /agents/[id]/settings/general
 */
test.describe('an agent is offered through A2A from its General settings', () => {
  let agentId = '';
  let agentName = '';

  test.beforeEach(async ({ request, baseURL }) => {
    const agent = await createWorkspaceAgent(
      request,
      baseURL!,
      WORKSPACE_SLUG,
      'a2a-agent',
    );
    agentId = agent.id;
    agentName = agent.name;
  });

  async function openGeneral(page: import('@playwright/test').Page) {
    await gotoAndWaitForPage({
      page,
      url: `${WORKSPACE_BASE}/agents/${agentId}/settings/general`,
      urlPattern: workspaceRoutePattern(`agents/${agentId}/settings/general`),
      ready: page.getByTestId('agent-edit-name-input'),
    });
  }

  test('a new team agent is internal and shows no card path', async ({
    page,
    request,
    baseURL,
  }) => {
    await openGeneral(page);
    await expect(page.getByTestId('agent-visibility-switch')).toHaveAttribute(
      'aria-checked',
      'false',
    );
    await expect(page.getByTestId('agent-card-public')).toHaveCount(0);
    expect(
      (await agentsApi(request, baseURL!).get(WORKSPACE_SLUG, agentId))
        .visibility,
    ).toBe('internal');
  });

  test('turning the switch on asks for a save, saving makes it public and shows the card path', async ({
    page,
    request,
    baseURL,
  }) => {
    await openGeneral(page);
    await page.getByTestId('agent-visibility-switch').click();
    await expect(page.getByTestId('agent-card-unsaved')).toBeVisible();

    await page.getByTestId('agent-unsaved-changes-save').click();
    await expect(page.getByTestId('agent-unsaved-changes-bar')).toHaveCount(0);

    await expect(page.getByTestId('agent-card-path')).toHaveText(
      `/a2a/v1/agents/${agentName}/.well-known/agent-card.json`,
    );
    expect(
      (await agentsApi(request, baseURL!).get(WORKSPACE_SLUG, agentId))
        .visibility,
    ).toBe('public');

    // The choice is kept after a reload.
    await openGeneral(page);
    await expect(page.getByTestId('agent-visibility-switch')).toHaveAttribute(
      'aria-checked',
      'true',
    );
  });

  test('turning it off again makes the agent internal', async ({
    page,
    request,
    baseURL,
  }) => {
    await openGeneral(page);
    const toggle = page.getByTestId('agent-visibility-switch');
    await toggle.click();
    await page.getByTestId('agent-unsaved-changes-save').click();
    await expect(page.getByTestId('agent-unsaved-changes-bar')).toHaveCount(0);

    await toggle.click();
    await page.getByTestId('agent-unsaved-changes-save').click();
    await expect(page.getByTestId('agent-unsaved-changes-bar')).toHaveCount(0);

    expect(
      (await agentsApi(request, baseURL!).get(WORKSPACE_SLUG, agentId))
        .visibility,
    ).toBe('internal');
  });

  test('a change of the description alone leaves a public agent public', async ({
    page,
    request,
    baseURL,
  }) => {
    await openGeneral(page);
    await page.getByTestId('agent-visibility-switch').click();
    await page.getByTestId('agent-unsaved-changes-save').click();
    await expect(page.getByTestId('agent-unsaved-changes-bar')).toHaveCount(0);

    await page.getByTestId('agent-description-input').fill('A new description');
    await page.getByTestId('agent-unsaved-changes-save').click();
    await expect(page.getByTestId('agent-unsaved-changes-bar')).toHaveCount(0);

    const stored = await agentsApi(request, baseURL!).get(
      WORKSPACE_SLUG,
      agentId,
    );
    expect(stored.name).toBe(agentName);
    expect(stored.description).toBe('A new description');
    expect(stored.visibility).toBe('public');
    // The address of the agent is its name, and the name stays.
    await expect(page.getByTestId('agent-card-path')).toHaveText(
      `/a2a/v1/agents/${agentName}/.well-known/agent-card.json`,
    );
  });
});
