import { Locator, Page, expect } from '@playwright/test';

import { eventually, gotoAndWaitForPage, waitForHydration } from '../../support/navigation';
import {
  PERSONAS_NEW_LINK,
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class PersonasPageObject {
  constructor(private readonly page: Page) {}

  generatePersonaName(prefix = 'persona') {
    return createCrudName(prefix);
  }

  async setup() {
    await this.gotoList();
  }

  async gotoList() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/tests/personas`,
      urlPattern: workspaceRoutePattern('tests\\/personas(?:\\?|$)'),
      ready: this.page.getByTestId(PERSONAS_NEW_LINK),
    });
  }

  async gotoFiltered(name: string) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/tests/personas?query=${encodeURIComponent(name)}`,
      urlPattern: workspaceRoutePattern('tests\\/personas(?:\\?|$)'),
      ready: this.page.getByTestId(PERSONAS_NEW_LINK),
    });
  }

  async createPersona(
    name: string,
    options?: {
      tone?: string;
      knowledge?: string;
      emotionalState?: string;
    },
  ) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/tests/personas/new`,
      urlPattern: workspaceRoutePattern('tests\\/personas\\/new'),
      ready: this.page.getByRole('textbox', { name: /Persona Name/i }),
    });
    await waitForHydration(this.page.getByRole('textbox', { name: /Persona Name/i }));

    await this.selectFromDropdown(
      this.page.getByRole('combobox', { name: /Tone/i }),
      options?.tone ?? 'Professional',
    );
    await this.selectFromDropdown(
      this.page.getByRole('combobox', { name: /Knowledge Level/i }),
      options?.knowledge ?? 'Expert',
    );
    await this.selectFromDropdown(
      this.page.getByRole('combobox', { name: /Emotional State/i }),
      options?.emotionalState ?? 'Neutral',
    );

    // The text fields come after the selects: those retry until the form has hydrated, and React
    // resets a controlled field that was filled before it attached.
    const nameField = this.page.getByRole('textbox', { name: /Persona Name/i });
    await nameField.fill(name);
    await expect(nameField).toHaveValue(name);
    await this.page
      .getByRole('textbox', { name: /Description/i })
      .fill('Test persona created via Playwright');

    await this.page.getByTestId('persona-behavior-typos').click();
    await this.page.getByTestId('persona-form-submit').click();

    await expect(this.page).toHaveURL(
      workspaceRoutePattern('tests\\/personas(?:\\?|$)'),
      { timeout: 30000 },
    );
    await this.page.waitForLoadState('domcontentloaded');
  }

  async openPersonaEditor(name: string) {
    await this.gotoFiltered(name);

    const href = await this.page
      .getByRole('link', { name })
      .getAttribute('href');
    expect(href).toBeTruthy();
    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('tests\\/personas\\/[a-zA-Z0-9-]+'),
      ready: this.page.getByTestId('persona-name-input'),
    });
    await waitForHydration(this.page.getByTestId('persona-name-input'));
    await expect(
      this.page.getByTestId('persona-name-input'),
    ).toBeEnabled();
  }

  async updatePersona(name: string, newName: string) {
    await this.openPersonaEditor(name);

    // Filled again until it holds: React resets a controlled field that was filled before it hydrated.
    const nameField = this.page.getByTestId('persona-name-input');
    await expect(async () => {
      await nameField.fill(newName);
      await this.page.waitForTimeout(500);
      await expect(nameField).toHaveValue(newName, { timeout: 1_000 });
    }).toPass({ timeout: 30_000 });
    await this.page.getByTestId('persona-form-submit').click();

    await expect(
      this.page.getByText(/Persona updated successfully/i),
    ).toBeVisible({
      timeout: 15000,
    });
  }

  async deletePersona(name: string) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    await row.getByTestId('persona-row-actions-menu').click();
    await this.page.getByTestId('persona-row-delete').click();
    await expect(this.page.getByRole('dialog')).toBeVisible({
      timeout: 10_000,
    });
    await this.page.getByTestId('confirm-delete-submit').click();
    await expect(this.page.getByRole('dialog')).toBeHidden({ timeout: 15_000 });
  }

  async expectPersonaVisible(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name).first()).toBeVisible();
    });
  }

  async expectPersonaHidden(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name)).toHaveCount(0);
    });
  }

  async expectPersonaListVersion(name: string, version: number) {
    await this.gotoFiltered(name);
    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    await expect(row.getByTestId('persona-row-version')).toHaveText(
      String(version),
    );
  }

  /**
   * A click that lands before React hydrates the form focuses the trigger and opens nothing, and
   * an untimed wait for the option then hung until the test's 300 s timeout (#1314). So the
   * trigger is clicked until the option is actually there — not again while it is, since the
   * open list blocks pointer events outside it and that click would only time out — and the
   * choice is then read back from the trigger.
   */
  async selectFromDropdown(trigger: Locator, optionLabel: string) {
    const option = this.page.getByRole('option', { name: optionLabel, exact: true });

    await expect(async () => {
      if (!(await option.isVisible().catch(() => false))) {
        await trigger.click({ timeout: 10_000 });
      }
      await expect(option).toBeVisible({ timeout: 5_000 });
    }).toPass({ timeout: 60_000, intervals: [500, 1_000, 2_000] });

    await option.click();
    await expect(trigger).toContainText(optionLabel);
  }
}

/** The fields the create and the edit page share. */
export class PersonaFormObject {
  constructor(private readonly page: Page) {}

  async openNew(accountId: string) {
    await this.open(`/workspace/${accountId}/tests/personas/new`);
  }

  async openEdit(accountId: string, id: string) {
    await this.open(`/workspace/${accountId}/tests/personas/${id}`);
  }

  private async open(url: string) {
    await this.page.goto(url);
    const name = this.page.getByRole('textbox', { name: /Persona Name/i });
    await expect(name).toBeVisible({ timeout: 60_000 });
    await waitForHydration(name);
  }

  async choose(testId: string, option: string) {
    await new PersonasPageObject(this.page).selectFromDropdown(this.page.getByTestId(testId), option);
  }

  async fill(testId: string, value: string) {
    const field = this.page.getByTestId(testId);
    await field.fill(value, { timeout: 15_000 });
    await expect(field).toHaveValue(value);
  }

  async addEntry(list: string, value: string) {
    await this.page.getByTestId(`${list}-add`).click({ timeout: 15_000 });
    await this.page.getByTestId(`${list}-input`).last().fill(value);
  }

  async removeEntries(list: string) {
    const remove = this.page.getByTestId(`${list}-remove`);
    await expect(remove.first()).toBeVisible();
    while ((await remove.count()) > 0) await remove.first().click();
  }

  async create() {
    await this.page.getByTestId('persona-form-submit').click({ timeout: 15_000 });
    await expect(this.page.getByText('Persona created successfully')).toBeVisible({ timeout: 30_000 });
  }

  async save() {
    await this.page.getByTestId('persona-form-submit').click({ timeout: 15_000 });
    await expect(this.page.getByText('Persona updated successfully')).toBeVisible({ timeout: 30_000 });
  }
}
