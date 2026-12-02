import { expect, test } from '@playwright/test';

import { PromptsPageObject } from './support/prompts.po';


/**
 * #1452: a broken output contract is refused while the prompt is being edited, on the schema
 * field, with the node and the reason — not saved, to fail every later call. Fixing the schema
 * lets the same save go through.
 */
test.describe('Prompt output contract on save', () => {
  test('refuses a schema that can never be satisfied, and saves it once fixed', async ({
    page,
  }) => {
    const prompts = new PromptsPageObject(page);
    await prompts.setup();

    const name = prompts.generateName('contract-pr');
    await prompts.createPrompt(name, 'Rate the urgency of the request.');
    await prompts.openPromptEditor(name);

    await page.getByTestId('prompt-output-mode-select').click();
    await page.getByRole('option', { name: 'Object (JSON)' }).click();

    const schemaInput = page.getByTestId('prompt-output-schema-input');
    await schemaInput.fill(
      JSON.stringify({
        type: 'object',
        required: ['score'],
        properties: { score: { type: 'integer', minimum: 5, maximum: 3 } },
      }),
    );
    await page.getByTestId('prompt-edit-form-submit').click();

    await expect(
      page.getByText('/properties/score: minimum 5 is greater than maximum 3'),
    ).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(/Prompt updated successfully/i)).toHaveCount(0);

    await schemaInput.fill(
      JSON.stringify({
        type: 'object',
        required: ['score'],
        properties: { score: { type: 'integer', minimum: 1, maximum: 5 } },
      }),
    );
    await prompts.savePromptEditor();
    await expect(
      page.getByText('/properties/score: minimum 5 is greater than maximum 3'),
    ).toHaveCount(0);
  });
});
