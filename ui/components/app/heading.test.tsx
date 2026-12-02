import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { Heading } from './heading';

describe('Heading', () => {
  it('renders the element of its level, so the outline of the page follows the level', () => {
    expect(renderToStaticMarkup(<Heading level={4}>Sign in</Heading>)).toMatch(/^<h4 [^>]*>Sign in<\/h4>$/);
    expect(renderToStaticMarkup(<Heading level={6}>Expired</Heading>)).toMatch(/^<h6 [^>]*>Expired<\/h6>$/);
    expect(renderToStaticMarkup(<Heading>Title</Heading>)).toMatch(/^<h1 /);
  });

  it('lets the caller override a class of the level', () => {
    const html = renderToStaticMarkup(
      <Heading level={4} className="text-center text-2xl">
        Join
      </Heading>,
    );
    expect(html).toContain('text-center');
    expect(html).toContain('text-2xl');
    expect(html).not.toContain('text-lg');
  });
});
