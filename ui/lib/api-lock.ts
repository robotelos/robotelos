// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The two conventions every service of the Control API shares: a change names the version it was built on or is
// forced (docs/architecture/multi-surface-operations.md), and a list is read page by page by token (AIP-158).

/** What a change is built on: the version the page loaded, or an explicit override of the lock. */
export type Lock = { expectedVersion: number } | { force: true };

/** The lock as the body fields of a PUT. A version below 1 is never sent: the API refuses it. */
export function lockFields(lock: Lock): { expectedVersion: number } | { force: true } {
  if ('force' in lock) return { force: true };
  if (!Number.isInteger(lock.expectedVersion) || lock.expectedVersion < 1) {
    throw new RangeError(`expectedVersion must be at least 1, got ${lock.expectedVersion}`);
  }
  return { expectedVersion: lock.expectedVersion };
}

/** The lock as a query string for the calls that have no body (archive, unarchive, delete): "?expectedVersion=3". */
export function lockQuery(lock: Lock): string {
  const fields = lockFields(lock);
  return 'force' in fields ? '?force=true' : `?expectedVersion=${fields.expectedVersion}`;
}

/** The largest page the API serves (more than 100 is 100). */
export const MAX_PAGE_SIZE = 100;

/** A page of a list: the rows, the token of the next page (empty on the last) and how many rows match in all. */
export interface TokenPage<T> {
  items: T[];
  nextPageToken?: string;
  totalSize?: number;
}

/** Reads every page of a list, following the tokens, until the API says there is no next one. */
export async function collectPages<T>(read: (pageToken: string) => Promise<TokenPage<T>>): Promise<T[]> {
  const all: T[] = [];
  let token = '';
  const seen = new Set<string>();
  do {
    const page = await read(token);
    all.push(...page.items);
    token = page.nextPageToken ?? '';
    // A token that comes back again would loop for ever; the API never does it, a broken proxy might.
    if (token && seen.has(token)) throw new Error('The list did not advance: the same page token came back.');
    seen.add(token);
  } while (token);
  return all;
}

/** One numbered page of a list, with what a table needs to draw its pager. */
export interface NumberedPage<T> {
  items: T[];
  page: number;
  pageCount: number;
  total: number;
}

/**
 * Reads page number `requested` (counted from 1) of a list the API only pages by token. The person keeps a page number in the
 * address; a token is opaque and belongs to one request, so it cannot be kept there. The first page tells how many rows
 * match (`totalSize`), so a page past the end is clamped to the last one, and the tokens are followed from the first.
 */
export async function readPageByNumber<T>(
  read: (pageToken: string) => Promise<TokenPage<T>>,
  pageSize: number,
  requested: number,
): Promise<NumberedPage<T>> {
  let current = await read('');
  const total = current.totalSize ?? current.items.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const wanted = Number.isFinite(requested) ? Math.min(Math.max(1, Math.trunc(requested)), pageCount) : 1;
  for (let page = 1; page < wanted; page += 1) {
    if (!current.nextPageToken) break;
    current = await read(current.nextPageToken);
  }
  return { items: current.items, page: wanted, pageCount, total };
}
