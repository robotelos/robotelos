// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { collectPages, lockFields, lockQuery, readPageByNumber } from './api-lock';

describe('lock', () => {
  it('names the version in the body and in the query', () => {
    expect(lockFields({ expectedVersion: 2 })).toEqual({ expectedVersion: 2 });
    expect(lockQuery({ expectedVersion: 2 })).toBe('?expectedVersion=2');
  });

  it('names only force when forced', () => {
    expect(lockFields({ force: true })).toEqual({ force: true });
    expect(lockQuery({ force: true })).toBe('?force=true');
  });

  it('never sends a version the API would refuse', () => {
    expect(() => lockFields({ expectedVersion: 0 })).toThrow(RangeError);
    expect(() => lockQuery({ expectedVersion: Number.NaN })).toThrow(RangeError);
  });
});

describe('collectPages', () => {
  it('follows the tokens until the last page', async () => {
    const tokens: string[] = [];
    const rows = await collectPages<number>(async (token) => {
      tokens.push(token);
      if (token === '') return { items: [1], nextPageToken: 'a' };
      if (token === 'a') return { items: [2], nextPageToken: 'b' };
      return { items: [3] };
    });
    expect(rows).toEqual([1, 2, 3]);
    expect(tokens).toEqual(['', 'a', 'b']);
  });

  it('stops a token that comes back', async () => {
    await expect(collectPages<number>(async () => ({ items: [1], nextPageToken: 'same' }))).rejects.toThrow(/did not advance/);
  });
});

describe('readPageByNumber', () => {
  // Twenty-five rows, ten to a page: the API knows pages only by token, the person asks by number.
  const rows = Array.from({ length: 25 }, (_, i) => i + 1);
  const reads: string[] = [];
  const read = async (token: string) => {
    reads.push(token);
    const start = token === '' ? 0 : Number(token);
    const next = start + 10;
    return { items: rows.slice(start, next), nextPageToken: next < rows.length ? String(next) : '', totalSize: rows.length };
  };

  it('walks the tokens to the page asked for and reports the page count', async () => {
    reads.length = 0;
    const result = await readPageByNumber(read, 10, 2);
    expect(result).toEqual({ items: rows.slice(10, 20), page: 2, pageCount: 3, total: 25 });
    expect(reads).toEqual(['', '10']);
  });

  it('reads one page for the first page', async () => {
    reads.length = 0;
    expect((await readPageByNumber(read, 10, 1)).items).toEqual(rows.slice(0, 10));
    expect(reads).toEqual(['']);
  });

  it('clamps a page past the end to the last page', async () => {
    const result = await readPageByNumber(read, 10, 99);
    expect(result).toMatchObject({ items: rows.slice(20), page: 3, pageCount: 3 });
  });

  it('treats a page below one, or not a number, as the first', async () => {
    expect((await readPageByNumber(read, 10, 0)).page).toBe(1);
    expect((await readPageByNumber(read, 10, Number.NaN)).page).toBe(1);
  });

  it('has one empty page when nothing matches', async () => {
    const empty = await readPageByNumber(async () => ({ items: [], nextPageToken: '', totalSize: 0 }), 10, 5);
    expect(empty).toEqual({ items: [], page: 1, pageCount: 1, total: 0 });
  });
});
