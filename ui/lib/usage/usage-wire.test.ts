// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { formatCredits, formatDate, formatMinutes, toBreakdown, toBudgets, toSplit, toUsageView } from './usage-wire';

describe('toUsageView', () => {
  it('says provisioning before anything else, with no figures to trust', () => {
    const v = toUsageView({ provisioning: true, suspended: true, allowanceCredits: '100' });
    expect(v.state).toBe('provisioning');
    expect(v.percentUsed).toBeNull();
  });

  it('keeps a suspension apart from exhaustion', () => {
    const suspendedWithCreditsLeft = toUsageView({ allowanceCredits: '100', usedCredits: 10, balanceCredits: 90, suspended: true, suspendedReason: 'abuse' });
    expect(suspendedWithCreditsLeft.state).toBe('suspended');
    expect(suspendedWithCreditsLeft.suspendedReason).toBe('abuse');
    const exhausted = toUsageView({ allowanceCredits: '100', usedCredits: 100, balanceCredits: 0 });
    expect(exhausted.state).toBe('exhausted');
  });

  it('is unlimited without an allowance, and shows the usage anyway', () => {
    const v = toUsageView({ unlimited: true, usedCredits: 42 });
    expect(v).toMatchObject({ state: 'unlimited', allowance: null, used: 42, percentUsed: null });
  });

  it('reads the int64 allowance that arrives as a string', () => {
    const v = toUsageView({ allowanceCredits: '2000', usedCredits: 500, balanceCredits: 1500 });
    expect(v).toMatchObject({ state: 'ok', allowance: 2000, percentUsed: 25 });
  });

  it('treats an allowance of zero as an allowance, not as no allowance', () => {
    const v = toUsageView({ allowanceCredits: '0', usedCredits: 0, balanceCredits: 0 });
    expect(v).toMatchObject({ state: 'exhausted', allowance: 0, percentUsed: null });
  });

  it('caps the bar at 100 when the account is over its allowance', () => {
    const v = toUsageView({ allowanceCredits: '100', usedCredits: 130, balanceCredits: 0, overageCredits: 30 });
    expect(v).toMatchObject({ state: 'exhausted', percentUsed: 100, over: 30 });
  });
});

describe('toBreakdown', () => {
  it('merges the testing classes into one row and puts the largest first', () => {
    const rows = toBreakdown(
      [
        { trafficClass: 'test_playground', credits: 30 },
        { trafficClass: 'live', member: 'u1', credits: 60 },
        { trafficClass: 'test_workflow', credits: 10 },
      ],
      100,
    );
    expect(rows).toEqual([
      { group: 'live', member: 'u1', credits: 60, percent: 60 },
      { group: 'testing', member: '', credits: 40, percent: 40 },
    ]);
  });

  it('names a class the page does not know as other, and has no percent without usage', () => {
    expect(toBreakdown([{ trafficClass: 'new_class', credits: 5 }], 0)).toEqual([{ group: 'other', member: '', credits: 5, percent: 0 }]);
    expect(toBreakdown(undefined, 10)).toEqual([]);
  });

  it('comes with the view', () => {
    expect(toUsageView({ usedCredits: 10, breakdown: [{ trafficClass: 'live', credits: 10 }], periodEnd: '2027-01-01T00:00:00Z' }).breakdown).toHaveLength(1);
  });
});

describe('formatDate', () => {
  it('formats a day for the language and says nothing for a date it cannot read', () => {
    expect(formatDate('2027-01-04T00:00:00Z', 'en')).toBe('Jan 4, 2027');
    expect(formatDate('', 'en')).toBe('');
    expect(formatDate('not a date', 'en')).toBe('');
  });
});

describe('formatCredits', () => {
  it('separates thousands for the language and drops fractions', () => {
    expect(formatCredits(1234567.4, 'en')).toBe('1,234,567');
    expect(formatCredits(1234567.4, 'de')).toBe('1.234.567');
  });
});

describe('toBudgets', () => {
  it('reads the int64 credits and version that arrive as strings and orders the most used first', () => {
    const rows = toBudgets([
      { member: 'u1', credits: '100', version: '2', usedCredits: 20 },
      { member: 'u2', credits: '50', version: '1', usedCredits: 45 },
    ]);
    expect(rows.map((r) => r.member)).toEqual(['u2', 'u1']);
    expect(rows[0]).toMatchObject({ credits: 50, version: 1, used: 45, percent: 90, exhausted: false });
  });

  it('marks a member at or over the budget as exhausted and caps the bar at 100', () => {
    const [r] = toBudgets([{ member: 'u1', credits: '10', version: '1', usedCredits: 25, exhausted: true }]);
    expect(r).toMatchObject({ exhausted: true, percent: 100 });
  });

  it('keeps a budget of zero as a budget: exhausted at once, no percent to show', () => {
    const [r] = toBudgets([{ member: 'u1', credits: '0', version: '1', usedCredits: 0, exhausted: true }]);
    expect(r).toMatchObject({ credits: 0, exhausted: true, percent: 100 });
  });

  it('is empty without budgets', () => {
    expect(toBudgets(undefined)).toEqual([]);
    expect(toBudgets([])).toEqual([]);
  });

  it('skips a row without a member', () => {
    expect(toBudgets([{ credits: '5', version: '1' }])).toEqual([]);
  });

  it('comes with the view, with the permission to manage', () => {
    const v = toUsageView({ unlimited: true, canManageBudgets: true, memberBudgets: [{ member: 'u1', credits: '5', version: '1', usedCredits: 1 }] });
    expect(v.canManageBudgets).toBe(true);
    expect(v.budgets).toHaveLength(1);
    expect(toUsageView({ unlimited: true }).canManageBudgets).toBe(false);
  });
});

describe('toSplit', () => {
  it('names each environment or fleet with its share, largest first, and leaves out what used nothing', () => {
    const rows = toSplit(
      [
        { name: 'dev', credits: 5 },
        { name: 'prod', credits: 45 },
        { name: 'stg', credits: 0 },
        { name: '', credits: 50 },
      ],
      100,
    );
    expect(rows.map((r) => [r.name, r.credits, r.percent])).toEqual([
      ['unknown', 50, 50],
      ['prod', 45, 45],
      ['dev', 5, 5],
    ]);
  });

  it('adds up rows of one name and has no share without usage', () => {
    expect(toSplit([{ name: 'prod', credits: 1 }, { name: 'prod', credits: 2 }], 0)).toEqual([{ name: 'prod', credits: 3, percent: 0 }]);
    expect(toSplit(undefined, 10)).toEqual([]);
  });

  it('reports the voice minutes, never negative, and formats them with one decimal', () => {
    expect(toUsageView({ usedCredits: 1, voiceMinutes: 12.5 }).voiceMinutes).toBe(12.5);
    expect(toUsageView({ usedCredits: 1 }).voiceMinutes).toBe(0);
    expect(toUsageView({ usedCredits: 1, voiceMinutes: -3 }).voiceMinutes).toBe(0);
    expect(formatMinutes(12.54, 'en')).toBe('12.5');
    expect(formatMinutes(1234.5, 'de')).toBe('1.234,5');
  });

  it('reaches the view of the report', () => {
    const v = toUsageView({ usedCredits: 10, byEnvironment: [{ name: 'prod', credits: 10 }], byFleet: [{ name: 'prod-eu', credits: 10 }] });
    expect(v.byEnvironment[0]).toMatchObject({ name: 'prod', percent: 100 });
    expect(v.byFleet[0]).toMatchObject({ name: 'prod-eu' });
  });
});
