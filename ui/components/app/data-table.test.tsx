// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ColumnDef } from '@tanstack/react-table';
import { createInstance } from 'i18next';
import { I18nextProvider } from 'react-i18next';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import { DataTable } from './data-table';

const location = vi.hoisted(() => ({ pathname: '/workspace/acme/prompts', search: '' }));

vi.mock('next/navigation', () => ({
  usePathname: () => location.pathname,
  useSearchParams: () => new URLSearchParams(location.search),
}));
vi.mock('next/link', () => ({
  default: ({ href, children, ...rest }: { href: string; children: React.ReactNode }) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));

type Row = { id: string; name: string; version: number };

const columns: ColumnDef<Row>[] = [
  { header: 'Name', accessorKey: 'name' },
  { header: 'Version', accessorKey: 'version', cell: ({ row }) => <b data-test="version">v{row.original.version}</b> },
  { id: 'actions', cell: ({ row }) => <button data-test="row-actions">Actions {row.original.id}</button> },
];

const rows: Row[] = [
  { id: 'a', name: 'Alpha', version: 1 },
  { id: 'b', name: 'Beta', version: 2 },
];

async function render(node: React.ReactNode, options: { lng?: string; search?: string } = {}) {
  location.search = options.search ?? '';
  const i18n = createInstance();
  await i18n.init({
    lng: options.lng ?? 'en',
    resources: {
      en: { common: { pageOfPages: 'Page {{page}} of {{total}}', noData: 'No data available' } },
      de: { common: { pageOfPages: 'Seite {{page}} von {{total}}', noData: 'Keine Daten verfügbar', nextPage: 'Nächste Seite' } },
    },
  });
  return renderToStaticMarkup(<I18nextProvider i18n={i18n}>{node}</I18nextProvider>);
}

const count = (html: string, pattern: RegExp) => html.match(pattern)?.length ?? 0;
const link = (html: string, name: string) => new RegExp(`<a[^>]*aria-label="${name}"[^>]*>`).exec(html)?.[0] ?? '';
const disabled = (html: string, name: string) => new RegExp(`<button[^>]*aria-label="${name}"[^>]*>`).exec(html)?.[0] ?? '';

describe('DataTable', () => {
  it('draws one header row and one row for each record, in the order given, and nothing else as a row', async () => {
    const html = await render(<DataTable columns={columns} data={rows} />);
    expect(count(html, /<tr[\s>]/g)).toBe(3);
    expect(count(html, /<th[\s>]/g)).toBe(3);
    expect(html.indexOf('Alpha')).toBeLessThan(html.indexOf('Beta'));
    expect(html).toMatch(/<th[^>]*>Name<\/th>/);
  });

  it('draws a cell as its column says, and the plain value when the column says nothing', async () => {
    const html = await render(<DataTable columns={columns} data={rows} />);
    expect(html).toContain('<b data-test="version">v2</b>');
    expect(html).toContain('<button data-test="row-actions">Actions a</button>');
    expect(html).toMatch(/<td[^>]*>Alpha<\/td>/);
  });

  it('says that there is no data in one row over all columns when the list is empty', async () => {
    const html = await render(<DataTable columns={columns} data={[]} />);
    expect(count(html, /<tr[\s>]/g)).toBe(2);
    expect(html).toMatch(/<td[^>]*colSpan="3"[^>]*>No data available<\/td>/);
    expect(await render(<DataTable columns={columns} data={[]} />, { lng: 'de' })).toContain('Keine Daten verfügbar');
  });

  it('puts the attributes of tableProps on the table and the other attributes on its frame', async () => {
    const html = await render(
      <DataTable columns={columns} data={rows} tableProps={{ 'data-test': 'prompts-table' }} data-cy="invitations-table" />,
    );
    expect(html).toMatch(/<table[^>]*data-test="prompts-table"/);
    expect(html).toMatch(/<div[^>]*data-cy="invitations-table"/);
  });

  it('gives a column the width it asks for, and no width to the others', async () => {
    const sized: ColumnDef<Row>[] = [
      { header: 'Name', accessorKey: 'name', size: 200 },
      { header: 'Version', accessorKey: 'version' },
    ];
    const html = await render(<DataTable columns={sized} data={rows} />);
    expect(html).toMatch(/<th[^>]*style="width:200px"[^>]*>Name/);
    expect(html).not.toMatch(/<th[^>]*style="[^"]*"[^>]*>Version/);
  });

  describe('paging', () => {
    it('has no pager when it was given no page count, or when there is one page', async () => {
      expect(await render(<DataTable columns={columns} data={rows} />)).not.toContain('data-slot="data-table-pagination"');
      expect(await render(<DataTable columns={columns} data={rows} pageIndex={0} pageSize={10} pageCount={1} />)).not.toContain(
        'data-slot="data-table-pagination"',
      );
    });

    it('shows every row it was given: the server has cut the page', async () => {
      const many = Array.from({ length: 15 }, (_, i) => ({ id: String(i), name: `Row ${i}`, version: i }));
      const html = await render(<DataTable columns={columns} data={many} pageIndex={1} pageSize={10} pageCount={3} />);
      expect(count(html, /<tr[\s>]/g)).toBe(16);
    });

    it('says which page of how many is shown, counted from one', async () => {
      const html = await render(<DataTable columns={columns} data={rows} pageIndex={1} pageSize={10} pageCount={3} />);
      expect(html).toContain('Page 2 of 3');
    });

    it('links to the first, previous, next and last page through the page parameter, keeping the filters', async () => {
      const html = await render(<DataTable columns={columns} data={rows} pageIndex={2} pageSize={10} pageCount={5} />, {
        search: 'query=needle&page=3',
      });
      expect(link(html, 'First page')).toContain('href="/workspace/acme/prompts?query=needle"');
      expect(link(html, 'Previous page')).toContain('href="/workspace/acme/prompts?query=needle&amp;page=2"');
      expect(link(html, 'Next page')).toContain('href="/workspace/acme/prompts?query=needle&amp;page=4"');
      expect(link(html, 'Last page')).toContain('href="/workspace/acme/prompts?query=needle&amp;page=5"');
    });

    it('cannot go before the first page or after the last one', async () => {
      const first = await render(<DataTable columns={columns} data={rows} pageIndex={0} pageSize={10} pageCount={2} />);
      expect(disabled(first, 'First page')).toContain('disabled');
      expect(disabled(first, 'Previous page')).toContain('disabled');
      expect(link(first, 'Next page')).toContain('page=2');

      const last = await render(<DataTable columns={columns} data={rows} pageIndex={1} pageSize={10} pageCount={2} />);
      expect(disabled(last, 'Next page')).toContain('disabled');
      expect(disabled(last, 'Last page')).toContain('disabled');
      expect(link(last, 'Previous page')).toContain('href="/workspace/acme/prompts"');
    });

    it('takes the page from the URL when the caller gives a page count without a page index', async () => {
      const html = await render(<DataTable columns={columns} data={rows} pageSize={10} pageCount={4} />, { search: 'page=3' });
      expect(html).toContain('Page 3 of 4');
    });

    it('shows the last page when the page asked for is past the end', async () => {
      const html = await render(<DataTable columns={columns} data={rows} pageIndex={98} pageSize={10} pageCount={4} />);
      expect(html).toContain('Page 4 of 4');
      expect(disabled(html, 'Next page')).toContain('disabled');
    });

    it('names the pager in the language of the page', async () => {
      const html = await render(<DataTable columns={columns} data={rows} pageIndex={0} pageSize={10} pageCount={2} />, { lng: 'de' });
      expect(html).toContain('Seite 1 von 2');
      expect(link(html, 'Nächste Seite')).toContain('page=2');
    });
  });
});
