// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// What the Usage service of the Control API sends (usage.proto, as the gateway renders it: camelCase, int64 as a string)
// and the view the usage page takes. Pure functions, no I/O.

export interface ApiUsageReport {
  accountId?: string;
  unlimited?: boolean;
  allowanceCredits?: string | number;
  usedCredits?: number;
  balanceCredits?: number;
  overageCredits?: number;
  suspended?: boolean;
  suspendedReason?: string;
  provisioning?: boolean;
  periodEnd?: string;
  breakdown?: { trafficClass?: string; member?: string; credits?: number }[];
}

/**
 * The state the page tells first. A suspension is a state of its own and is not exhaustion: an account can be suspended with
 * credits left, and exhausted without being suspended.
 */
export type UsageState = 'provisioning' | 'suspended' | 'unlimited' | 'exhausted' | 'ok';

export interface UsageView {
  state: UsageState;
  /** Credits per month, or null when no allowance is set. */
  allowance: number | null;
  used: number;
  left: number;
  over: number;
  /** 0 to 100 of the allowance used, or null without an allowance (or with an allowance of zero). */
  percentUsed: number | null;
  suspendedReason: string;
  /** When the allowance renews, as an ISO date, or empty when the metering service did not say. */
  periodEnd: string;
  breakdown: UsageBreakdownView[];
}

/** The groups the page names. The three testing classes are one word to a reader (the prototype did the same). */
export type TrafficGroup = 'live' | 'authoring' | 'control_plane' | 'evaluation' | 'testing' | 'other';

export interface UsageBreakdownView {
  group: TrafficGroup;
  /** The member's id, or empty when the call was not made on behalf of a member. */
  member: string;
  credits: number;
  /** 0 to 100 of the credits used this period. */
  percent: number;
}

const GROUPS: Record<string, TrafficGroup> = {
  live: 'live',
  authoring: 'authoring',
  control_plane: 'control_plane',
  evaluation: 'evaluation',
  test_playground: 'testing',
  test_automation: 'testing',
  test_workflow: 'testing',
};

/** Rows of the same group and member are one row; the largest comes first. */
export function toBreakdown(rows: ApiUsageReport['breakdown'], used: number): UsageBreakdownView[] {
  const merged = new Map<string, UsageBreakdownView>();
  for (const r of rows ?? []) {
    const group = GROUPS[r.trafficClass ?? ''] ?? 'other';
    const member = r.member ?? '';
    const key = `${group}\u0000${member}`;
    const credits = r.credits ?? 0;
    const row = merged.get(key) ?? { group, member, credits: 0, percent: 0 };
    row.credits += credits;
    merged.set(key, row);
  }
  return [...merged.values()]
    .map((r) => ({ ...r, percent: used > 0 ? Math.min(100, Math.round((r.credits / used) * 100)) : 0 }))
    .sort((a, b) => b.credits - a.credits);
}

function whole(value: string | number | undefined): number {
  const n = typeof value === 'string' ? Number(value) : (value ?? 0);
  return Number.isFinite(n) ? n : 0;
}

export function toUsageView(report: ApiUsageReport): UsageView {
  const used = report.usedCredits ?? 0;
  const left = report.balanceCredits ?? 0;
  const over = report.overageCredits ?? 0;
  const unlimited = report.unlimited ?? false;
  const allowance = unlimited ? null : whole(report.allowanceCredits);
  const base = {
    allowance,
    used,
    left,
    over,
    suspendedReason: report.suspendedReason ?? '',
    periodEnd: report.periodEnd ?? '',
    breakdown: toBreakdown(report.breakdown, used),
  };
  const percentUsed = allowance !== null && allowance > 0 ? Math.min(100, Math.round((used / allowance) * 100)) : null;
  if (report.provisioning) return { ...base, state: 'provisioning', percentUsed: null };
  if (report.suspended) return { ...base, state: 'suspended', percentUsed };
  if (unlimited) return { ...base, state: 'unlimited', percentUsed: null };
  if (left <= 0 || over > 0) return { ...base, state: 'exhausted', percentUsed };
  return { ...base, state: 'ok', percentUsed };
}

/** The day an allowance renews, in the language of the page; empty when there is none or it cannot be read. */
export function formatDate(iso: string, language: string): string {
  const d = new Date(iso);
  if (!iso || Number.isNaN(d.getTime())) return '';
  return new Intl.DateTimeFormat(language, { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }).format(d);
}

/** Credits for display: whole numbers with the thousands separated for the language. */
export function formatCredits(value: number, language: string): string {
  return new Intl.NumberFormat(language, { maximumFractionDigits: 0 }).format(Math.round(value));
}
