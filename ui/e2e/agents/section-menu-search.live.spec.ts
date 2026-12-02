import { expect, test } from '@playwright/test';

import { gotoAndWaitForPage } from '../support/navigation';
import {
  WORKSPACE_BASE,
  WORKSPACE_PUBLISHER_BASE,
  WORKSPACE_PUBLISHER_SLUG,
  publisherRoutePattern,
} from '../support/workspace-test-constants';
import { createWorkspaceAgent } from './support/agents-api';

/**
 * #1806: a section menu tells its groups from its items, has no descriptions,
 * and narrows to what you type.
 *
 * @covers /agents/[id]/configure
 * @covers /settings
 */
test.describe('a section menu can be searched (#1806)', () => {
  test('AC6: on an agent, "rout" leaves Routing, and it opens Release › Routing', async ({
    page,
    request,
    baseURL,
  }) => {
    // The agent 70000000-0000-0000-0000-000000000001 does not exist in this stack:
    // the test creates its own through the Control API and opens that one.
    const agent = await createWorkspaceAgent(
      request,
      baseURL!,
      WORKSPACE_PUBLISHER_SLUG,
      'menu-agent',
    );
    const search = page.getByTestId('section-frame-search');
    await gotoAndWaitForPage({
      page,
      url: `${WORKSPACE_PUBLISHER_BASE}/agents/${agent.id}/configure`,
      urlPattern: publisherRoutePattern(`agents/${agent.id}/configure$`),
      ready: search,
    });

    // Typed until the menu reacts: a server-rendered field can take input
    // before React handles it (#1349).
    await expect(async () => {
      await search.fill('');
      await search.fill('rout');
      await expect(
        page.locator('[data-test^="section-frame-item-"]'),
      ).toHaveCount(1, { timeout: 1_000 });
    }).toPass({ timeout: 15_000 });
    const routing = page.getByTestId('section-frame-item-routing');
    await expect(routing).toBeVisible();

    await routing.click();
    // A page compiled on first use in development can take a while.
    await expect(page).toHaveURL(/\/release\/routing(\?|$)/, {
      timeout: 30_000,
    });
    // A page is found: the whole menu is back.
    await expect(search).toHaveValue('');
    await expect(
      page.getByTestId('section-frame-item-configuration'),
    ).toBeVisible();
  });

  test('AC3: nothing matching says so, and Escape brings the menu back', async ({
    page,
  }) => {
    const search = page.getByTestId('section-frame-search');
    await gotoAndWaitForPage({
      page,
      url: `${WORKSPACE_BASE}/settings`,
      ready: search,
    });

    await expect(async () => {
      await search.fill('zzz-nothing');
      await expect(page.getByTestId('section-frame-no-matches')).toBeVisible({
        timeout: 1_000,
      });
    }).toPass({ timeout: 15_000 });

    await search.press('Escape');
    await expect(search).toHaveValue('');
    await expect(page.getByTestId('section-frame-item-members')).toBeVisible();
  });

  test('AC1: no group of the Settings menu carries a description', async ({
    page,
  }) => {
    await gotoAndWaitForPage({
      page,
      url: `${WORKSPACE_BASE}/settings`,
      ready: page.getByTestId('section-frame-search'),
    });

    // Each group's name is followed by its items and nothing else.
    for (const group of ['workspace', 'access']) {
      await expect(
        page.locator(`#section-frame-group-${group} + ul`),
      ).toBeVisible();
    }
  });
});
