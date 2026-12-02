import { type Page, expect } from '@playwright/test';

/** Asserts the version selector trigger shows `v{version}` on an entity edit form. */
export async function expectVersionSelectShowsVersion(
  page: Page,
  triggerTestId: string,
  version: number,
): Promise<void> {
  await expect(
    page.getByRole('heading', { name: /Version Selection/i }),
  ).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId(triggerTestId)).toHaveText(
    new RegExp(`v${version}(?!\\d)`),
    { timeout: 15_000 },
  );
}
