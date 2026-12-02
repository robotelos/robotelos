// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// What the join page does with the two answers it needs: the invitation behind the token and the signed-in person. Pure, so
// that the rules of the join page (invalid or expired, someone else's invitation, not signed in) are tested without a page.

export type Answer = { ok: true; email: string } | { ok: false; status: number };

export type JoinOutcome =
  | { kind: 'invalid' }
  | { kind: 'error' }
  | { kind: 'sign-in' }
  | { kind: 'mismatch'; email: string }
  | { kind: 'ready'; email: string };

/**
 * The invitation is read without a session, so a person who is not signed in still learns whether it exists. 404 is "not
 * found or expired"; 401 of the person is "sign in first"; the emails are compared without regard to case, as the Control
 * API does when it accepts.
 */
export function joinOutcome(input: { invitation: Answer; user: Answer }): JoinOutcome {
  if (!input.invitation.ok) return input.invitation.status === 404 ? { kind: 'invalid' } : { kind: 'error' };
  if (!input.user.ok) return input.user.status === 401 ? { kind: 'sign-in' } : { kind: 'error' };
  const same = input.user.email.toLowerCase() === input.invitation.email.toLowerCase();
  return same ? { kind: 'ready', email: input.user.email } : { kind: 'mismatch', email: input.user.email };
}
