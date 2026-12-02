// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/**
 * The optimistic lock of a versioned resource. A change names the version it was built on (`expectedVersion`,
 * the `version` the resource had when it was read) or sets `force` to overwrite whatever is stored.
 *
 * The server's rule (`version.expected_or_forced`) is "force, or an expectedVersion of at least 1"; it also
 * accepts both together. This client refuses both on purpose: a caller that passes a version and `force`
 * has not decided what it wants, and `force` would silently turn the check off.
 */
export type VersionLock = { expectedVersion: number; force?: undefined } | { force: true; expectedVersion?: undefined };

export interface VersionLockInput {
  expectedVersion?: number | undefined;
  force?: boolean | undefined;
}

/** Validates the input and returns the lock. Throws a RangeError or TypeError that names the mistake. */
export function versionLock(input: VersionLockInput): VersionLock {
  const hasVersion = input.expectedVersion !== undefined;
  const forced = input.force === true;
  if (hasVersion && forced) throw new TypeError("Pass expectedVersion or force, not both.");
  if (forced) return { force: true };
  if (!hasVersion) throw new TypeError("A change needs expectedVersion or force: true.");
  const version = input.expectedVersion as number;
  if (!Number.isInteger(version) || version < 1) {
    throw new RangeError(`expectedVersion must be an integer of at least 1, got ${String(version)}.`);
  }
  return { expectedVersion: version };
}

/**
 * The fields of a PUT body (UpdateModel and the other updates carry the lock in the body).
 * Spread them next to `spec`: `{ spec, ...lockBody(lock) }`.
 */
export function lockBody(lock: VersionLock): { expectedVersion: number } | { force: true } {
  return lock.force === true ? { force: true } : { expectedVersion: lock.expectedVersion };
}

/**
 * The query of `:archive`, `:unarchive` and DELETE (these carry the lock in the query string, not in a body).
 * Use it as `params: { path, query: lockQuery(lock) }`.
 */
export function lockQuery(lock: VersionLock): { expectedVersion: number } | { force: true } {
  return lockBody(lock);
}
