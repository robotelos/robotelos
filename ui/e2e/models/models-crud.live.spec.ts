import { expect, test } from '@playwright/test';

import { ModelsPageObject } from './support/models.po';

test.describe('Workspace models CRUD', () => {
  test.describe.configure({ mode: 'serial' });

  test('user can update a model', async ({ page }) => {
    const models = new ModelsPageObject(page);
    await models.setup();

    const name = models.generateName('update-model');
    await models.createModel({
      name,
      modelId: 'gpt-4o-update',
      apiKey: 'sk-test-key-12345',
      baseURL: 'https://initial-proxy.example.com/v1',
    });

    const nextName = models.generateName('updated-model');
    const nextBase = 'https://updated-proxy.example.com/v1';
    await models.updateModel(name, nextName, nextBase);

    await models.expectVisible(nextName);
    await models.openModelEditor(nextName);
    await models.expectEditorBaseUrl(nextBase);
  });

  test('user can create an ollama model without a credential', async ({
    page,
  }) => {
    const models = new ModelsPageObject(page);
    await models.setup();

    const name = models.generateName('ollama-model');
    await models.createOllamaModel({ name, modelId: 'llama3.2' });

    await models.expectVisible(name);
    // A model without a credential would show the missing-credential alert;
    // an ollama model must not.
    await models.openModelEditor(name);
    await expect(page.getByTestId('needs-credential')).toHaveCount(0);
  });

  test('user can declare model capabilities and read them back', async ({
    page,
  }) => {
    const models = new ModelsPageObject(page);
    await models.setup();

    const name = models.generateName('model-capabilities');
    await models.createModel({
      name,
      modelId: 'gpt-4o-caps',
      apiKey: 'sk-test-key-12345',
    });

    // The regression this covers: saving capabilities threw
    // `currentVersion.capabilities is not iterable` in the running app while
    // typecheck and every unit test stayed green — the value crosses a package
    // boundary that resolves to compiled output, so only a real save catches it.
    await models.declareModelMetadata(name, {
      contextWindow: 128000,
      maxOutputTokens: 64000,
      capabilities: ['Vision'],
    });

    await models.expectDeclaredMetadata(name, {
      limits: '128k / 64k',
      capability: 'Vision',
    });

    // Declared metadata describes the pinned (provider, model_id) pair, so
    // changing it is a new configuration snapshot — same rule as model_id.
    await models.openModelEditor(name);
    await models.expectConfigSnapshotVersion(2);
  });
});
