// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { Page, PageBody, PageHeader, PageMobileNavigation, PageNavigation } from './page';
import { PageTopBarProvider } from './page-top-bar';

describe('PageHeader', () => {
  it('draws the title as the first heading of the page, with the description below it', () => {
    const html = renderToStaticMarkup(<PageHeader title="Deployments" description="What runs where." />);
    expect(html).toMatch(/<h1[^>]*>Deployments<\/h1>\s*<p[^>]*>What runs where\.<\/p>/);
  });

  it('draws no heading and no empty paragraph for what a page does not give', () => {
    const withoutTitle = renderToStaticMarkup(<PageHeader description="Create a new agent" />);
    expect(withoutTitle).not.toContain('<h1');
    expect(withoutTitle).toContain('Create a new agent');
    expect(renderToStaticMarkup(<PageHeader title="Agents" />)).not.toContain('<p');
  });

  it('puts the way back before the title and the actions of the page after it', () => {
    const html = renderToStaticMarkup(
      <PageHeader title="Edit server" backButton={<a href="/mcp">Back</a>}>
        <button>Connect</button>
      </PageHeader>,
    );
    const back = html.indexOf('<a href="/mcp">Back</a>');
    const title = html.indexOf('<h1');
    const action = html.indexOf('<button>Connect</button>');
    expect(back).toBeGreaterThan(-1);
    expect(back).toBeLessThan(title);
    expect(title).toBeLessThan(action);
  });

  it('draws no place for actions when the page has none', () => {
    expect(renderToStaticMarkup(<PageHeader title="Agents" />)).not.toContain('data-slot="page-header-actions"');
    expect(renderToStaticMarkup(<PageHeader title="Agents"><button>New</button></PageHeader>)).toContain('data-slot="page-header-actions"');
  });

  it('shows the path of the page above its title where no bar above the page takes it', () => {
    const html = renderToStaticMarkup(<PageHeader title="Agents" breadcrumbs={<nav data-test="path-bar">Agents</nav>} />);
    expect(html.indexOf('data-test="path-bar"')).toBeGreaterThan(-1);
    expect(html.indexOf('data-test="path-bar"')).toBeLessThan(html.indexOf('<h1'));
  });

  it('leaves the path to the bar above the page where there is one', () => {
    const html = renderToStaticMarkup(
      <PageTopBarProvider>
        <PageHeader title="Agents" breadcrumbs={<nav data-test="path-bar">Agents</nav>} />
      </PageTopBarProvider>,
    );
    expect(html).toContain('<h1');
    expect(html).not.toContain('data-test="path-bar"');
  });

  it('adds the classes of the caller', () => {
    expect(renderToStaticMarkup(<PageHeader title="Agents" className="border-b" />)).toMatch(/<div[^>]*class="[^"]*border-b/);
  });
});

describe('PageBody', () => {
  it('holds the content of the page with the classes of the caller', () => {
    const html = renderToStaticMarkup(<PageBody className="space-y-4">rows</PageBody>);
    expect(html).toMatch(/^<div[^>]*class="[^"]*space-y-4[^"]*"[^>]*>rows<\/div>$/);
  });
});

describe('Page', () => {
  const html = renderToStaticMarkup(
    <Page style="sidebar">
      <div data-part="content">content</div>
      <PageMobileNavigation className="justify-between">menu</PageMobileNavigation>
      <PageNavigation>
        <aside>sidebar</aside>
      </PageNavigation>
    </Page>,
  );

  it('puts the navigation beside the page and the content in the main landmark, whatever the order they are given in', () => {
    const sidebar = html.indexOf('<aside>sidebar</aside>');
    const main = html.indexOf('<main');
    expect(sidebar).toBeGreaterThan(-1);
    expect(sidebar).toBeLessThan(main);
    expect(html).toMatch(/<main[^>]*><div data-part="content">content<\/div><\/main>/);
  });

  it('draws the bar of the phone above the content, outside the main landmark, and only below the width where the sidebar shows', () => {
    const bar = /<header[^>]*class="([^"]*)"[^>]*>menu<\/header>/.exec(html);
    expect(bar).not.toBeNull();
    expect(bar![1]).toContain('md:hidden');
    expect(bar![1]).toContain('justify-between');
    expect(html.indexOf('>menu</header>')).toBeLessThan(html.indexOf('<main'));
    expect(html).not.toMatch(/<main[^>]*>.*menu.*<\/main>/);
  });

  it('draws each part once', () => {
    expect(html.match(/sidebar<\/aside>/g)).toHaveLength(1);
    expect(html.match(/>menu</g)).toHaveLength(1);
    expect(html.match(/>content</g)).toHaveLength(1);
  });
});
