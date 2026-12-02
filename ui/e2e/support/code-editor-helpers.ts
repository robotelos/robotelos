import { type Page, expect } from '@playwright/test';

/** First CodeMirror surface inside a {@link TemplateEditor} (resources, prompts, skills, etc.). */
export function firstTemplateEditorContent(page: Page) {
  return page.locator('.template-code-editor .cm-content').first();
}

export async function expectTemplateEditorContains(
  page: Page,
  snippet: string,
) {
  const editor = firstTemplateEditorContent(page);
  await expect(editor).toBeVisible({ timeout: 15_000 });
  await expect(editor).toContainText(snippet, { timeout: 15_000 });
}
