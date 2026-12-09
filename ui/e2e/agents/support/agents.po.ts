import { Page, expect } from '@playwright/test';

import { eventually, gotoAndWaitForPage } from '../../support/navigation';
import {
  AGENTS_NEW_LINK,
  WIZARD_NEXT_BUTTON,
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class AgentsPageObject {
  constructor(private readonly page: Page) {}

  generateName(prefix = 'agent') {
    return createCrudName(prefix);
  }

  async setup() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/agents`,
      urlPattern: workspaceRoutePattern('agents'),
      ready: this.page.getByTestId(AGENTS_NEW_LINK),
    });
    await expect(this.page).not.toHaveURL(/\/auth\/sign-in/);
  }

  async gotoFiltered(name: string) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/agents?query=${encodeURIComponent(name)}`,
      urlPattern: workspaceRoutePattern('agents(?:\\?|$)'),
      ready: this.page.getByTestId(AGENTS_NEW_LINK),
    });
  }

  async createAgent(data: {
    name: string;
    description: string;
    category?: string;
    modelName?: string;
    /** Defaults to team scope in the wizard. */
    scope?: 'team' | 'personal';
  }) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/agents/new`,
      urlPattern: workspaceRoutePattern('agents\\/new'),
      ready: this.page.getByTestId('agent-wizard-name-input'),
    });

    const nameInput = this.page.getByTestId('agent-wizard-name-input');
    await nameInput.fill(data.name);
    await expect(nameInput).toHaveValue(data.name);
    await this.page
      .getByRole('textbox', { name: /description|beschreibung/i })
      .fill(data.description);

    if (data.scope === 'personal') {
      await this.page
        .getByRole('combobox', { name: /scope|geltungsbereich/i })
        .click();
      await this.page
        .getByRole('option', { name: /personal|persönlich/i })
        .click();
    } else if (data.scope === 'team') {
      await this.page
        .getByRole('combobox', { name: /scope|geltungsbereich/i })
        .click();
      await this.page.getByRole('option', { name: /^Team$/i }).click();
    }

    if (data.category) {
      const categoryInput = this.page.getByRole('textbox', {
        name: /category|kategorie/i,
      });
      await categoryInput.fill(data.category);
      await expect(categoryInput).toHaveValue(data.category);
    }

    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(
      this.page.getByText(/AI Model Selection|KI-Modellauswahl/i).first(),
    ).toBeVisible();

    await this.page
      .getByRole('button', { name: /Select a model|Modell auswählen/i })
      .click();
    // Only the workspace's own models are offered (#1049); models without a
    // current version are disabled and cannot be selected.
    const enabledModelOptions = this.page.locator(
      '[cmdk-item]:not([data-disabled="true"])',
    );
    const modelOption = data.modelName
      ? enabledModelOptions.filter({
          has: this.page.getByText(data.modelName, { exact: true }),
        })
      : enabledModelOptions.first();
    if (data.modelName) {
      await expect(modelOption).toHaveCount(1);
    }
    await expect(modelOption).toBeVisible({ timeout: 15_000 });
    await modelOption.click();
    await expect(
      this.page.getByText(/Provider:|Anbieter:/i).first(),
    ).toBeVisible();

    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(
      this.page.getByText(/Prompt Selection|Prompt-Auswahl/i).first(),
    ).toBeVisible();

    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(this.page.getByText(/^Skills$/i).first()).toBeVisible();

    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(this.page.getByText(/^Review$/i).first()).toBeVisible();

    await this.page.getByTestId('agent-wizard-submit').click();

    await expect(this.page).toHaveURL(
      workspaceRoutePattern('agents\\/[0-9a-f-]+\\/configure(?:\\?|$)'),
      { timeout: 120_000 },
    );

    const agentId = this.page.url().match(/agents\/([0-9a-f-]+)/)?.[1];
    expect(agentId).toBeTruthy();

    // The name and description are on Settings › General (#1881).
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/agents/${agentId}/settings/general`,
      urlPattern: workspaceRoutePattern(
        `agents\\/${agentId}\\/settings\\/general`,
      ),
      ready: this.page.getByTestId('agent-edit-name-input'),
    });

    await expect(this.page.getByTestId('agent-edit-name-input')).toHaveValue(
      data.name,
      { timeout: 30_000 },
    );
    await expect(this.page.getByTestId('agent-description-input')).toHaveValue(
      data.description,
      { timeout: 30_000 },
    );
  }

  async expectAgentDescriptionAfterReload(description: string) {
    await this.page.reload();
    await expect(this.page.getByTestId('agent-edit-name-input')).toBeVisible({
      timeout: 30_000,
    });
    await expect(this.page.getByTestId('agent-description-input')).toHaveValue(
      description,
    );
  }

  async openAgentEditor(name: string) {
    await this.gotoFiltered(name);

    const link = this.page.getByRole('link', { name }).first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();

    // The name and category are on Settings › General (#1881).
    const agentId = href!.match(/agents\/([0-9a-f-]+)/)?.[1];
    expect(agentId).toBeTruthy();
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/agents/${agentId}/settings/general`,
      urlPattern: workspaceRoutePattern('agents\\/.+\\/settings\\/general'),
      ready: this.page.getByTestId('agent-edit-name-input'),
    });
    await expect(this.page.getByTestId('agent-edit-name-input')).toBeEnabled();
  }

  /** The name of an agent never changes: it is shown read-only. Description and category are edited. */
  async updateAgent(name: string, nextDescription: string, nextCategory: string) {
    await this.openAgentEditor(name);

    const nameInput = this.page.getByTestId('agent-edit-name-input');
    const descriptionInput = this.page.getByTestId('agent-description-input');
    const categoryInput = this.page.getByLabel(/category|kategorie/i);
    // #1880: changes are saved from the bar above the page, which is there
    // only while something is unsaved.
    const saveButton = this.page.getByTestId('agent-unsaved-changes-save');

    await descriptionInput.fill(nextDescription);
    await descriptionInput.blur();
    await categoryInput.fill(nextCategory);
    await categoryInput.blur();
    await expect(saveButton).toBeEnabled();
    await saveButton.click();

    await eventually(async () => {
      await expect(nameInput).toHaveValue(name);
      await expect(descriptionInput).toHaveValue(nextDescription);
      await expect(categoryInput).toHaveValue(nextCategory);
      await expect(saveButton).toHaveCount(0);
    });
  }

  async deleteAgent(name: string) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    await row.getByTestId('agent-row-actions-menu').click();
    await this.page.getByTestId('agent-row-delete').click();
    const dialog = this.page.getByRole('dialog');
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await this.page.getByTestId('confirm-delete-submit').click();
    await expect(dialog).toBeHidden({ timeout: 15_000 });
  }

  async expectVisible(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name).first()).toBeVisible();
    });
  }

  /** Workspace visibility column uses the same labels as other entity tables. */
  async expectScopeBadge(name: string, scope: 'Team' | 'Personal') {
    await eventually(async () => {
      await this.gotoFiltered(name);
      const row = this.page.getByRole('row').filter({ hasText: name }).first();
      await expect(row.getByText(scope, { exact: true })).toBeVisible();
    });
  }

  async expectHidden(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name)).toHaveCount(0);
    });
  }

  /**
   * The version the agent's header shows (#1881): the latest RELEASE, as long as no
   * other is selected. Saving does not move it (ADR-0067): only Create release does.
   */
  async expectCurrentAgentReleaseLabel(version: number) {
    await eventually(async () => {
      await expect(
        this.page.getByTestId('agent-header-release-switcher'),
      ).toHaveAttribute('data-version', String(version));
    });
  }

  /** Release › Releases of the agent that is open, by address: sections are routes. */
  private async gotoVersions() {
    const agent = /^(\/workspace\/[^/]+\/agents\/[^/?#]+)/.exec(
      new URL(this.page.url()).pathname,
    );
    if (!agent) throw new Error(`Not on an agent's page: ${this.page.url()}`);
    await this.page.goto(`${agent[1]}/release/releases`);
    await expect(
      this.page.getByTestId('agent-section-heading').first(),
    ).toBeVisible();
  }

  /**
   * Saved changes that no version holds yet (ADR-0067): the working draft card on
   * Release › Releases offers Create release.
   */
  async expectUnreleasedChanges() {
    await this.gotoVersions();
    await expect(
      this.page.getByTestId('agent-working-draft-card'),
    ).toBeVisible();
    await expect(this.page.getByTestId('agent-create-release')).toBeVisible();
  }

  /** The latest version holds every saved change: the card says so, offering nothing. */
  async expectEveryChangeReleased(latestVersion: number) {
    await this.gotoVersions();
    await expect(
      this.page.getByTestId('agent-working-draft-status'),
    ).toContainText(`Every saved change is in v${latestVersion}`);
    await expect(this.page.getByTestId('agent-create-release')).toHaveCount(0);
  }

  async expectReleaseVersions(versions: number[]) {
    await this.gotoVersions();
    for (const version of versions) {
      await expect(
        this.page.locator(
          `[data-test="agent-release-row"][data-version="${version}"]`,
        ),
      ).toBeVisible();
    }
    await expect(this.page.getByTestId('agent-release-row')).toHaveCount(
      versions.length,
    );
  }

  /** Create version: snapshot the working draft into the next numbered version. */
  async createVersion(expectedNumber: number) {
    await this.gotoVersions();
    await this.page.getByTestId('agent-create-release').click();
    await expect(
      this.page.getByText(new RegExp(`v${expectedNumber} created`, 'i')),
    ).toBeVisible({ timeout: 30_000 });
  }
}
