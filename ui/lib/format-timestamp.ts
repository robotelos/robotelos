// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Text for an instant, always in UTC, so the server and the browser agree.

export type Instant = string | number | Date | null | undefined;

const NO_INSTANT = '—';

const pad = (n: number): string => String(n).padStart(2, '0');

function toDate(value: Instant): Date | null {
  if (value === null || value === undefined || value === '') return null;
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

function datePart(d: Date): string {
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}

function timePart(d: Date): string {
  return `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}:${pad(d.getUTCSeconds())}`;
}

function render(value: Instant, fallback: string, make: (d: Date) => string): string {
  const date = toDate(value);
  return date ? make(date) : fallback;
}

export function formatUtcTimestamp(value: Instant, fallback: string = NO_INSTANT): string {
  return render(value, fallback, (d) => `${datePart(d)} ${timePart(d)} UTC`);
}

export function formatUtcDate(value: Instant, fallback: string = NO_INSTANT): string {
  return render(value, fallback, datePart);
}

export function formatUtcTime(value: Instant, fallback: string = NO_INSTANT): string {
  return render(value, fallback, (d) => `${timePart(d)} UTC`);
}
