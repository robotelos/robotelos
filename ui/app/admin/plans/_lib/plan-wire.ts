// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The plan catalog as the PlanAdmin service states it (int64 fields arrive as strings), and what an administrator may do with a version.

export interface ApiPlan {
  key?: string;
  name?: string;
  description?: string;
  currency?: string;
  version?: number;
  status?: string;
  baseFee?: string;
  includedCredits?: string;
  creditPrice?: string;
  updateTime?: string;
}

export interface PlanRow {
  key: string;
  name: string;
  description: string;
  currency: string;
  version: number;
  status: string;
  baseFee: string;
  includedCredits: number;
  creditPrice: string;
  updateTime: string;
}

export interface PlanGroup {
  key: string;
  /** Newest first. */
  versions: PlanRow[];
  latest: PlanRow;
}

export function toPlanRow(p: ApiPlan): PlanRow {
  return {
    key: p.key ?? '',
    name: p.name ?? '',
    description: p.description ?? '',
    currency: p.currency ?? '',
    version: p.version ?? 0,
    status: p.status ?? 'draft',
    baseFee: p.baseFee ?? '',
    includedCredits: Number(p.includedCredits ?? 0),
    creditPrice: p.creditPrice ?? '',
    updateTime: p.updateTime ?? '',
  };
}

export function groupPlans(rows: PlanRow[]): PlanGroup[] {
  const byKey = new Map<string, PlanRow[]>();
  for (const r of rows) byKey.set(r.key, [...(byKey.get(r.key) ?? []), r]);
  return [...byKey.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, versions]) => {
      const sorted = [...versions].sort((a, b) => b.version - a.version);
      return { key, versions: sorted, latest: sorted[0] };
    });
}

export const canEdit = (p: PlanRow) => p.status === 'draft';
export const canPublish = (p: PlanRow) => p.status === 'draft';
export const canArchive = (p: PlanRow) => p.status === 'active' || p.status === 'scheduled';
/** A new version copies the latest one, and the service refuses it while a draft is open. */
export const canNewVersion = (g: PlanGroup) => g.latest.status !== 'draft';

/** A price with its currency; a small price such as the one of a credit keeps its digits. "—" when there is none. */
export function formatFee(amount: string, currency: string, locale: string): string {
  if (amount === '' || Number(amount) === 0) return '—';
  const digits = amount.includes('.') ? amount.split('.')[1].length : 0;
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency, minimumFractionDigits: Math.max(2, digits), maximumFractionDigits: Math.max(2, digits) }).format(Number(amount));
  } catch {
    return `${amount} ${currency}`;
  }
}

export interface PlanForm {
  key: string;
  name: string;
  description: string;
  currency: string;
  baseFee: string;
  includedCredits: string;
  creditPrice: string;
}

const KEY = /^[a-z0-9][a-z0-9_-]{0,62}$/;
const CURRENCY = /^[A-Z]{3}$/;
const DECIMAL = /^\d{1,12}(\.\d{1,10})?$/;

/** The same rules as the service, so that the form says what is wrong before a call. Returns a message per field. */
export function validatePlanForm(f: PlanForm): Partial<Record<keyof PlanForm, string>> {
  const errors: Partial<Record<keyof PlanForm, string>> = {};
  if (!KEY.test(f.key)) errors.key = 'Lower case letters, digits, - and _, up to 63 characters.';
  if (f.name.trim() === '') errors.name = 'A name is required.';
  if (!CURRENCY.test(f.currency)) errors.currency = 'An ISO 4217 code in capitals, such as EUR.';
  if (f.baseFee !== '' && !DECIMAL.test(f.baseFee)) errors.baseFee = 'A decimal number of zero or more, such as 49 or 49.90.';
  if (!/^\d+$/.test(f.includedCredits.trim()) || !Number.isSafeInteger(Number(f.includedCredits))) errors.includedCredits = 'Whole credits per month, zero or more.';
  if (f.creditPrice !== '' && !DECIMAL.test(f.creditPrice)) errors.creditPrice = 'A decimal number of zero or more, such as 0.0002.';
  return errors;
}
