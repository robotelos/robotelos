import { test } from '@playwright/test';

import { MockUsersPageObject } from './support/mock-users.po';

test.describe('Workspace mock users CRUD', () => {
  test.describe.configure({ mode: 'serial' });
  // The first visit of a route compiles it in the Next.js dev server, then the form has to hydrate.
  test.describe.configure({ timeout: 90_000 });

  test('user can create a mock user', async ({ page }) => {
    const mockUsers = new MockUsersPageObject(page);
    await mockUsers.setup();

    const name = mockUsers.generateName('create-mock-user');
    const userId = mockUsers.generateUserId('create-mock-user-id');
    await mockUsers.createMockUser(
      name,
      userId,
      'Mock user created via Playwright',
      {
        scope: 'personal',
      },
    );

    await mockUsers.expectVisible(name);
  });

  test('user can update a mock user', async ({ page }) => {
    const mockUsers = new MockUsersPageObject(page);
    await mockUsers.setup();

    const name = mockUsers.generateName('update-mock-user');
    const userId = mockUsers.generateUserId('update-mock-user-id');
    await mockUsers.createMockUser(name, userId, undefined, {
      scope: 'personal',
    });

    const nextName = mockUsers.generateName('updated-mock-user');
    await mockUsers.updateMockUser(name, nextName);

    await mockUsers.expectVisible(nextName);
  });

  test('updating a mock user increments the optimistic version column', async ({
    page,
  }) => {
    const mockUsers = new MockUsersPageObject(page);
    await mockUsers.setup();

    const name = mockUsers.generateName('mock-user-version');
    const userId = mockUsers.generateUserId('mock-user-version-id');
    await mockUsers.createMockUser(name, userId, undefined, {
      scope: 'personal',
    });
    await mockUsers.expectMockUserListVersion(name, 1);

    const nextName = mockUsers.generateName('mock-user-version-2');
    await mockUsers.updateMockUser(name, nextName);
    await mockUsers.expectMockUserListVersion(nextName, 2);
  });

  test('user can delete a mock user', async ({ page }) => {
    const mockUsers = new MockUsersPageObject(page);
    await mockUsers.setup();

    const name = mockUsers.generateName('delete-mock-user');
    const userId = mockUsers.generateUserId('delete-mock-user-id');
    await mockUsers.createMockUser(name, userId, undefined, {
      scope: 'personal',
    });

    await mockUsers.deleteMockUser(name);
    await mockUsers.expectHidden(name);
  });
});
