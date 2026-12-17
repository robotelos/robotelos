// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { canArchive, canEdit, canNewVersion, canPublish, formatFee, groupPlans, toPlanRow, validatePlanForm } from './plan-wire';

const api = (over: Record<string, unknown> = {}) => ({ key: 'pro', name: 'Pro', currency: 'EUR', version: 1, status: 'draft', baseFee: '49', includedCredits: '100000', creditPrice: '0.0002', ...over });

describe('toPlanRow', () => {
  it('reads the int64 string and keeps empty prices empty', () => {
    expect(toPlanRow(api({ creditPrice: undefined, baseFee: undefined }))).toMatchObject({ includedCredits: 100000, baseFee: '', creditPrice: '' });
  });
  it('treats a missing version and status as a draft of version 0 rather than crashing', () => {
    expect(toPlanRow({ key: 'x' })).toMatchObject({ version: 0, status: 'draft', includedCredits: 0 });
  });
});

describe('groupPlans', () => {
  it('puts the versions of a plan together, newest first, and plans in key order', () => {
    const groups = groupPlans([api({ key: 'pro', version: 1 }), api({ key: 'basic', version: 1 }), api({ key: 'pro', version: 2 })].map(toPlanRow));
    expect(groups.map((g) => g.key)).toEqual(['basic', 'pro']);
    expect(groups[1].versions.map((v) => v.version)).toEqual([2, 1]);
    expect(groups[1].latest.version).toBe(2);
  });
  it('is empty for no plans', () => {
    expect(groupPlans([])).toEqual([]);
  });
});

describe('what an administrator may do with a version', () => {
  const row = (status: string) => toPlanRow(api({ status }));
  it('edits only a draft', () => {
    expect(canEdit(row('draft'))).toBe(true);
    for (const s of ['active', 'scheduled', 'archived']) expect(canEdit(row(s))).toBe(false);
  });
  it('publishes only a draft', () => {
    expect(canPublish(row('draft'))).toBe(true);
    expect(canPublish(row('active'))).toBe(false);
  });
  it('archives an active or scheduled version', () => {
    expect(canArchive(row('active'))).toBe(true);
    expect(canArchive(row('scheduled'))).toBe(true);
    expect(canArchive(row('draft'))).toBe(false);
    expect(canArchive(row('archived'))).toBe(false);
  });
  it('starts a new version from the latest one, and not while a draft is open', () => {
    const [group] = groupPlans([toPlanRow(api({ version: 1, status: 'active' }))]);
    expect(canNewVersion(group)).toBe(true);
    const [open] = groupPlans([toPlanRow(api({ version: 1, status: 'active' })), toPlanRow(api({ version: 2, status: 'draft' }))]);
    expect(canNewVersion(open)).toBe(false);
  });
});

describe('formatFee', () => {
  it('shows a price with its currency and says so when there is none', () => {
    expect(formatFee('49', 'EUR', 'en')).toContain('49');
    expect(formatFee('49', 'EUR', 'en')).toContain('€');
    expect(formatFee('', 'EUR', 'en')).toBe('—');
    expect(formatFee('0', 'EUR', 'en')).toBe('—');
  });
  it('keeps the small price of a credit, which a currency format would round away', () => {
    expect(formatFee('0.0002', 'EUR', 'en')).toContain('0.0002');
  });
});

describe('validatePlanForm', () => {
  const ok = { key: 'pro', name: 'Pro', description: '', currency: 'EUR', baseFee: '49', includedCredits: '1000', creditPrice: '' };
  it('accepts a valid plan and a plan with no fee and no credits', () => {
    expect(validatePlanForm(ok)).toEqual({});
    expect(validatePlanForm({ ...ok, baseFee: '', includedCredits: '0' })).toEqual({});
  });
  it.each([
    ['key', { key: 'Pro Plan' }],
    ['key', { key: '' }],
    ['name', { name: ' ' }],
    ['currency', { currency: '' }],
    ['currency', { currency: 'eur' }],
    ['currency', { currency: 'EURO' }],
    ['baseFee', { baseFee: 'ten' }],
    ['baseFee', { baseFee: '-1' }],
    ['includedCredits', { includedCredits: '-1' }],
    ['includedCredits', { includedCredits: '1.5' }],
    ['includedCredits', { includedCredits: '' }],
    ['creditPrice', { creditPrice: '1,5' }],
  ])('refuses a bad %s', (field, change) => {
    expect(validatePlanForm({ ...ok, ...change })).toHaveProperty(field);
  });
});
