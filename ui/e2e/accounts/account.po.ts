// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, type Page } from "@playwright/test";

const PROFILE_API = "/api/v1/users/me/personal-account";

/** Page object for the personal profile settings: display name and picture URL. */
export class AccountPageObject {
  readonly #page: Page;

  constructor(page: Page) {
    this.#page = page;
  }

  // Fills a field and submits, retrying the whole step because the form can still be hydrating on the first try.
  async #saveField(testId: string, value: string, submit: () => Promise<unknown>) {
    await expect(async () => {
      const field = this.#page.getByTestId(testId);
      await field.fill(value);
      await expect(field).toHaveValue(value);

      const saved = this.#page.waitForResponse(
        (res) => res.request().method() === "PATCH" && res.url().includes(PROFILE_API),
        { timeout: 45_000 },
      );
      await submit();
      expect((await saved).ok()).toBeTruthy();
    }).toPass({ timeout: 60_000 });
  }

  async updateName(name: string) {
    await this.#saveField("account-display-name", name, () =>
      this.#page.locator('[data-test="update-account-name-form"]').getByRole("button", { name: "Save profile" }).click(),
    );
  }

  async updatePictureUrl(pictureUrl: string) {
    await this.#saveField("account-picture-url", pictureUrl, () =>
      this.#page.locator('[data-test="update-account-picture-form"] button[type="submit"]').click(),
    );
  }
}
