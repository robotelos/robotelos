// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

// The page the sign-in sends a person back to (lib/safe-redirect-path.ts, app/auth/sign-in/page.tsx): a path of this
// application and nothing else. Browsers drop tabs and line breaks from a URL and read a backslash as a slash, so some
// paths that look local leave the site.

const login = (next?: string) => (next === undefined ? "/auth/login" : `/auth/login?next=${encodeURIComponent(next)}`);

const refused: { name: string; next: string }[] = [
  { name: "a tab after the slash", next: "/\t/evil.com" },
  { name: "a line break after the slash", next: "/\n/evil.com" },
  { name: "two slashes", next: "//evil.com" },
  { name: "a backslash", next: String.raw`/\evil.com` },
  { name: "a scheme", next: "javascript:alert(1)" },
  { name: "a full address", next: "https://evil.com/" },
  { name: "an encoded slash", next: "/%2f/evil.com" },
  { name: "an encoded backslash", next: "/%5cevil.com" },
];

for (const { name, next } of refused) {
  test(`a return path with ${name} is not offered to the sign-in`, async ({ page }) => {
    await page.goto(`/auth/sign-in?next=${encodeURIComponent(next)}`);
    const link = page.getByRole("link", { name: /Continue with your identity provider/ });
    // The link goes to the plain login: no return path, and nothing that leaves the site.
    await expect(link).toHaveAttribute("href", login());
    const resolved = await link.evaluate((a) => (a as HTMLAnchorElement).href);
    expect(new URL(resolved).origin).toBe(new URL(page.url()).origin);
    expect(new URL(resolved).search).toBe("");
  });
}

test("a path of the application is kept for the sign-in", async ({ page }) => {
  await page.goto("/auth/sign-in?next=/workspace/x/agents");
  const link = page.getByRole("link", { name: /Continue with your identity provider/ });
  await expect(link).toHaveAttribute("href", login("/workspace/x/agents"));
  const resolved = new URL(await link.evaluate((a) => (a as HTMLAnchorElement).href));
  expect(resolved.origin).toBe(new URL(page.url()).origin);
  expect(resolved.searchParams.get("next")).toBe("/workspace/x/agents");
});

test("a path with a query and a fragment is kept whole", async ({ page }) => {
  await page.goto(`/auth/sign-in?next=${encodeURIComponent("/workspace/x/agents?page=2&scope=team")}`);
  await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute(
    "href",
    login("/workspace/x/agents?page=2&scope=team"),
  );
});
