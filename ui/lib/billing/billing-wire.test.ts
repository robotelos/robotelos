// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { formatMoney, isBillingMonth, optionKind, previousMonth, timingFromChoice, toInvoicesView, toPlanPageView } from './billing-wire';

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

describe('toInvoicesView', () => {
  const preview = { id: 'g', number: 'GATHER-1', status: 'gathering', currency: 'EUR', total: '61.5', preview: true, periodFrom: '2026-12-01T00:00:00Z', periodTo: '2027-01-01T00:00:00Z', lines: [{ name: 'Pro', quantity: '1', total: '49' }, { name: 'AI credits', quantity: '250', total: '12.5' }] };
  const paid = { id: 'i1', number: 'INV-1', status: 'paid', currency: 'EUR', total: '49' };

  it('keeps the order of the service and marks the preview, which is not final', () => {
    const v = toInvoicesView({ invoices: [preview, paid] });
    expect(v.map((i) => i.id)).toEqual(['g', 'i1']);
    expect(v[0]).toMatchObject({ preview: true, final: false, total: '61.5', currency: 'EUR' });
    expect(v[1]).toMatchObject({ preview: false, final: true });
    expect(v[0].lines).toEqual([{ name: 'Pro', quantity: '1', total: '49' }, { name: 'AI credits', quantity: '250', total: '12.5' }]);
  });

  it('tells a settled invoice from one that still needs attention', () => {
    const kinds = Object.fromEntries(['paid', 'issued', 'overdue', 'void', 'uncollectible', 'draft.waiting_for_collection', 'gathering', 'strange'].map((status) => [status, toInvoicesView({ invoices: [{ id: status, status }] })[0].tone]));
    expect(kinds).toEqual({ paid: 'ok', issued: 'open', overdue: 'attention', void: 'muted', uncollectible: 'attention', 'draft.waiting_for_collection': 'open', gathering: 'muted', strange: 'open' });
  });

  it('survives an empty answer and missing fields', () => {
    expect(toInvoicesView({})).toEqual([]);
    expect(toInvoicesView({ invoices: [{}] })[0]).toMatchObject({ id: '', number: '', total: '0', lines: [], preview: false });
  });
});

describe('the billing month of the cost file', () => {
  it('is the month before now, in UTC, and rolls over the year', () => {
    expect(previousMonth(new Date('2026-12-07T10:00:00Z'))).toBe('2026-11');
    expect(previousMonth(new Date('2027-01-01T00:00:00Z'))).toBe('2026-12');
    expect(previousMonth(new Date('2026-03-31T23:59:59Z'))).toBe('2026-02');
    // 00:30 on the 1st in a zone ahead of UTC is still the last day of the month in UTC.
    expect(previousMonth(new Date('2026-05-31T22:30:00Z'))).toBe('2026-04');
  });

  it('accepts only YYYY-MM with a real month', () => {
    for (const ok of ['2026-11', '2027-01', '1999-12']) expect(isBillingMonth(ok)).toBe(true);
    for (const bad of ['', '2026', '2026-13', '2026-00', '2026-1', '2026-11-01', '11-2026', ' 2026-11', '2026-11 ']) expect(isBillingMonth(bad)).toBe(false);
  });
});
