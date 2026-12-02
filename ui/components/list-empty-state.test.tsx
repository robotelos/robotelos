import { Bot } from 'lucide-react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { ListEmptyState } from './list-empty-state';

describe('ListEmptyState', () => {
  it('shows the title as a heading that can take focus, the description and the action of an empty list', () => {
    const html = renderToStaticMarkup(
      <ListEmptyState variant="empty" icon={Bot} title="No agents yet" description="Agents you create appear here." action={<button>Create agent</button>} />,
    );
    expect(html).toMatch(/<h3[^>]*tabindex="-1"[^>]*>No agents yet<\/h3>/);
    expect(html).toContain('data-list-focus-heading=""');
    expect(html).toContain('Agents you create appear here.');
    expect(html).toContain('<button>Create agent</button>');
    expect(html).toContain('data-variant="empty"');
    expect(html).toContain('<svg');
  });

  it('shows the parts in the order icon, title, description, action', () => {
    const html = renderToStaticMarkup(<ListEmptyState variant="empty" icon={Bot} title="TITLE" description="DESCRIPTION" action={<button>ACTION</button>} />);
    const order = ['<svg', 'TITLE', 'DESCRIPTION', 'ACTION'].map((part) => html.indexOf(part));
    expect(order).toEqual([...order].sort((a, b) => a - b));
    expect(order.every((at) => at >= 0)).toBe(true);
  });

  it('offers the way back when the filters match nothing, and no action', () => {
    const html = renderToStaticMarkup(
      <ListEmptyState variant="no-matches" title="No matches" description="No agent matches these filters." clearLabel="Clear filters" clearHref="/workspace/a/agents" />,
    );
    expect(html).toMatch(/<a[^>]*href="\/workspace\/a\/agents"[^>]*>Clear filters<\/a>/);
    expect(html).toContain('data-variant="no-matches"');
  });
});
