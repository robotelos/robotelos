// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The state of a list lives in the URL: each filter is a query parameter of its own name, and the page is `page`,
// counted from one. The server pages read these parameters and load the list; the data table and the filters only
// write them. Everything here is a pure function of the path and the query string.

/** The query parameter of the page, as the list pages read it. */
export const PAGE_PARAM = 'page';

type Search = string | URLSearchParams | { toString(): string };

function copy(search: Search): URLSearchParams {
  return new URLSearchParams(typeof search === 'string' ? search : search.toString());
}

function href(pathname: string, params: URLSearchParams): string {
  const query = params.toString();
  return query ? `${pathname}?${query}` : pathname;
}

/** The value a filter has in the URL; empty when it is not set. */
export function filterValue(search: Search, name: string): string {
  return copy(search).get(name) ?? '';
}

/**
 * The URL with the filter `name` set to `value`. An empty value removes the filter. The page is dropped: a list that is
 * filtered anew starts at its first page.
 */
export function filterHref(pathname: string, search: Search, name: string, value: string): string {
  const params = copy(search);
  const trimmed = value.trim();
  if (trimmed) {
    params.set(name, trimmed);
  } else {
    params.delete(name);
  }
  params.delete(PAGE_PARAM);
  return href(pathname, params);
}

/** The page of the URL as an index counted from zero; the first page for anything that is not a page number. */
export function pageIndexOf(search: Search): number {
  const page = Number.parseInt(copy(search).get(PAGE_PARAM) ?? '', 10);
  return Number.isFinite(page) && page > 1 ? page - 1 : 0;
}

/** The URL of the page with the index `pageIndex` (counted from zero), with the filters kept. */
export function pageHref(pathname: string, search: Search, pageIndex: number): string {
  const params = copy(search);
  if (pageIndex > 0) {
    params.set(PAGE_PARAM, String(pageIndex + 1));
  } else {
    params.delete(PAGE_PARAM);
  }
  return href(pathname, params);
}

/** The URL with all the named filters and the page removed; everything else in the query is kept. */
export function clearFiltersHref(pathname: string, search: Search, names: readonly string[]): string {
  const params = copy(search);
  for (const name of names) params.delete(name);
  params.delete(PAGE_PARAM);
  return href(pathname, params);
}

/** Whether one of the named filters has a value in the URL. */
export function hasActiveFilters(search: Search, names: readonly string[]): boolean {
  return names.some((name) => filterValue(search, name) !== '');
}

/**
 * The behaviour of a text filter, apart from React so that it can be driven and tested without a browser. What is typed
 * is written into the URL when the typing pauses, or at once on Enter; Escape clears the field and the filter. The URL is
 * built from the query at the moment of writing (`location`), not from the one at the keystroke: a filter changed
 * during the pause is kept. When the URL changes from outside, a pending write is dropped so that it cannot undo that
 * change, and the field takes the value of the URL.
 */
export function createTextFilter(options: {
  paramName: string;
  /** The value the URL has when the filter starts. */
  initial: string;
  pauseMs: number;
  /** The path and the query string of the URL now. */
  location: () => { pathname: string; search: Search };
  replace: (href: string) => void;
  setField: (value: string) => void;
}) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  // What this filter last asked the URL to hold: a URL that changes to anything else was changed from outside.
  let written = options.initial;

  const write = (text: string) => {
    clearTimeout(timer);
    const value = text.trim();
    if (value === written) return;
    written = value;
    const { pathname, search } = options.location();
    options.replace(filterHref(pathname, search, options.paramName, value));
  };

  return {
    typed(text: string) {
      clearTimeout(timer);
      timer = setTimeout(() => write(text), options.pauseMs);
    },
    enter: write,
    escape() {
      options.setField('');
      write('');
    },
    urlChanged(inUrl: string) {
      if (inUrl === written) return;
      written = inUrl;
      clearTimeout(timer);
      options.setField(inUrl);
    },
    dispose() {
      clearTimeout(timer);
    },
  };
}
