// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import type { ReactNode, ComponentProps, CSSProperties } from 'react';

import Link from 'next/link';

import { useSearchParams, usePathname } from 'next/navigation';

// Headless table engine; this file only draws what it computes.
import { flexRender, getCoreRowModel, useReactTable, type ColumnDef } from '@tanstack/react-table';

import { ChevronsRight, ChevronLeft, ChevronRight, ChevronsLeft } from 'lucide-react';

import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';

import { cn } from '~/lib/utils';

// URL helpers shared with the filters.
import { pageIndexOf, pageHref } from './table-url-state';

type TableAttributes = ComponentProps<'table'> & { [attribute: `data-${string}`]: string | undefined };

export interface DataTableProps<TData> extends Omit<ComponentProps<'div'>, 'children'> {
  columns: ColumnDef<TData>[];
  /** Rows to show. When `pageCount` is set these are the rows of one page, already cut by the server. */
  data: TData[];
  /** Number of pages of the whole list. Without it there is no pager. */
  pageCount?: number;
  /** Page shown, from zero. Without it the page in the URL is used. */
  pageIndex?: number;
  /** Page size. The server cuts the page, so the table does not use it. */
  pageSize?: number;
  /** Attributes for the `<table>` element, for example `data-test`. */
  tableProps?: TableAttributes;
}

// TanStack gives every column a width (150 by default), which hides whether a
// caller asked for one. The default is replaced with this marker, and a column
// still carrying it gets no width style.
const UNSET_WIDTH = 0;

function widthStyle(def: { size?: number }): CSSProperties | undefined {
  return def.size === undefined || def.size === UNSET_WIDTH ? undefined : { width: def.size };
}

/**
 * Plain table of records: a header row and one row per record, in the order
 * given. It does not sort, filter or cut rows; the page loads the list the way
 * the URL asks. With more than one page a pager appears below, whose links set
 * the `page` URL parameter and keep every other one.
 */
export function DataTable<TData>({
  columns,
  data,
  pageCount,
  pageIndex,
  pageSize: _pageSize,
  tableProps,
  className,
  ...divProps
}: DataTableProps<TData>) {
  const { t } = useTranslation('common');

  const table = useReactTable({
    data,
    columns,
    defaultColumn: { size: UNSET_WIDTH },
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
  });

  const { rows } = table.getRowModel();
  const showPager = pageCount !== undefined && pageCount > 1;

  return (
    <div {...divProps} data-slot="data-table" className={cn('flex flex-col gap-2', className)}>
      <div className="overflow-hidden rounded-md border">
        <Table {...tableProps}>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id}>
                {group.headers.map((header) => (
                  <TableHead
                    key={header.id}
                    colSpan={header.colSpan > 1 ? header.colSpan : undefined}
                    style={widthStyle(header.column.columnDef)}
                  >
                    {header.isPlaceholder
                      ? null
                      : flexRender(header.column.columnDef.header, header.getContext())}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>

          <TableBody>
            {rows.length === 0 ? (
              <TableRow>
                <TableCell
                  colSpan={table.getVisibleLeafColumns().length}
                  className="text-muted-foreground h-24 text-center"
                >
                  {t('noData', { defaultValue: 'No data available' })}
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => (
                <TableRow key={row.id} className="bg-background/80 hover:bg-accent/60">
                  {row.getVisibleCells().map((cell) => (
                    <TableCell key={cell.id} style={widthStyle(cell.column.columnDef)}>
                      {flexRender(cell.column.columnDef.cell, cell.getContext())}
                    </TableCell>
                  ))}
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>

      {showPager ? <Pager pageCount={pageCount} pageIndex={pageIndex} /> : null}
    </div>
  );
}

// A component of its own so that a table without pages never reads the URL
// (a page prerendered ahead of time would otherwise need a Suspense boundary).
function Pager({ pageCount, pageIndex }: { pageCount: number; pageIndex?: number }) {
  const { t } = useTranslation('common');
  const pathname = usePathname();
  const search = useSearchParams();

  const lastIndex = pageCount - 1;
  // A page past the end shows as the last page, which is what the server pages answer with.
  const here = Math.min(Math.max(pageIndex ?? pageIndexOf(search), 0), lastIndex);
  const hrefOf = (index: number) => pageHref(pathname, search, index);

  const hasPrevious = here > 0;
  const hasNext = here < lastIndex;

  return (
    <nav
      data-slot="data-table-pagination"
      aria-label={t('pagination', { defaultValue: 'Pagination' })}
      className="flex items-center justify-end gap-2"
    >
      <span className="text-muted-foreground text-xs" aria-live="polite">
        {t('pageOfPages', {
          defaultValue: 'Page {{page}} of {{total}}',
          page: here + 1,
          total: pageCount,
        })}
      </span>

      <PagerStep label={t('firstPage', { defaultValue: 'First page' })} href={hasPrevious ? hrefOf(0) : undefined}>
        <ChevronsLeft />
      </PagerStep>
      <PagerStep
        label={t('previousPage', { defaultValue: 'Previous page' })}
        href={hasPrevious ? hrefOf(here - 1) : undefined}
      >
        <ChevronLeft />
      </PagerStep>
      <PagerStep label={t('nextPage', { defaultValue: 'Next page' })} href={hasNext ? hrefOf(here + 1) : undefined}>
        <ChevronRight />
      </PagerStep>
      <PagerStep label={t('lastPage', { defaultValue: 'Last page' })} href={hasNext ? hrefOf(lastIndex) : undefined}>
        <ChevronsRight />
      </PagerStep>
    </nav>
  );
}

/** One pager button: a link when there is a page to go to, a disabled button when there is not. */
function PagerStep({ label, href, children }: { label: string; href?: string; children: ReactNode }) {
  if (href === undefined) {
    return (
      <Button type="button" variant="outline" size="icon-sm" aria-label={label} disabled>
        {children}
      </Button>
    );
  }

  return (
    <Button asChild variant="outline" size="icon-sm">
      <Link href={href} aria-label={label}>
        {children}
      </Link>
    </Button>
  );
}
