import { type Page, expect } from '@playwright/test';

import { WORKSPACE_BASE } from './workspace-test-constants';
import { gotoAndWaitForPage } from './navigation';

export function parseWorkspaceEntityId(
  pageUrl: string,
  segment: 'skills' | 'prompts' | 'agents',
): string {
  const re = new RegExp(`/workspace/[^/]+/${segment}/([0-9a-f-]{36})`, 'i');
  const m = pageUrl.match(re);
  if (!m?.[1]) {
    throw new Error(`Could not parse ${segment} id from URL: ${pageUrl}`);
  }
  return m[1];
}

export async function readSkillVersionUuid(
  page: Page,
  version: 1 | 2,
): Promise<string> {
  await page.getByTestId('skill-edit-version-select').click();
  const row = page.getByTestId(`skill-edit-version-option-v${version}`);
  await expect(row).toBeVisible({ timeout: 15_000 });
  const id = await row.getAttribute('data-version-id');
  await page.keyboard.press('Escape');
  if (!id) {
    throw new Error(`Missing data-version-id for skill v${version}`);
  }
  return id;
}

export async function readPromptVersionUuid(
  page: Page,
  version: 1 | 2,
): Promise<string> {
  await page.getByTestId('prompt-edit-version-select').click();
  const row = page.getByTestId(`prompt-edit-version-option-v${version}`);
  await expect(row).toBeVisible({ timeout: 15_000 });
  const id = await row.getAttribute('data-version-id');
  await page.keyboard.press('Escape');
  if (!id) {
    throw new Error(`Missing data-version-id for prompt v${version}`);
  }
  return id;
}

export async function gotoSkillVersionComparePage(params: {
  page: Page;
  skillId: string;
  versionId1: string;
  versionId2: string;
}) {
  const { page, skillId, versionId1, versionId2 } = params;
  const path = `${WORKSPACE_BASE}/skills/${skillId}/compare?v1=${encodeURIComponent(versionId1)}&v2=${encodeURIComponent(versionId2)}`;

  await gotoAndWaitForPage({
    page,
    url: path,
    urlPattern: /\/skills\/.+\/compare/,
    ready: page.getByTestId('skill-comparison-view'),
  });
}

export async function gotoPromptVersionComparePage(params: {
  page: Page;
  promptId: string;
  versionId1: string;
  versionId2: string;
}) {
  const { page, promptId, versionId1, versionId2 } = params;
  const path = `${WORKSPACE_BASE}/prompts/${promptId}/compare?v1=${encodeURIComponent(versionId1)}&v2=${encodeURIComponent(versionId2)}`;

  await gotoAndWaitForPage({
    page,
    url: path,
    urlPattern: /\/prompts\/.+\/compare/,
    ready: page.getByTestId('prompt-comparison-view'),
  });
}
