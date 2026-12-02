// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/**
 * The slug of a team name: lowercase letters and digits, joined by hyphens. The form leaves the slug optional for
 * names in Latin letters; the Control API wants one, so the action derives it.
 * A name with no Latin letters gives an empty slug, and the person must write one.
 */
export function slugOf(name: string): string {
  return name
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 50)
    .replace(/-+$/g, '');
}
