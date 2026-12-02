// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { SidebarProvider } from '~/components/ui/sidebar';

import { PageTopBar, PageTopBarPath, PageTopBarProvider } from './page-top-bar';

async function render(node: React.ReactNode, options: { open?: boolean; lng?: string } = {}) {
  const i18n = createInstance();
  await i18n.init({
    lng: options.lng ?? 'en',
    resources: {
      en: { common: { expandSidebar: 'Expand Sidebar', collapseSidebar: 'Collapse Sidebar' } },
      de: { common: { expandSidebar: 'Seitenleiste erweitern', collapseSidebar: 'Seitenleiste minimieren' } },
    },
  });
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <SidebarProvider defaultOpen={options.open ?? true}>{node}</SidebarProvider>
    </I18nextProvider>,
  );
}

const fold = (html: string) => /<button[^>]*data-sidebar="trigger"[^>]*>/.exec(html)?.[0] ?? '';

describe('PageTopBar', () => {
  it('shows the path it was given while no page has given its own', async () => {
    const html = await render(
      <PageTopBarProvider>
        <PageTopBar path={<nav data-test="path-bar">Acme</nav>} />
      </PageTopBarProvider>,
    );
    expect(html).toContain('<nav data-test="path-bar">Acme</nav>');
  });

  it('has the button that folds the sidebar, named by what it will do and saying the state of the sidebar', async () => {
    const open = fold(await render(<PageTopBarProvider><PageTopBar path={null} /></PageTopBarProvider>, { open: true }));
    expect(open).toContain('aria-label="Collapse Sidebar"');
    expect(open).toContain('aria-expanded="true"');

    const folded = fold(await render(<PageTopBarProvider><PageTopBar path={null} /></PageTopBarProvider>, { open: false }));
    expect(folded).toContain('aria-label="Expand Sidebar"');
    expect(folded).toContain('aria-expanded="false"');
  });

  it('names the button in the language of the page', async () => {
    const html = await render(<PageTopBarProvider><PageTopBar path={null} /></PageTopBarProvider>, { lng: 'de' });
    expect(fold(html)).toContain('aria-label="Seitenleiste minimieren"');
  });

  it('adds the classes of the caller', async () => {
    const html = await render(<PageTopBarProvider><PageTopBar className="lg:px-6" path={null} /></PageTopBarProvider>);
    expect(html).toMatch(/<header[^>]*class="[^"]*lg:px-6/);
  });
});

describe('PageTopBarPath', () => {
  it('draws the path in place when there is no bar to take it', () => {
    expect(renderToStaticMarkup(<PageTopBarPath><nav>Agents</nav></PageTopBarPath>)).toContain('<nav>Agents</nav>');
  });
});

describe('PageTopBarPath under a bar', () => {
  it('draws nothing in place, because it hands its path to the bar and the server render holds only the fallback', async () => {
    const html = await render(
      <PageTopBarProvider>
        <PageTopBar path={<nav>Acme</nav>} />
        <PageTopBarPath><nav>Agents</nav></PageTopBarPath>
      </PageTopBarProvider>,
    );
    expect(html).toContain('<nav>Acme</nav>');
    expect(html).not.toContain('<nav>Agents</nav>');
  });
});
