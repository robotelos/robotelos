// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { meterStateLabel, parseCredits, toAdminAllowance } from './admin-usage-wire';

describe('toAdminAllowance', () => {
  it('reads the int64 strings of the API as numbers and keeps the version for the next call', () => {
    expect(toAdminAllowance({ accountId: 'a1', credits: '120000', version: '3', suspended: false })).toEqual({
      credits: 120000,
      version: 3,
      suspended: false,
      suspendedReason: '',
      meterState: 'unknown',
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

describe('meter state', () => {
  it('reads the state of the API and names a state it does not know unknown, never applied', () => {
    expect(toAdminAllowance({ credits: '1', version: '1', meterState: 'USAGE_ALLOWANCE_METER_STATE_APPLIED' }).meterState).toBe('applied');
    expect(toAdminAllowance({ credits: '1', version: '1', meterState: 'USAGE_ALLOWANCE_METER_STATE_WAITING_FOR_METER' }).meterState).toBe('waiting');
    expect(toAdminAllowance({ credits: '1', version: '1', meterState: 'USAGE_ALLOWANCE_METER_STATE_REFUSED_BY_PLAN' }).meterState).toBe('refused');
    expect(toAdminAllowance({ credits: '1', version: '1' }).meterState).toBe('unknown');
    expect(toAdminAllowance({ credits: '1', version: '1', meterState: 'SOMETHING_NEW' }).meterState).toBe('unknown');
  });

  it('labels a saved allowance the meter does not hold or whose state is unknown, and says nothing when it holds it', () => {
    expect(meterStateLabel('applied')).toBeNull();
    expect(meterStateLabel('unknown')).toBe('Meter state unknown');
    expect(meterStateLabel('waiting')).toBe('Waiting for the meter');
    expect(meterStateLabel('refused')).toBe('Refused: the plan manages this allowance');
  });
});
