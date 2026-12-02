// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { InviteMembersSchema } from './invite-members.schema';

const invite = (email: string, role = 'member') => ({ email, role });

describe('InviteMembersSchema', () => {
  it('accepts one to five invitations', () => {
    for (let n = 1; n <= 5; n++) {
      const invitations = Array.from({ length: n }, (_, i) => invite(`p${i}@example.com`));
      expect(InviteMembersSchema.safeParse({ invitations }).success).toBe(true);
    }
  });

  it('rejects an empty list and more than five entries', () => {
    expect(InviteMembersSchema.safeParse({ invitations: [] }).success).toBe(false);
    const six = Array.from({ length: 6 }, (_, i) => invite(`p${i}@example.com`));
    expect(InviteMembersSchema.safeParse({ invitations: six }).success).toBe(false);
  });

  it('rejects a malformed email and an empty or overlong role', () => {
    expect(InviteMembersSchema.safeParse({ invitations: [invite('nope')] }).success).toBe(false);
    expect(InviteMembersSchema.safeParse({ invitations: [invite('a@example.com', '')] }).success).toBe(false);
    expect(InviteMembersSchema.safeParse({ invitations: [invite('a@example.com', 'x'.repeat(101))] }).success).toBe(false);
  });

  it('rejects duplicate emails regardless of case, reporting on the invitations path', () => {
    const result = InviteMembersSchema.safeParse({
      invitations: [invite('A@Example.com'), invite('a@example.com')],
    });
    expect(result.success).toBe(false);
    if (!result.success) {
      expect(result.error.issues[0]?.message).toBe('Duplicate emails are not allowed');
      expect(result.error.issues[0]?.path).toEqual(['invitations']);
    }
  });
});
