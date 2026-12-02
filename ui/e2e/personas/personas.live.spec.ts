import { expect, test } from '@playwright/test';

import { PersonasPageObject } from './support/personas.po';

test.describe('Workspace personas CRUD', () => {
  test.describe.configure({ mode: 'serial' });
  // The first visit of a route compiles it in the Next.js dev server, then the form has to hydrate.
  test.describe.configure({ timeout: 90_000 });

  test('user can create a persona', async ({ page }) => {
    const personas = new PersonasPageObject(page);
    await personas.setup();

    const name = personas.generatePersonaName('create-persona');
    await personas.createPersona(name);

    await personas.expectPersonaVisible(name);
  });

  test('update persona shows validation when name is cleared', async ({
    page,
  }) => {
    const personas = new PersonasPageObject(page);
    await personas.setup();

    const name = personas.generatePersonaName('persona-val');
    await personas.createPersona(name);

    await personas.openPersonaEditor(name);
    await page.getByTestId('persona-name-input').fill('');
    await page.getByTestId('persona-form-submit').click();

    await expect(page.getByText('Name is required').first()).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText(/Persona updated successfully/i)).toHaveCount(
      0,
    );
  });

  test('user can update a persona', async ({ page }) => {
    const personas = new PersonasPageObject(page);
    await personas.setup();

    const name = personas.generatePersonaName('update-persona');
    await personas.createPersona(name);

    const nextName = personas.generatePersonaName('updated-persona');
    await personas.updatePersona(name, nextName);

    await personas.expectPersonaVisible(nextName);
  });

  test('updating a persona increments the optimistic version column', async ({
    page,
  }) => {
    const personas = new PersonasPageObject(page);
    await personas.setup();

    const name = personas.generatePersonaName('persona-version');
    await personas.createPersona(name);
    await personas.expectPersonaListVersion(name, 1);

    const nextName = personas.generatePersonaName('persona-version-2');
    await personas.updatePersona(name, nextName);
    await personas.expectPersonaListVersion(nextName, 2);
  });

  test('user can delete a persona', async ({ page }) => {
    const personas = new PersonasPageObject(page);
    await personas.setup();

    const name = personas.generatePersonaName('delete-persona');
    await personas.createPersona(name);

    await personas.deletePersona(name);
    await personas.expectPersonaHidden(name);
  });
});
