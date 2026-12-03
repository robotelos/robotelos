import { Page, expect } from '@playwright/test';

import { eventually, gotoAndWaitForPage } from '../../support/navigation';
import {
  WORKSPACE_BASE,
  createCrudName,
  workspaceRoutePattern,
} from '../../support/workspace-test-constants';

export class ModelsPageObject {
  constructor(private readonly page: Page) {}

  generateName(prefix = 'model') {
    return createCrudName(prefix);
  }

  async setup() {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/models`,
      urlPattern: workspaceRoutePattern('models'),
      ready: this.page.getByRole('button', { name: /Add Model/i }),
    });
    await expect(this.page).not.toHaveURL(/\/auth\/sign-in/);
  }

  async gotoFiltered(name: string) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/models?query=${encodeURIComponent(name)}`,
      urlPattern: workspaceRoutePattern('models(?:\\?|$)'),
      ready: this.page.getByRole('button', { name: /Add Model/i }),
    });
  }

  async createModel(data: {
    name: string;
    modelId: string;
    apiKey: string;
    baseURL?: string;
  }) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/models/new`,
      urlPattern: workspaceRoutePattern('models\\/new'),
      ready: this.page.locator('#name'),
    });
    await this.page.waitForTimeout(1_000);

    await this.page.fill('#name', data.name);
    await this.page.fill('#model_id', data.modelId);
    await this.page.fill('#apiKey', data.apiKey);

    if (data.baseURL) {
      await this.page.fill('#baseURL', data.baseURL);
    }

    await this.page.locator('button[type="submit"]').click();
    try {
      await expect(this.page).toHaveURL(
        workspaceRoutePattern('models(?:\\?|$)'),
        {
          timeout: 15_000,
        },
      );
    } catch {
      await expect(
        this.page.getByText(/Model added successfully/i),
      ).toBeVisible({
        timeout: 30_000,
      });
    }
  }

  /** Ollama has no credential and no URL: picking it hides both fields, and the model saves without a key. */
  async createOllamaModel(data: { name: string; modelId: string }) {
    await gotoAndWaitForPage({
      page: this.page,
      url: `${WORKSPACE_BASE}/models/new`,
      urlPattern: workspaceRoutePattern('models\\/new'),
      ready: this.page.locator('#name'),
    });
    await this.page.waitForTimeout(1_000);

    await this.page.fill('#name', data.name);
    await this.page.fill('#model_id', data.modelId);
    await this.page.locator('#provider').click();
    await this.page.getByRole('option', { name: 'Ollama' }).click();
    await expect(this.page.locator('#apiKey')).toHaveCount(0);
    await expect(this.page.locator('#baseURL')).toHaveCount(0);

    await this.page.locator('button[type="submit"]').click();
    await expect(this.page).toHaveURL(workspaceRoutePattern('models(?:\\?|$)'), {
      timeout: 15_000,
    });
  }

  async openModelEditor(name: string) {
    await this.gotoFiltered(name);

    const link = this.page.getByRole('link', { name }).first();
    const href = await link.getAttribute('href');
    expect(href).toBeTruthy();

    await gotoAndWaitForPage({
      page: this.page,
      url: href!,
      urlPattern: workspaceRoutePattern('models\\/.+'),
      ready: this.page.locator('#name'),
    });
    await this.page.waitForTimeout(1_000);
  }

  async updateModel(name: string, nextName: string, baseURL: string) {
    await this.page.waitForTimeout(2_000);
    await this.openModelEditor(name);

    await this.page.fill('#name', nextName);
    await this.page.fill('#baseURL', baseURL);
    await this.page.locator('button[type="submit"]').click();
    try {
      await expect(this.page).toHaveURL(
        workspaceRoutePattern('models(?:\\?|$)'),
        {
          timeout: 15_000,
        },
      );
    } catch {
      await expect(
        this.page.getByText(/Model updated successfully/i),
      ).toBeVisible({
        timeout: 30_000,
      });
    }
  }

  /**
   * Declare what a model supports: context window, max output tokens and
   * capability chips.
   *
   * Regression cover for a real failure — updating capabilities threw
   * `currentVersion.capabilities is not iterable` at runtime while typecheck
   * and unit tests were green, because the value crosses a package boundary
   * that resolves to compiled output. Only a real save through the form
   * exercises that path.
   */
  async declareModelMetadata(
    name: string,
    data: {
      contextWindow?: number;
      maxOutputTokens?: number;
      capabilities?: string[];
    },
  ) {
    await this.openModelEditor(name);

    if (data.contextWindow !== undefined) {
      await this.page.fill('#context_window', String(data.contextWindow));
    }
    if (data.maxOutputTokens !== undefined) {
      await this.page.fill('#max_output_tokens', String(data.maxOutputTokens));
    }

    for (const capability of data.capabilities ?? []) {
      // The chips are toggle buttons labelled by the capability's display name.
      const chip = this.page.getByRole('button', {
        name: new RegExp(`^${capability}$`, 'i'),
      });
      await expect(chip).toBeVisible();

      // Only click when it is not already selected, so the helper is idempotent.
      if ((await chip.getAttribute('aria-pressed')) !== 'true') {
        await chip.click();
      }
      await expect(chip).toHaveAttribute('aria-pressed', 'true');
    }

    await this.page.locator('button[type="submit"]').click();

    try {
      await expect(this.page).toHaveURL(
        workspaceRoutePattern('models(?:\\?|$)'),
        {
          timeout: 15_000,
        },
      );
    } catch {
      await expect(
        this.page.getByText(/Model updated successfully/i),
      ).toBeVisible({ timeout: 30_000 });
    }
  }

  /** Reads the declared metadata back off the models table row. */
  async expectDeclaredMetadata(
    name: string,
    expected: { limits?: string; capability?: string },
  ) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    await expect(row).toBeVisible();

    if (expected.limits) {
      await expect(row).toContainText(expected.limits);
    }
    if (expected.capability) {
      await expect(row).toContainText(expected.capability);
    }
  }

  async deleteModel(name: string) {
    await this.gotoFiltered(name);

    const row = this.page.getByRole('row').filter({ hasText: name }).first();
    this.page.once('dialog', (dialog) => dialog.accept());
    await row.getByRole('button').click();
    await this.page.getByRole('menuitem', { name: /Delete/i }).click();
    await this.page.waitForLoadState('domcontentloaded');
  }

  async expectVisible(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name).first()).toBeVisible();
    });
  }

  async expectHidden(name: string) {
    await eventually(async () => {
      await this.gotoFiltered(name);
      await expect(this.page.getByText(name)).toHaveCount(0);
    });
  }

  async expectConfigSnapshotVersion(version: number) {
    await expect(this.page.getByTestId('model-config-version')).toHaveText(
      new RegExp(`v${version}\\b`),
    );
  }

  async expectEditorBaseUrl(baseURL: string) {
    await expect(this.page.locator('#baseURL')).toHaveValue(baseURL, {
      timeout: 15_000,
    });
  }

  async saveModelEditor() {
    await this.page.locator('button[type="submit"]').click();
    try {
      await expect(this.page).toHaveURL(
        workspaceRoutePattern('models(?:\\?|$)'),
        {
          timeout: 15_000,
        },
      );
    } catch {
      await expect(
        this.page.getByText(/Model updated successfully/i),
      ).toBeVisible({
        timeout: 30_000,
      });
    }
  }
}
