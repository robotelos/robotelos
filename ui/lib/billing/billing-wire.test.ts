// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { formatMoney, optionKind, timingFromChoice, toPlanPageView } from './billing-wire';

const free = { key: 'free', name: 'Free', currency: 'EUR', version: 1, status: 'active', baseFee: '0', includedCredits: '1000' };
const team = { key: 'team', name: 'Team', currency: 'EUR', version: 2, status: 'active', baseFee: '49.90', includedCredits: '100000', creditPrice: '0.0002' };

describe('toPlanPageView', () => {
  it('has no subscription and offers every plan to subscribe to', () => {
    const v = toPlanPageView({ accountId: 'a', canManage: true, options: [{ plan: free, selectable: true, feeDelta: '0', creditsDelta: '1000' }, { plan: team, selectable: true, feeDelta: '49.9', creditsDelta: '100000' }] });
    expect(v.state).toBe('none');
    expect(v.canManage).toBe(true);
    expect(v.options.map((o) => o.kind)).toEqual(['subscribe', 'subscribe']);
    expect(v.options[1]).toMatchObject({ key: 'team', version: 2, baseFee: '49.90', includedCredits: 100000, creditPrice: '0.0002' });
  });

  it('marks the current plan and tells an upgrade from a downgrade by the fee', () => {
    const v = toPlanPageView({
      accountId: 'a', canManage: true, subscription: { id: 's1', planKey: 'free', planVersion: 1, status: 'active' }, currentPlan: free,
      options: [{ plan: free, current: true, feeDelta: '0', creditsDelta: '0' }, { plan: team, selectable: true, feeDelta: '49.9', creditsDelta: '99000' }],
    });
    expect(v.state).toBe('subscribed');
    expect(v.subscription).toMatchObject({ id: 's1', planName: 'Free' });
    expect(v.options.map((o) => o.kind)).toEqual(['current', 'upgrade']);
    expect(v.options[1].feeDelta).toEqual({ direction: 'up', amount: '49.9' });
  });

  it('calls a cheaper plan a downgrade and a same-fee plan a switch, and strips the minus sign', () => {
    const v = toPlanPageView({
      accountId: 'a', subscription: { id: 's1', planKey: 'team', planVersion: 2, status: 'active' }, currentPlan: team,
      options: [{ plan: free, selectable: true, feeDelta: '-49.9', creditsDelta: '-99000' }, { plan: { ...team, key: 'twin', version: 1 }, selectable: true, feeDelta: '0', creditsDelta: '0' }],
    });
    expect(v.options.map((o) => o.kind)).toEqual(['downgrade', 'switch']);
    expect(v.options[0].feeDelta).toEqual({ direction: 'down', amount: '49.9' });
    expect(v.options[0].creditsDelta).toBe(-99000);
  });

  it('keeps the reason of a plan that cannot be chosen, and does not offer it', () => {
    const v = toPlanPageView({ accountId: 'a', subscription: { id: 's1', planKey: 'free', planVersion: 1, status: 'active' }, currentPlan: free, options: [{ plan: { ...team, currency: 'USD' }, selectable: false, reason: 'billed in USD', feeDelta: '49.9' }] });
    expect(v.options[0]).toMatchObject({ kind: 'unavailable', reason: 'billed in USD', selectable: false });
  });

  it('shows a scheduled change and then offers nothing', () => {
    const v = toPlanPageView({
      accountId: 'a', subscription: { id: 's1', planKey: 'free', planVersion: 1, status: 'active', activeTo: '2027-01-05T00:00:00Z' }, currentPlan: free,
      pending: { id: 's2', planKey: 'team', planVersion: 2, status: 'scheduled', activeFrom: '2027-01-05T00:00:00Z' },
      options: [{ plan: team, selectable: false, reason: 'a change is already scheduled', feeDelta: '49.9' }],
    });
    expect(v.state).toBe('pending');
    expect(v.pending).toMatchObject({ planKey: 'team', planName: 'Team', startsAt: '2027-01-05T00:00:00Z' });
    expect(v.options.every((o) => !o.selectable)).toBe(true);
  });

  it('never allows a change to a reader and survives an empty answer', () => {
    expect(toPlanPageView({ accountId: 'a' })).toMatchObject({ state: 'none', canManage: false, options: [] });
    expect(toPlanPageView({ accountId: 'a', canManage: false, options: [{ plan: team, selectable: true }] }).options[0].selectable).toBe(true);
  });

  it('reads an int64 given as a string or a number, and an absent price as empty', () => {
    const v = toPlanPageView({ accountId: 'a', options: [{ plan: { key: 'x', name: 'X', currency: 'EUR', version: 1, includedCredits: 5 as unknown as string }, creditsDelta: 5 as unknown as string }] });
    expect(v.options[0]).toMatchObject({ includedCredits: 5, creditsDelta: 5, creditPrice: '', baseFee: '0' });
  });
});

describe('optionKind', () => {
  it('is unavailable when it cannot be selected, whatever the fee', () => {
    expect(optionKind({ hasSubscription: true, current: false, selectable: false, feeDelta: '5' })).toBe('unavailable');
  });
  it('treats an unparsable delta as a switch', () => {
    expect(optionKind({ hasSubscription: true, current: false, selectable: true, feeDelta: 'x' })).toBe('switch');
  });
});

describe('formatMoney', () => {
  it('formats in the plan currency and the reader locale', () => {
    expect(formatMoney('49.9', 'EUR', 'en')).toBe('€49.90');
    expect(formatMoney('49.9', 'EUR', 'de')).toBe('49,90\u00a0€');
  });
  it('keeps the precision of a price per credit', () => {
    expect(formatMoney('0.0002', 'EUR', 'en')).toBe('€0.0002');
  });
  it('falls back to the plain number for a currency the runtime does not know', () => {
    expect(formatMoney('12', 'ZZZ', 'en')).toContain('12');
  });
  it('shows an empty or zero fee as zero', () => {
    expect(formatMoney('', 'EUR', 'en')).toBe('€0.00');
  });
});

describe('timingFromChoice', () => {
  it('maps the two choices to the API values and refuses the rest', () => {
    expect(timingFromChoice('now')).toBe('CHANGE_TIMING_NOW');
    expect(timingFromChoice('period_end')).toBe('CHANGE_TIMING_PERIOD_END');
    expect(() => timingFromChoice('later' as never)).toThrow();
  });
});
