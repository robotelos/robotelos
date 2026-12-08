import { type Locator, type Page, expect, test } from '@playwright/test';

import { eventually, gotoAndWaitForPage } from '../support/navigation';
import {
  WORKSPACE_BASE,
  WORKSPACE_SLUG,
  workspaceRoutePattern,
} from '../support/workspace-test-constants';
import { createWorkspaceAgent } from './support/agents-api';

// The tests opened the agent 70000000-0000-0000-0000-000000000001 which this stack does not
// have. Each test creates the agent it opens through the Control API before it starts (a team agent with a model, a
// prompt and one version, which is what the tests rely on), so no test depends on what another left behind.
let agentId = '';

test.beforeEach(async ({ request, baseURL }) => {
  agentId = (
    await createWorkspaceAgent(request, baseURL!, WORKSPACE_SLUG, 'form-agent')
  ).id;
});

/**
 * An agent's page (#1881): Configuration holds the instructions and what the
 * agent uses; its name, model and runtime settings are pages of their own.
 */
type AgentPage =
  | 'configure'
  | 'configure/skills'
  | 'configure/tools'
  | 'settings/general'
  | 'settings/model'
  | 'settings/runtime';

const AGENT_PAGE_READY: Record<AgentPage, (page: Page) => Locator> = {
  configure: (page) => page.getByText(/System Prompt/i).first(),
  // The form's own control, not the menu entry or heading of the same name.
  'configure/skills': (page) =>
    page
      .locator('form')
      .getByRole('button', { name: /^manage$/i })
      .first(),
  'configure/tools': (page) => page.getByText(/^MCP Tools$/i).first(),
  'settings/general': (page) => page.getByTestId('agent-edit-name-input'),
  'settings/model': (page) => page.getByLabel(/Temperature|Temperatur/i),
  'settings/runtime': (page) => page.getByRole('tab', { name: /channels/i }),
};

async function openAgentPage(page: Page, path: AgentPage) {
  await gotoAndWaitForPage({
    page,
    url: `${WORKSPACE_BASE}/agents/${agentId}/${path}`,
    urlPattern: workspaceRoutePattern(`agents/${agentId}/${path}`),
    ready: AGENT_PAGE_READY[path](page),
  });
}

/** The bar above an agent's pages: there while something is unsaved (#1880). */
function unsavedBar(page: Page) {
  return page.getByTestId('agent-unsaved-changes-bar');
}

async function saveFromBar(page: Page) {
  await page.getByTestId('agent-unsaved-changes-save').click();
  await eventually(async () => {
    await expect(unsavedBar(page)).toHaveCount(0);
  });
}

async function openAgentChannelsSection(page: Page) {
  await page.getByRole('tab', { name: /channels/i }).click();
  await expect(
    page.getByRole('switch', { name: /enable voice settings/i }),
  ).toBeVisible();
}

async function readSwitchState(switchLocator: Locator): Promise<boolean> {
  return (await switchLocator.getAttribute('aria-checked')) === 'true';
}

async function ensureSwitchState(
  switchLocator: Locator,
  expected: boolean,
): Promise<void> {
  const current = await readSwitchState(switchLocator);
  if (current !== expected) {
    await switchLocator.click();
  }
  await expect(switchLocator).toHaveAttribute(
    'aria-checked',
    expected ? 'true' : 'false',
  );
}

test.describe('Workspace agent form behaviors', () => {
  test.describe.configure({ mode: 'serial' });

  test('shows the save bar only while something is unsaved, and drops it after reverting', async ({
    page,
  }) => {
    await openAgentPage(page, 'settings/general');
    const bar = unsavedBar(page);
    await expect(bar).toHaveCount(0);

    const descriptionInput = page.getByTestId('agent-description-input');
    const original = await descriptionInput.inputValue();
    const next = original ? `${original} updated` : 'E2E Agent';

    await descriptionInput.fill(next);
    await descriptionInput.blur();
    await expect(bar).toBeVisible();

    await descriptionInput.fill(original);
    await descriptionInput.blur();
    await expect(bar).toHaveCount(0);
  });

  test('allows editing model configuration inputs without losing typed values', async ({
    page,
  }) => {
    await openAgentPage(page, 'settings/model');
    const temperatureInput = page.getByLabel(/Temperature|Temperatur/i);
    const maxStepsInput = page.getByLabel(/Max Steps|Max\. Schritte/i);

    const originalTemperature = await temperatureInput.inputValue();
    const parsedTemperature = Number(originalTemperature) || 0.7;
    const updatedTemperature = Math.min(1.9, parsedTemperature + 0.1).toFixed(
      1,
    );

    await temperatureInput.fill(updatedTemperature);
    await temperatureInput.blur();
    await expect(temperatureInput).toHaveValue(updatedTemperature);

    const originalMaxSteps = await maxStepsInput.inputValue();
    const parsedMaxSteps = Number.parseInt(originalMaxSteps || '20', 10);
    const updatedMaxSteps = Math.min(50, parsedMaxSteps + 1).toString();

    await maxStepsInput.fill(updatedMaxSteps);
    await maxStepsInput.blur();
    await expect(maxStepsInput).toHaveValue(updatedMaxSteps);

    await temperatureInput.fill(originalTemperature || '0.7');
    await maxStepsInput.fill(originalMaxSteps || '20');
  });

  test('shows the system prompt on Instructions and the skills on their own page', async ({
    page,
  }) => {
    await openAgentPage(page, 'configure');
    await expect(page.getByText(/System Prompt/i).first()).toBeVisible();
    // What the agent uses is not in the Instructions form any more (#1345):
    // the menu has a Skills entry, the form has no Manage for them.
    await expect(
      page.locator('form').getByRole('button', { name: /^manage$/i }),
    ).toHaveCount(0);

    await openAgentPage(page, 'configure/skills');
    await expect(
      page.locator('form').getByRole('button', { name: /^manage$/i }),
    ).toHaveCount(1);
  });

  test('persists voice settings after saving and reloading the agent form', async ({
    page,
  }) => {
    await openAgentPage(page, 'settings/runtime');
    await openAgentChannelsSection(page);

    const enableVoiceSettingsSwitch = page.getByRole('switch', {
      name: /enable voice settings/i,
    });

    const initialVoiceEnabled = await readSwitchState(
      enableVoiceSettingsSwitch,
    );
    let initialPlayJingle: boolean | null = null;

    try {
      if (!initialVoiceEnabled) {
        await ensureSwitchState(enableVoiceSettingsSwitch, true);
      }

      const playJingleSwitch = page.getByRole('switch', {
        name: /play jingle on session start/i,
      });
      await expect(playJingleSwitch).toBeVisible();

      initialPlayJingle = await readSwitchState(playJingleSwitch);
      const updatedPlayJingle = !initialPlayJingle;

      await ensureSwitchState(playJingleSwitch, updatedPlayJingle);
      await expect(unsavedBar(page)).toBeVisible();
      await saveFromBar(page);

      await openAgentPage(page, 'settings/runtime');
      await openAgentChannelsSection(page);

      await expect(enableVoiceSettingsSwitch).toHaveAttribute(
        'aria-checked',
        'true',
      );
      await expect(playJingleSwitch).toHaveAttribute(
        'aria-checked',
        updatedPlayJingle ? 'true' : 'false',
      );
    } finally {
      const playJingleSwitch = page.getByRole('switch', {
        name: /play jingle on session start/i,
      });

      if (!initialVoiceEnabled) {
        await ensureSwitchState(enableVoiceSettingsSwitch, true);
      }

      if (initialPlayJingle !== null && (await playJingleSwitch.isVisible())) {
        await ensureSwitchState(playJingleSwitch, initialPlayJingle);
      }

      if (!initialVoiceEnabled) {
        await ensureSwitchState(enableVoiceSettingsSwitch, false);
      }

      if (await unsavedBar(page).isVisible()) {
        await saveFromBar(page);
      }
    }
  });

  test('persists short message before tool calls after saving and reloading', async ({
    page,
  }) => {
    await openAgentPage(page, 'settings/runtime');
    await openAgentChannelsSection(page);

    const enableVoiceSettingsSwitch = page.getByRole('switch', {
      name: /enable voice settings/i,
    });

    const initialVoiceEnabled = await readSwitchState(
      enableVoiceSettingsSwitch,
    );
    let initialToolPreface: boolean | null = null;

    try {
      if (!initialVoiceEnabled) {
        await ensureSwitchState(enableVoiceSettingsSwitch, true);
      }

      const toolPrefaceSwitch = page.getByRole('switch', {
        name: /short message before tool calls/i,
      });
      await toolPrefaceSwitch.scrollIntoViewIfNeeded();
      await expect(toolPrefaceSwitch).toBeVisible();

      initialToolPreface = await readSwitchState(toolPrefaceSwitch);
      const updatedToolPreface = !initialToolPreface;

      await ensureSwitchState(toolPrefaceSwitch, updatedToolPreface);
      await expect(enableVoiceSettingsSwitch).toHaveAttribute(
        'aria-checked',
        'true',
      );
      await expect(unsavedBar(page)).toBeVisible();
      await saveFromBar(page);

      await openAgentPage(page, 'settings/runtime');
      await openAgentChannelsSection(page);

      await expect(enableVoiceSettingsSwitch).toHaveAttribute(
        'aria-checked',
        'true',
      );
      await expect(toolPrefaceSwitch).toHaveAttribute(
        'aria-checked',
        updatedToolPreface ? 'true' : 'false',
      );
    } finally {
      const toolPrefaceSwitch = page.getByRole('switch', {
        name: /short message before tool calls/i,
      });

      if (!initialVoiceEnabled) {
        await ensureSwitchState(enableVoiceSettingsSwitch, true);
      }

      if (
        initialToolPreface !== null &&
        (await toolPrefaceSwitch.isVisible())
      ) {
        await ensureSwitchState(toolPrefaceSwitch, initialToolPreface);
      }

      if (!initialVoiceEnabled) {
        await ensureSwitchState(enableVoiceSettingsSwitch, false);
      }

      if (await unsavedBar(page).isVisible()) {
        await saveFromBar(page);
      }
    }
  });

  test('creates a personal copy from a shared agent when requested from the MCP tools section', async ({
    page,
  }) => {
    await openAgentPage(page, 'configure/tools');
    const originalUrl = `${WORKSPACE_BASE}/agents/${agentId}/configure/tools`;
    // The name is the page's title; the name field is on Settings › General.
    const agentTitle = page.getByRole('heading', { level: 1 }).first();
    const originalName = ((await agentTitle.textContent()) ?? '').trim();

    const mcpToolsLabel = page.getByText(/^MCP Tools$/i).first();
    await mcpToolsLabel.scrollIntoViewIfNeeded();

    const createPersonalCopyButton = page.getByTestId(
      'create-personal-copy-button',
    );
    await expect(createPersonalCopyButton).toBeVisible();

    await createPersonalCopyButton.click();

    await expect(page).not.toHaveURL(new RegExp(agentId));
    await expect(page).toHaveURL(
      workspaceRoutePattern('agents\\/[0-9a-f-]+\\/configure\\/tools(?:\\?|$)'),
    );

    await expect(agentTitle).not.toHaveText(originalName);
    await expect(agentTitle).toHaveText(
      new RegExp(`^${originalName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`),
    );

    await expect(
      page.getByText(
        /Personal agents can use your personal MCP connections and any team(?:-shared)? MCP connections\./i,
      ),
    ).toBeVisible();

    await page.goto(originalUrl, { waitUntil: 'networkidle' });
  });
});
