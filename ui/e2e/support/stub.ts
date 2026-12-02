// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";

// What the stub specs that need the stand-in Control API share (agents, personalities, shell, accounts): the project of the stand-in Control API (control-api-server.mjs) and the way
// a spec asks that API to answer its pages' server-side calls.

export const ACCOUNT = "22222222-2222-4222-8222-222222222222";
const stubPort = process.env.ROBOTELOS_E2E_STUB_PORT ?? "8293";

/**
 * Makes the stand-in Control API answer the server-side calls of this spec's pages and keep its writes apart from other
 * specs. Returns what it has been asked to write: "METHOD /path" lines, oldest first.
 */
export async function useStubApi(page: Page, testInfo: TestInfo) {
  const name = `w${testInfo.workerIndex}-${testInfo.testId}`.replace(/[^a-z0-9-]/gi, "");
  await page.context().addCookies([{ name: "robotelos_stub", value: name, url: String(testInfo.project.use.baseURL) }]);
  return {
    writes: async (): Promise<string[]> => (await fetch(`http://127.0.0.1:${stubPort}/__calls/${name}`)).json() as Promise<string[]>,
  };
}

/** Waits until React has taken over the element: a field typed into before that would lose what was typed. */
export async function hydrated(locator: Locator) {
  await expect
    .poll(() => locator.evaluate((el) => Object.keys(el).some((key) => key.startsWith("__reactProps$"))), { timeout: 30_000 })
    .toBe(true);
}
