// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The allowance of an account as the UsageAdmin service states it (int64 fields arrive as strings).
export interface ApiUsageAllowance {
  accountId?: string;
  credits?: string;
  version?: string;
  suspended?: boolean;
  suspendedReason?: string;
}

export interface AdminAllowance {
  credits: number;
  /** The version this was read at; the next change names it, and the API refuses a change on a moved one. */
  version: number;
  suspended: boolean;
  suspendedReason: string;
}

export function toAdminAllowance(a: ApiUsageAllowance): AdminAllowance {
  return {
    credits: Number(a.credits ?? 0),
    version: Number(a.version ?? 0),
    suspended: a.suspended ?? false,
    suspendedReason: a.suspendedReason ?? '',
  };
}

/** Whole credits per month, zero included; anything else is not an allowance. */
export function parseCredits(text: string): number | null {
  const t = text.trim();
  if (!/^\d+$/.test(t)) return null;
  const n = Number(t);
  return Number.isSafeInteger(n) ? n : null;
}
