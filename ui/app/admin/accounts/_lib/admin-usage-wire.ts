// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The allowance of an account as the UsageAdmin service states it (int64 fields arrive as strings).
export interface ApiUsageAllowance {
  accountId?: string;
  credits?: string;
  version?: string;
  suspended?: boolean;
  suspendedReason?: string;
  /** Whether the meter holds the credits saved last (UsageAllowanceMeterState). */
  meterState?: string;
}

/** Whether the meter holds the saved credits. A state this page does not know is unknown, never applied. */
export type AllowanceMeterState = 'applied' | 'waiting' | 'refused' | 'unknown';

const METER_STATES: Record<string, AllowanceMeterState> = {
  USAGE_ALLOWANCE_METER_STATE_APPLIED: 'applied',
  USAGE_ALLOWANCE_METER_STATE_WAITING_FOR_METER: 'waiting',
  USAGE_ALLOWANCE_METER_STATE_REFUSED_BY_PLAN: 'refused',
};

export interface AdminAllowance {
  credits: number;
  /** The version this was read at; the next change names it, and the API refuses a change on a moved one. */
  version: number;
  suspended: boolean;
  suspendedReason: string;
  meterState: AllowanceMeterState;
}

export function toAdminAllowance(a: ApiUsageAllowance): AdminAllowance {
  return {
    credits: Number(a.credits ?? 0),
    version: Number(a.version ?? 0),
    suspended: a.suspended ?? false,
    suspendedReason: a.suspendedReason ?? '',
    meterState: METER_STATES[a.meterState ?? ''] ?? 'unknown',
  };
}

/** Whole credits per month, zero included; anything else is not an allowance. */
export function parseCredits(text: string): number | null {
  const t = text.trim();
  if (!/^\d+$/.test(t)) return null;
  const n = Number(t);
  return Number.isSafeInteger(n) ? n : null;
}

/** The short label of a saved allowance the meter does not hold, or whose state the server did not name; null when the meter holds it. */
export function meterStateLabel(state: AllowanceMeterState): string | null {
  switch (state) {
    case 'waiting':
      return 'Waiting for the meter';
    case 'refused':
      return 'Refused: the plan manages this allowance';
    case 'unknown':
      // An older or newer server that names no state: do not let the allowance look applied.
      return 'Meter state unknown';
    default:
      return null;
  }
}
