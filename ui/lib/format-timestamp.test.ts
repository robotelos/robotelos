// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from 'vitest';

import { formatUtcDate, formatUtcTime, formatUtcTimestamp } from './format-timestamp';

const zone = process.env.TZ;

afterEach(() => {
  if (zone === undefined) delete process.env.TZ;
  else process.env.TZ = zone;
});

describe('the UTC formatters', () => {
  it('write the date and the time of an instant in UTC', () => {
    expect(formatUtcTimestamp('2026-09-20T14:32:10Z')).toBe('2026-09-20 14:32:10 UTC');
    expect(formatUtcDate('2026-09-20T14:32:10Z')).toBe('2026-09-20');
    expect(formatUtcTime('2026-09-20T14:32:10Z')).toBe('14:32:10 UTC');
  });

  it('pad each part and drop the fraction of a second', () => {
    expect(formatUtcTimestamp('2026-01-02T03:04:05.987Z')).toBe('2026-01-02 03:04:05 UTC');
  });

  it('convert an instant given with an offset, across midnight too', () => {
    expect(formatUtcTimestamp('2026-09-21T01:30:00+02:00')).toBe('2026-09-20 23:30:00 UTC');
    expect(formatUtcDate('2026-09-21T01:30:00+02:00')).toBe('2026-09-20');
  });

  it('take a Date and a number of milliseconds as well as text', () => {
    const instant = Date.UTC(2026, 8, 20, 14, 32, 10);
    expect(formatUtcTimestamp(instant)).toBe('2026-09-20 14:32:10 UTC');
    expect(formatUtcTimestamp(new Date(instant))).toBe('2026-09-20 14:32:10 UTC');
    expect(formatUtcTimestamp(0)).toBe('1970-01-01 00:00:00 UTC');
  });

  it('give the same text in every time zone of the machine, so the server and the browser agree', () => {
    for (const tz of ['America/Los_Angeles', 'Asia/Kolkata', 'Pacific/Kiritimati']) {
      process.env.TZ = tz;
      expect(formatUtcTimestamp('2026-09-20T23:59:59Z')).toBe('2026-09-20 23:59:59 UTC');
      expect(formatUtcDate('2026-09-20T23:59:59Z')).toBe('2026-09-20');
      expect(formatUtcTime('2026-09-20T23:59:59Z')).toBe('23:59:59 UTC');
    }
  });

  it.each([null, undefined, '', 'not a date', Number.NaN, new Date('nope')])('show a dash for %s, which is no instant', (value) => {
    expect(formatUtcTimestamp(value)).toBe('—');
    expect(formatUtcDate(value)).toBe('—');
    expect(formatUtcTime(value)).toBe('—');
  });

  it('show the fallback the caller gives instead of the dash', () => {
    expect(formatUtcTimestamp(null, 'never')).toBe('never');
    expect(formatUtcDate(undefined, '-')).toBe('-');
    expect(formatUtcTime('', 'n/a')).toBe('n/a');
  });
});
