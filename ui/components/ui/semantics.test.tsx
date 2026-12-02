import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { CardTitle } from './card';
import { Input } from './input';
import { Textarea } from './textarea';

// Two places where the generated shadcn components were changed on purpose, because the screens and the Playwright specs
// depend on them (they differ visually from the earlier UI kit; see docs/architecture/ui-independence.md, section "Known visual differences from the earlier UI kit").
describe('components changed from the shadcn output', () => {
  it('CardTitle is a heading, so the outline of the page and the heading role of the cards survive', () => {
    expect(renderToStaticMarkup(<CardTitle>What happened</CardTitle>)).toMatch(/^<h3 [^>]*>What happened<\/h3>$/);
  });

  it('text fields keep a transparent background in the dark theme, not a translucent grey fill', () => {
    expect(renderToStaticMarkup(<Input />)).not.toContain('dark:bg-input');
    expect(renderToStaticMarkup(<Textarea />)).not.toContain('dark:bg-input');
  });
});
