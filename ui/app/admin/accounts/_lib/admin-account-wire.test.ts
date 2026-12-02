// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { toAdminAccountRow, toAdminMemberRow } from './admin-account-wire';

describe('admin account wire', () => {
  it('reads a team account', () => {
    expect(
      toAdminAccountRow({
        id: 'a1',
        name: 'Team',
        slug: 'team',
        primaryOwnerUserId: 'u1',
        ownerEmail: 'owner@example.test',
        createdAt: '2026-11-24T10:00:00Z',
        members: 3,
      }),
    ).toEqual({
      id: 'a1',
      name: 'Team',
      slug: 'team',
      email: 'owner@example.test',
      is_personal_account: false,
      primary_owner_user_id: 'u1',
      members: 3,
      created_at: '2026-11-24T10:00:00Z',
    });
  });

  it('reads a personal account whose slug and count the API left out', () => {
    const row = toAdminAccountRow({ id: 'a2', name: 'Pat', isPersonalAccount: true, primaryOwnerUserId: 'u2', ownerEmail: 'pat@example.test' });
    expect(row).toMatchObject({ slug: null, is_personal_account: true, members: 0, created_at: '' });
  });

  it('names a member by the display name, or by the email without one', () => {
    expect(toAdminMemberRow({ userId: 'u1', email: 'a@example.test', displayName: 'Ann', role: 'owner', isPrimaryOwner: true })).toMatchObject({ name: 'Ann', is_primary_owner: true });
    expect(toAdminMemberRow({ userId: 'u2', email: 'b@example.test', role: 'developer' })).toMatchObject({ name: 'b@example.test', is_primary_owner: false });
  });
});
