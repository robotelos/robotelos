// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// What the Billing service of the Control API sends (billing.proto, as the gateway renders it: camelCase, int64 as a string) and the
// view the plan page takes. Pure functions, no I/O.

export interface ApiPlan {
  key?: string;
  name?: string;
  description?: string;
  currency?: string;
  version?: number;
  status?: string;
  baseFee?: string;
  includedCredits?: string | number;
  creditPrice?: string;
}

export interface ApiSubscription {
  id?: string;
  planKey?: string;
  planVersion?: number;
  status?: string;
  activeFrom?: string;
  activeTo?: string;
}

export interface ApiPlanOption {
  plan?: ApiPlan;
  current?: boolean;
  selectable?: boolean;
  reason?: string;
  feeDelta?: string;
  creditsDelta?: string | number;
}

export interface ApiPlanPage {
  accountId?: string;
  subscription?: ApiSubscription;
  currentPlan?: ApiPlan;
  pending?: ApiSubscription;
  options?: ApiPlanOption[];
  canManage?: boolean;
}

/** none: no plan. subscribed: on a plan. pending: on a plan, with a change waiting for the end of the period. */
export type PlanState = 'none' | 'subscribed' | 'pending';

/** What choosing the plan does: subscribe (no plan yet), move to a dearer or a cheaper plan, move at the same fee, or nothing. */
export type OptionKind = 'subscribe' | 'upgrade' | 'downgrade' | 'switch' | 'current' | 'unavailable';

export interface PlanOptionView {
  key: string;
  version: number;
  name: string;
  description: string;
  currency: string;
  baseFee: string;
  includedCredits: number;
  creditPrice: string;
  current: boolean;
  selectable: boolean;
  reason: string;
  kind: OptionKind;
  /** The monthly fee against the current plan, without sign; direction says which way. */
  feeDelta: { direction: 'up' | 'down' | 'same'; amount: string };
  creditsDelta: number;
}

export interface PlanPageView {
  state: PlanState;
  canManage: boolean;
  subscription: { id: string; planKey: string; planVersion: number; planName: string; endsAt: string } | null;
  currentPlan: PlanOptionView | null;
  pending: { planKey: string; planName: string; startsAt: string } | null;
  options: PlanOptionView[];
}

const int = (v: string | number | undefined): number => {
  const n = Number(v ?? 0);
  return Number.isFinite(n) ? n : 0;
};

export function optionKind(o: { hasSubscription: boolean; current: boolean; selectable: boolean; feeDelta: string }): OptionKind {
  if (o.current) return 'current';
  if (!o.selectable) return 'unavailable';
  if (!o.hasSubscription) return 'subscribe';
  const fee = Number(o.feeDelta);
  if (!Number.isFinite(fee) || fee === 0) return 'switch';
  return fee > 0 ? 'upgrade' : 'downgrade';
}

function planView(p: ApiPlan | undefined): PlanOptionView | null {
  if (!p) return null;
  return {
    key: p.key ?? '', version: p.version ?? 0, name: p.name ?? p.key ?? '', description: p.description ?? '', currency: p.currency ?? '',
    baseFee: p.baseFee || '0', includedCredits: int(p.includedCredits), creditPrice: p.creditPrice ?? '', current: false, selectable: false,
    reason: '', kind: 'unavailable', feeDelta: { direction: 'same', amount: '0' }, creditsDelta: 0,
  };
}

export function toPlanPageView(p: ApiPlanPage): PlanPageView {
  const hasSubscription = !!p.subscription;
  const options: PlanOptionView[] = [];
  for (const o of p.options ?? []) {
    const base = planView(o.plan);
    if (!base) continue;
    const delta = o.feeDelta ?? '0';
    const n = Number(delta);
    const current = !!o.current;
    const selectable = !!o.selectable && !current;
    options.push({
      ...base, current, selectable, reason: o.reason ?? '',
      kind: optionKind({ hasSubscription, current, selectable, feeDelta: delta }),
      feeDelta: { direction: !Number.isFinite(n) || n === 0 ? 'same' : n > 0 ? 'up' : 'down', amount: delta.replace(/^-/, '') || '0' },
      creditsDelta: int(o.creditsDelta),
    });
  }
  const name = (key?: string) => options.find((o) => o.key === key)?.name ?? planView(p.currentPlan)?.name ?? key ?? '';
  const sub = p.subscription;
  const pend = p.pending;
  return {
    state: pend ? 'pending' : hasSubscription ? 'subscribed' : 'none',
    canManage: !!p.canManage,
    subscription: sub ? { id: sub.id ?? '', planKey: sub.planKey ?? '', planVersion: sub.planVersion ?? 0, planName: planView(p.currentPlan)?.name ?? sub.planKey ?? '', endsAt: sub.activeTo ?? '' } : null,
    currentPlan: planView(p.currentPlan),
    pending: pend ? { planKey: pend.planKey ?? '', planName: name(pend.planKey), startsAt: pend.activeFrom ?? '' } : null,
    options,
  };
}

/** The price in the plan's currency and the reader's locale. A price per credit keeps its precision; a fee shows cents. */
export function formatMoney(amount: string, currency: string, locale: string): string {
  const value = Number(amount || 0);
  const digits = (amount.split('.')[1] ?? '').replace(/0+$/, '').length;
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency, minimumFractionDigits: Math.max(2, digits), maximumFractionDigits: Math.max(2, digits) }).format(value);
  } catch {
    return `${value} ${currency}`;
  }
}

export type TimingChoice = 'now' | 'period_end';

/** The enum name the Control API takes for a choice on the page. */
export function timingFromChoice(choice: TimingChoice): 'CHANGE_TIMING_NOW' | 'CHANGE_TIMING_PERIOD_END' {
  if (choice === 'now') return 'CHANGE_TIMING_NOW';
  if (choice === 'period_end') return 'CHANGE_TIMING_PERIOD_END';
  throw new Error(`unknown timing ${String(choice)}`);
}

export interface ApiInvoiceLine {
  name?: string;
  quantity?: string;
  total?: string;
}

export interface ApiInvoice {
  id?: string;
  number?: string;
  status?: string;
  currency?: string;
  periodFrom?: string;
  periodTo?: string;
  total?: string;
  preview?: boolean;
  lines?: ApiInvoiceLine[];
}

export interface ApiInvoiceList {
  invoices?: ApiInvoice[];
}

/** ok: settled. open: issued or in progress. attention: late or not collectable. muted: void or still collecting. */
export type InvoiceTone = 'ok' | 'open' | 'attention' | 'muted';

export interface InvoiceView {
  id: string;
  number: string;
  status: string;
  tone: InvoiceTone;
  currency: string;
  total: string;
  periodFrom: string;
  periodTo: string;
  /** True for the bill preview: its figures follow the usage and are not final. */
  preview: boolean;
  final: boolean;
  lines: { name: string; quantity: string; total: string }[];
}

function toneOf(status: string): InvoiceTone {
  if (status === 'paid') return 'ok';
  if (status === 'overdue' || status === 'uncollectible') return 'attention';
  if (status === 'void' || status === 'gathering') return 'muted';
  return 'open';
}

/** The invoices as the page lists them: the order of the service (preview first, then newest first). */
export function toInvoicesView(list: ApiInvoiceList): InvoiceView[] {
  return (list.invoices ?? []).map((i) => ({
    id: i.id ?? '',
    number: i.number ?? '',
    status: i.status ?? '',
    tone: toneOf(i.status ?? ''),
    currency: i.currency ?? '',
    total: i.total || '0',
    periodFrom: i.periodFrom ?? '',
    periodTo: i.periodTo ?? '',
    preview: !!i.preview,
    final: !i.preview,
    lines: (i.lines ?? []).map((l) => ({ name: l.name ?? '', quantity: l.quantity ?? '', total: l.total || '0' })),
  }));
}

/** The billing month before `now`, written YYYY-MM in UTC: the last month that has a final invoice. */
export function previousMonth(now: Date): string {
  const d = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 1));
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`;
}

/** Whether `value` is a billing month the service accepts: YYYY-MM with a month from 01 to 12. */
export function isBillingMonth(value: string): boolean {
  return /^[0-9]{4}-(0[1-9]|1[0-2])$/.test(value);
}

/** The cost file of one billing month. */
export interface ApiFocusExport {
  filename?: string;
  content?: string;
  rows?: number;
}
