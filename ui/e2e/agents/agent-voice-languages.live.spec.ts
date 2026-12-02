import { type Page, expect, test } from '@playwright/test';

import { gotoAndWaitForPage } from '../support/navigation';
import {
  WORKSPACE_BASE,
  workspaceRoutePattern,
} from '../support/workspace-test-constants';

/**
 * Per-language voice configuration in the agent form, against
 * the Go-backed agent ID and section route.
 *
 * Writes nothing: every assertion is on client-side form state, so the spec is
 * safe against a shared local stack and leaves no agent version behind.
 *
 * It runs against an **empty voice catalog**, which is the day-one state on every
 * environment and the one where the UI has to behave well without help — no
 * approved voices to pick, and an author who has added a language row but not
 * filled it in.
 */
const AGENT_ID = process.env.PLAYWRIGHT_AGENT_ID;

async function openVoiceSection(page: Page) {
  await gotoAndWaitForPage({
    page,
    // The voice settings are on Settings › Runtime (#1881).
    url: `${WORKSPACE_BASE}/agents/${AGENT_ID}/settings/runtime`,
    urlPattern: workspaceRoutePattern(
      `agents/${AGENT_ID}/settings/runtime`,
    ),
    ready: page.getByText(/^Languages$/i).first(),
  });
}

async function addLanguageRow(page: Page, label: RegExp) {
  await page.getByRole('combobox', { name: /add language/i }).click();
  await page.getByRole('option', { name: label }).click();
  await page.getByRole('button', { name: /^(Add|Hinzufügen)$/i }).click();
}

test.describe('Agent per-language voice configuration', () => {
  test.describe.configure({ mode: 'serial' });
  // The live stack setup does not create an agent for this spec yet; without PLAYWRIGHT_AGENT_ID it is skipped, and does not stop the other specs from loading.
  test.skip(!AGENT_ID, 'PLAYWRIGHT_AGENT_ID names the agent to open');
  test('an agent with no rows says it uses platform defaults', async ({
    page,
  }) => {
    await openVoiceSection(page);

    await expect(page.getByText(/^Languages$/i).first()).toBeVisible();

    // The whole point of this copy: no rows is the pre-feature behaviour, not a
    // broken table, and it must not read as an error.
    await expect(
      page.getByText(/using platform defaults — one voice for every language/i),
    ).toBeVisible();
  });

  test('mid-call language switching is off by default', async ({ page }) => {
    await openVoiceSection(page);

    const midCall = page.getByRole('switch', {
      name: /allow mid-call language switching/i,
    });

    await expect(midCall).toBeVisible();
    // A single-language service that flips voice on a loanword is worse than one
    // that never flips, so the conservative default is the contract.
    await expect(midCall).toHaveAttribute('aria-checked', 'false');
  });

  test('adding a language replaces the empty state with a row', async ({
    page,
  }) => {
    await openVoiceSection(page);

    await addLanguageRow(page, /Polski \(pl\)/);

    await expect(
      page.getByText(/using platform defaults — one voice for every language/i),
    ).toBeHidden();
    await expect(page.getByText(/Polski \(pl\)/).first()).toBeVisible();
  });

  test('a row with no approved voices points at the platform admin', async ({
    page,
  }) => {
    await openVoiceSection(page);

    await addLanguageRow(page, /Polski \(pl\)/);

    // Reachable on day one, before any catalog sync — so it has to say something
    // actionable rather than render an empty picker.
    await expect(
      page.getByText(/no approved voices for Polski \(pl\) yet/i),
    ).toBeVisible();
  });

  test('a fallback selector appears only once a row exists', async ({
    page,
  }) => {
    await openVoiceSection(page);

    const fallback = page.getByRole('combobox', {
      name: /fallback when the language has no row/i,
    });
    await expect(fallback).toBeHidden();

    await addLanguageRow(page, /Polski \(pl\)/);

    await expect(fallback).toBeVisible();
  });

  test('advanced discloses the model fields, hidden by default', async ({
    page,
  }) => {
    await openVoiceSection(page);
    await addLanguageRow(page, /Polski \(pl\)/);

    // Model strings stay out of the way: the audience picks a voice, not a model.
    await expect(page.getByText(/^TTS model$/i)).toBeHidden();

    await page.getByRole('button', { name: /^(Advanced|Erweitert)$/i }).click();

    await expect(page.getByText(/^TTS model$/i)).toBeVisible();
    await expect(page.getByText(/^STT model$/i)).toBeVisible();
  });

  test('removing the row restores the empty state', async ({ page }) => {
    await openVoiceSection(page);
    await addLanguageRow(page, /Polski \(pl\)/);

    await page.getByRole('button', { name: /remove pl/i }).click();

    await expect(
      page.getByText(/using platform defaults — one voice for every language/i),
    ).toBeVisible();
  });
});
