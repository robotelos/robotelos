// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** What a page request carries: the token of the page to read, the page size and the stop signal. */
export interface PageRequest {
  pageToken?: string;
  pageSize?: number;
  signal?: AbortSignal;
}

export interface PagingOptions {
  /** The most rows of a page (`pageSize` of the request). The server picks its default when omitted. */
  pageSize?: number;
  /** The token to start from, for resuming; omitted starts at the first page. */
  pageToken?: string;
  /**
   * Stops the iteration. It is passed to every page request, so a request in flight is aborted; between pages
   * an aborted signal ends the iteration without another request.
   */
  signal?: AbortSignal;
}

/**
 * Walks a list RPC page by page over `pageToken` / `nextPageToken`. `fetchPage` makes one request and returns
 * the response body; the iteration ends when `nextPageToken` is empty. A token that repeats is a server bug and
 * throws instead of looping.
 */
export async function* paginate<Page extends { nextPageToken?: string | undefined }>(
  fetchPage: (request: PageRequest) => Promise<Page>,
  options: PagingOptions = {},
): AsyncGenerator<Page, void, undefined> {
  const seen = new Set<string>();
  let token = options.pageToken ?? "";
  for (;;) {
    if (options.signal?.aborted) return;
    const request: PageRequest = {};
    if (token !== "") request.pageToken = token;
    if (options.pageSize !== undefined) request.pageSize = options.pageSize;
    if (options.signal) request.signal = options.signal;
    const page = await fetchPage(request);
    yield page;
    const next = page.nextPageToken ?? "";
    if (next === "") return;
    if (seen.has(next) || next === token) throw new Error(`The server returned the page token ${JSON.stringify(next)} twice.`);
    seen.add(next);
    token = next;
  }
}

/** Like {@link paginate}, but yields the rows: `select` takes them from a page (for example `(page) => page.models`). */
export async function* paginateItems<Page extends { nextPageToken?: string | undefined }, Item>(
  fetchPage: (request: PageRequest) => Promise<Page>,
  select: (page: Page) => readonly Item[] | undefined,
  options: PagingOptions = {},
): AsyncGenerator<Item, void, undefined> {
  for await (const page of paginate(fetchPage, options)) {
    for (const item of select(page) ?? []) {
      if (options.signal?.aborted) return;
      yield item;
    }
  }
}
