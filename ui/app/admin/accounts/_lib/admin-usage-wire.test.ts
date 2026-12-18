// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { parseCredits, toAdminAllowance } from './admin-usage-wire';

describe('toAdminAllowance', () => {
  it('reads the int64 strings of the API as numbers and keeps the version for the next call', () => {
    expect(toAdminAllowance({ accountId: 'a1', credits: '120000', version: '3', suspended: false })).toEqual({
      credits: 120000,
      version: 3,
      suspended: false,
      suspendedReason: '',
    });
  });

  it('shows a suspension with its reason', () => {
    expect(toAdminAllowance({ credits: '0', version: '1', suspended: true, suspendedReason: 'unpaid' })).toMatchObject({ credits: 0, suspended: true, suspendedReason: 'unpaid' });
  });
});

describe('parseCredits', () => {
  it('accepts zero, because zero credits is an allowance of zero and not the absence of one', () => {
    expect(parseCredits('0')).toBe(0);
    expect(parseCredits(' 2500 ')).toBe(2500);
  });

  it.each(['', 'abc', '-1', '1.5', '1e3'])('refuses %j', (text) => {
    expect(parseCredits(text)).toBeNull();
  });
});
