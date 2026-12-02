/**
 * What a list page shows below its header (#1287).
 *
 * - `rows`: the table.
 * - `empty`: nothing exists yet — say what will appear here and how to create
 *   the first one.
 * - `no-matches`: things exist, but the filters match none of them. Offer
 *   to clear the filters.
 * - `past-end`: a `?page=` points past the last page, filtered or not. Offer
 *   the first page, filters kept: it may well hold matches (#1287 review).
 *
 * A failed load is none of these. Loaders throw, and the route's error
 * boundary shows the error with a retry, so a broken list never reads as an
 * empty one.
 */
export type ListState = 'rows' | 'empty' | 'no-matches' | 'past-end';

export function resolveListState(input: {
  rowCount: number;
  page: number;
  hasActiveFilters: boolean;
}): ListState {
  if (input.rowCount > 0) {
    return 'rows';
  }

  const firstPage = !Number.isFinite(input.page) || input.page <= 1;

  if (!firstPage) {
    return 'past-end';
  }

  return input.hasActiveFilters ? 'no-matches' : 'empty';
}

/**
 * The first page of a list with its filters kept: where `past-end` sends
 * someone. What the base address already holds (a tab) stays; empty values
 * are dropped, and so is `page`. With `keys`, only those are carried over.
 */
export function listFirstPageHref(
  base: string,
  params: Record<string, string | string[] | undefined>,
  keys?: readonly string[],
): string {
  const [path, existing = ''] = base.split('?', 2);
  const search = new URLSearchParams(existing);
  search.delete('page');
  for (const [key, value] of Object.entries(params)) {
    if (key === 'page' || (keys && !keys.includes(key))) continue;
    const values = (Array.isArray(value) ? value : [value]).filter(
      (item): item is string => Boolean(item),
    );
    search.delete(key);
    for (const item of values) search.append(key, item);
  }
  const query = search.toString();
  return query ? `${path}?${query}` : (path ?? base);
}

type SearchParamValue = string | string[] | undefined;

/**
 * Whether any of the named URL parameters narrows the list. Paging, tabs and
 * sorting are not filters: they change what is shown, not what exists.
 */
export function hasActiveListFilters(
  searchParams: Record<string, SearchParamValue>,
  filterKeys: readonly string[],
): boolean {
  return filterKeys.some((key) => {
    const value = searchParams[key];
    const values = Array.isArray(value) ? value : [value];

    return values.some((item) => (item ?? '').trim().length > 0);
  });
}

/**
 * A list page's state from its own filter parameters (#1860): one function
 * per page, so a test can pin which parameters count as filters there.
 */
export function listStateFor(filterKeys: readonly string[]) {
  return (input: {
    rowCount: number;
    page: number;
    searchParams: Record<string, SearchParamValue>;
  }): ListState =>
    resolveListState({
      rowCount: input.rowCount,
      page: input.page,
      hasActiveFilters: hasActiveListFilters(input.searchParams, filterKeys),
    });
}
