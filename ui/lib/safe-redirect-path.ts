// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// A path the sign-in may send a person back to is a path of this application and nothing else. Browsers strip tabs and
// line breaks from a URL and read a backslash as a slash, so "/\t/evil.com" and "/\evil.com" both leave the site. The rule
// is therefore a list of what is allowed, not of what is known to be bad: printable ASCII only (no control character, no
// whitespace, anywhere), one leading slash that is not followed by a slash, no colon before the query (no scheme), no
// backslash. The same checks run again on the percent-decoded text, which catches "/%2f/evil.com" and "/%5cevil.com".

const PRINTABLE_ASCII_NO_SPACE = /^[\x21-\x7e]+$/;
const CONTROL_OR_BACKSLASH = /[\x00-\x1f\x7f\\]/;

function startsAtOwnOrigin(path: string): boolean {
  return path.startsWith('/') && !path.startsWith('//');
}

export function isSafeRedirectPath(path: unknown): path is string {
  if (typeof path !== 'string' || !PRINTABLE_ASCII_NO_SPACE.test(path)) return false;
  if (!startsAtOwnOrigin(path) || path.includes('\\')) return false;
  if (path.split(/[?#]/, 1)[0]!.includes(':')) return false;

  let decoded: string;
  try {
    decoded = decodeURIComponent(path);
  } catch {
    return false;
  }
  return startsAtOwnOrigin(decoded) && !CONTROL_OR_BACKSLASH.test(decoded);
}

export function getSafeRedirectPath(path: string | null | undefined, fallback: string): string {
  return isSafeRedirectPath(path) ? path : fallback;
}
