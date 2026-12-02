import { Page, expect } from '@playwright/test';

import { expectTemplateEditorContains } from '../../support/code-editor-helpers';
import { eventually, gotoAndWaitForPage } from '../../support/navigation';
import { expectVersionSelectShowsVersion } from '../../support/version-editor-helpers';
import {
  PROMPTS_NEW_LINK,
  WIZARD_NEXT_BUTTON,
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class PromptsPageObject {
  constructor(private readonly page: Page) {}

  private promptEditor() {
    return this.page.locator('.template-code-editor .cm-content').first();
  }

  generateName(prefix = 'prompt') {
    return createCrudName(prefix);
  }

  async setup() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/prompts`,
      urlPattern: workspaceRoutePattern('prompts'),
      ready: this.page.getByTestId(PROMPTS_NEW_LINK),
    });
    await expect(this.page).not.toHaveURL(/\/auth\/sign-in/);
  }

  async gotoList() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/prompts`,
      urlPattern: workspaceRoutePattern('prompts(?:\\?|$)'),
      ready: this.page.getByTestId(PROMPTS_NEW_LINK),
    });
  }

  async gotoFiltered(name: string) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/prompts?query=${encodeURIComponent(name)}`,
      urlPattern: workspaceRoutePattern('prompts(?:\\?|$)'),
      ready: this.page.getByTestId(PROMPTS_NEW_LINK),
    });
  }

  async createPrompt(
    name: string,
    content: string,
    options?: { scope?: 'team' | 'personal' },
  ) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/prompts/new`,
      urlPattern: workspaceRoutePattern('prompts\\/new'),
      ready: this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }),
    });
    const nameInput = this.page.getByTestId('prompt-wizard-name-input');
    await expect(nameInput).toBeVisible();
    await nameInput.fill(name);
    await expect(nameInput).toHaveValue(name);
    await this.page
      .getByRole('textbox', { name: /description|beschreibung/i })
      .fill('Playwright scope coverage');

    if (options?.scope === 'personal') {
      await this.page
        .getByRole('combobox', { name: /scope|geltungsbereich/i })
        .click();
      await this.page
        .getByRole('option', { name: /personal|persönlich/i })
        .click();
    } else if (options?.scope === 'team') {
      await this.page
        .getByRole('combobox', { name: /scope|geltungsbereich/i })
        .click();
      await this.page.getByRole('option', { name: /^Team$/i }).click();
    }

    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await expect(this.page.getByText(/Prompt Content/i).first()).toBeVisible({
      timeout: 15_000,
    });

    const editor = this.promptEditor();
    await expect(editor).toBeVisible({ timeout: 15_000 });
    await editor.click();
    await editor.pressSequentially(content);

    await this.page.getByRole('button', { name: WIZARD_NEXT_BUTTON }).click();
    await this.page.getByTestId('prompt-wizard-submit').click();
    await this.page.waitForLoadState('networkidle').catch(() => undefined);
    await expect(
      this.page.getByText(/created successfully/i).first(),
    ).toBeVisible({ timeout: 30_000 });
  }

  async openPromptEditor(name: string) {
    await this.gotoFiltered(name);

    const link = this.page.getByRole('link', { name }).first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();

    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('prompts\\/.+'),
      ready: this.page.getByTestId('prompt-edit-name-input'),
    });
    await expect(this.page.getByTestId('prompt-edit-name-input')).toBeEnabled();
  }

  async savePromptEditor() {
    await this.page.getByTestId('prompt-edit-form-submit').click();
    await expect(
      this.page.getByText(/Prompt updated successfully/i),
    ).toBeVisible({ timeout: 30_000 });
  }

  async updatePrompt(name: string, nextName: string) {
    await this.openPromptEditor(name);

    const nameInput = this.page.getByTestId('prompt-edit-name-input');
    await nameInput.fill(nextName);
    await expect(nameInput).toHaveValue(nextName);
    await this.savePromptEditor();
  }

  async expectPromptEditorCurrentVersion(version: number) {
    await eventually(async () => {
      await expectVersionSelectShowsVersion(
        this.page,
        'prompt-edit-version-select',
        version,
      );
    });
  }

  async deletePrompt(name: string) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    await row.getByTestId('prompt-row-actions-menu').click();
    await this.page.getByTestId('prompt-row-delete').click();

    const dialog = this.page.getByRole('dialog');
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await this.page.getByTestId('confirm-delete-submit').click();
    await expect(dialog).toBeHidden({ timeout: 15_000 });
  }

  async expectPromptVisible(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name).first()).toBeVisible();
    });
  }

  async expectListVisibility(name: string, label: 'Team' | 'Personal') {
    await eventually(async () => {
      await this.gotoFiltered(name);
      const row = this.page.getByRole('row').filter({ hasText: name }).first();
      await expect(row.getByText(label, { exact: true })).toBeVisible();
    });
  }

  async expectPromptHidden(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name)).toHaveCount(0);
    });
  }

  /** Reopens the prompt editor and asserts template content contains `snippet`. */
  async expectPersistedPromptTemplate(name: string, snippet: string) {
    await this.openPromptEditor(name);
    await expectTemplateEditorContains(this.page, snippet);
  }
}
