import { Page, expect } from '@playwright/test';

import { expectTemplateEditorContains } from '../../support/code-editor-helpers';
import { eventually, gotoAndWaitForPage } from '../../support/navigation';
import { expectVersionSelectShowsVersion } from '../../support/version-editor-helpers';
import {
  SKILLS_NEW_LINK,
  WIZARD_NEXT_BUTTON,
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class SkillsPageObject {
  constructor(private readonly page: Page) {}

  generateName(prefix = 'skill') {
    return createCrudName(prefix);
  }

  async setup() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/skills`,
      urlPattern: workspaceRoutePattern('skills'),
      ready: this.page.getByTestId(SKILLS_NEW_LINK),
    });
    await expect(this.page).not.toHaveURL(/\/auth\/sign-in/);
  }

  async gotoFiltered(name: string) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/skills?query=${encodeURIComponent(name)}`,
      urlPattern: workspaceRoutePattern('skills(?:\\?|$)'),
      ready: this.page.getByTestId(SKILLS_NEW_LINK),
    });
  }

  async createSkill(data: {
    name: string;
    description: string;
    instructions: string;
  }) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/skills/new`,
      urlPattern: workspaceRoutePattern('skills\\/new'),
      ready: this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }),
    });
    const wizardName = this.page.getByTestId('skill-wizard-name-input');
    await expect(wizardName).toBeVisible();
    await wizardName.fill(data.name);
    await expect(wizardName).toHaveValue(data.name);
    await this.page
      .getByRole('textbox', { name: /description|beschreibung/i })
      .fill(data.description);
    const channelLabel = this.page
      .locator('label')
      .filter({ hasText: /\(whatsapp\)/i })
      .first();
    if ((await channelLabel.count()) > 0) {
      await channelLabel.click();
    } else {
      await this.page.getByRole('checkbox').first().click();
    }
    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(
      this.page.getByRole('heading', { name: /Instructions|Anweisungen/i }),
    ).toBeVisible();

    const editor = this.page.locator('.template-code-editor').first();
    await expect(editor).toBeVisible();
    await editor.click();
    await this.page.keyboard.type(data.instructions);
    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(
      this.page.getByRole('heading', { name: /Examples|Beispiele/i }),
    ).toBeVisible();

    const exampleInputs = this.page.getByPlaceholder(
      /Enter an example interaction/i,
    );
    await exampleInputs.nth(0).fill('How do I check my bill?');
    await exampleInputs.nth(1).fill('I need help with my account');
    await exampleInputs.nth(2).fill('Can you transfer me to support?');
    await exampleInputs.nth(3).fill('What are my plan options?');
    await exampleInputs.nth(4).fill('I want to cancel my service');
    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(
      this.page.getByRole('heading', {
        name: /Allowed MCP Tools|Zulässige MCP-Tools/i,
      }),
    ).toBeVisible();

    await this.page.getByTestId('skill-wizard-submit').click();
    await expect(async () => {
      await expect(
        this.page
          .getByText(/Skill created successfully|Skill erfolgreich erstellt/i)
          .first(),
      ).toBeVisible({ timeout: 10_000 });
    }).toPass({
      timeout: 120_000,
      intervals: [1_000, 2_000, 5_000],
    });
  }

  async expectPersistedSkillInstructions(name: string, snippet: string) {
    await this.openSkillEditor(name);
    await expect(
      this.page.getByRole('heading', { name: /^Instructions$/i }),
    ).toBeVisible({ timeout: 15_000 });
    await expectTemplateEditorContains(this.page, snippet);
  }

  async openSkillEditor(name: string) {
    await this.gotoFiltered(name);

    const link = this.page.getByRole('link', { name }).first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();

    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('skills\\/.+'),
      ready: this.page.getByTestId('skill-edit-name-input'),
    });
    await expect(this.page.getByTestId('skill-edit-name-input')).toBeEnabled();
  }

  async saveSkillEditor() {
    await this.page.getByTestId('skill-edit-form-submit').click();
    await expect(
      this.page.getByText(/Skill updated successfully/i),
    ).toBeVisible({ timeout: 30_000 });
  }

  async updateSkill(name: string, nextName: string) {
    await this.openSkillEditor(name);

    await this.page.getByTestId('skill-edit-name-input').fill(nextName);
    await this.saveSkillEditor();
  }

  async expectSkillEditorCurrentVersion(version: number) {
    await eventually(async () => {
      await expectVersionSelectShowsVersion(
        this.page,
        'skill-edit-version-select',
        version,
      );
    });
  }

  async deleteSkill(name: string) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    await row.getByTestId('skill-row-actions-menu').click();
    await this.page.getByTestId('skill-row-delete').click();
    await expect(this.page.getByRole('dialog')).toBeVisible({
      timeout: 10_000,
    });
    await this.page.getByTestId('confirm-delete-submit').click();
    await this.page.locator('[role="dialog"]').waitFor({
      state: 'detached',
      timeout: 15_000,
    });
  }

  async expectSkillVisible(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name).first()).toBeVisible();
    });
  }

  async expectSkillHidden(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name)).toHaveCount(0);
    });
  }
}
