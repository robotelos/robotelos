// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { AccountsApiError, retryTransient } from './accounts-client';
import {
  invitableRoles,
  invitationLink,
  memberDisplayName,
  roleHierarchy,
  sortAccounts,
  toMembersView,
  workspaceHomePath,
} from './accounts-wire';
import { CreateTeamSchema } from './create-team.schema';
import { joinOutcome } from './join-outcome';

describe('roles', () => {
  it('ranks the roles of the database from the owner down, and an unknown role below all of them', () => {
    expect(['owner', 'maintainer', 'developer', 'reporter', 'operator'].map(roleHierarchy)).toEqual([1, 2, 3, 4, 5]);
    expect(roleHierarchy('custom')).toBe(6);
    expect(roleHierarchy(undefined)).toBe(6);
  });

  it('offers a person their own role and the ones below it, as the Control API allows', () => {
    expect(invitableRoles('owner')).toEqual(['owner', 'maintainer', 'developer', 'reporter', 'operator']);
    expect(invitableRoles('maintainer')).toEqual(['maintainer', 'developer', 'reporter', 'operator']);
    expect(invitableRoles('operator')).toEqual(['operator']);
    expect(invitableRoles('custom')).toEqual([]);
  });
});

describe('members view', () => {
  const view = toMembersView({
    account: { id: 'a1', name: 'Northwind', slug: 'northwind', accountRole: 'maintainer' },
    canManageInvitations: true,
    members: [
      { userId: 'u3', email: 'zed@example.test', displayName: 'Zed', accountRole: 'reporter' },
      { userId: 'u2', email: 'amy@example.test', displayName: '', accountRole: 'developer' },
      { userId: 'u1', email: 'ola@example.test', displayName: 'Ola', accountRole: 'owner', isPrimaryOwner: true },
      { userId: 'u4', email: 'bob@example.test', displayName: 'Bob', accountRole: 'developer' },
    ],
    invitations: [
      { id: 'i2', email: 'z@example.test', accountRole: 'reporter', isExpired: true },
      { id: 'i1', email: 'a@example.test', accountRole: 'developer', inviterName: 'Ola', expiresAt: '2099-01-01T00:00:00Z' },
    ],
  });

  it('puts the primary owner first, then by role, then by name', () => {
    expect(view.members.map((m) => m.userId)).toEqual(['u1', 'u2', 'u4', 'u3']);
  });

  it('shows a member without a display name by the part of the email before the @', () => {
    expect(view.members.find((m) => m.userId === 'u2')!.displayName).toBe('amy');
    expect(memberDisplayName({ email: 'no-at-sign' })).toBe('no-at-sign');
  });

  it('carries the person\'s role and whether they may invite', () => {
    expect(view).toMatchObject({ accountId: 'a1', accountName: 'Northwind', accountSlug: 'northwind', ownRole: 'maintainer', canManageInvitations: true });
  });

  it('lists invitations by email with their expiry', () => {
    expect(view.invitations.map((i) => [i.email, i.isExpired, i.invitedBy])).toEqual([
      ['a@example.test', false, 'Ola'],
      ['z@example.test', true, ''],
    ]);
  });

  it('survives an answer with nothing in it', () => {
    expect(toMembersView({})).toEqual({
      accountId: '', accountName: '', accountSlug: '', ownRole: '', canManageInvitations: false, members: [], invitations: [],
    });
  });
});

describe('links and paths', () => {
  it('builds the link of an invitation from its token, escaped, without a doubled slash', () => {
    expect(invitationLink('https://robotelos.example/', 'a+b/c=')).toBe('https://robotelos.example/join?token=a%2Bb%2Fc%3D');
  });

  it('opens a project on Agents', () => {
    expect(workspaceHomePath('x y')).toBe('/workspace/x%20y/agents');
  });

  it('sorts personal accounts first, then teams by name', () => {
    const sorted = sortAccounts([
      { id: '1', name: 'Zeta' },
      { id: '2', name: 'Me', isPersonalAccount: true },
      { id: '3', name: 'Alpha' },
    ]);
    expect(sorted.map((a) => a.id)).toEqual(['2', '3', '1']);
  });
});

describe('the name of a project', () => {
  it('accepts a plain name, also with non-Latin letters', () => {
    expect(CreateTeamSchema.safeParse({ name: 'Northwind' }).success).toBe(true);
    expect(CreateTeamSchema.safeParse({ name: 'Küche Ä' }).success).toBe(true);
    expect(CreateTeamSchema.safeParse({ name: '日本語チーム' }).success).toBe(true);
  });

  it('refuses a name that is too short or too long, with special characters, or reserved', () => {
    const message = (name: string) => {
      const result = CreateTeamSchema.safeParse({ name });
      return result.success ? null : result.error.issues[0]!.message;
    };
    expect(message('a')).not.toBeNull();
    expect(message('x'.repeat(51))).not.toBeNull();
    expect(message('a/b')).toBe('teams:specialCharactersError');
    expect(message('Settings')).toBe('teams:reservedNameError');
    expect(message('billing')).toBe('teams:reservedNameError');
  });
});

describe('the join page', () => {
  const invitation = { ok: true, email: 'Pat@Example.test' } as const;

  it('lets the invited person join, whatever the case of the email', () => {
    expect(joinOutcome({ invitation, user: { ok: true, email: 'pat@example.test' } })).toEqual({ kind: 'ready', email: 'pat@example.test' });
  });

  it('does not let someone else join with an invitation that is not theirs', () => {
    expect(joinOutcome({ invitation, user: { ok: true, email: 'sam@example.test' } })).toEqual({ kind: 'mismatch', email: 'sam@example.test' });
  });

  it('says an unknown invitation is invalid before it asks anyone to sign in', () => {
    expect(joinOutcome({ invitation: { ok: false, status: 404 }, user: { ok: false, status: 401 } })).toEqual({ kind: 'invalid' });
  });

  it('sends a person who is not signed in to the sign-in, and reports any other failure', () => {
    expect(joinOutcome({ invitation, user: { ok: false, status: 401 } })).toEqual({ kind: 'sign-in' });
    expect(joinOutcome({ invitation, user: { ok: false, status: 500 } })).toEqual({ kind: 'error' });
    expect(joinOutcome({ invitation: { ok: false, status: 0 }, user: { ok: true, email: 'a@b.test' } })).toEqual({ kind: 'error' });
  });
});

describe('retrying a read', () => {
  it('does not ask again after a refusal, and asks twice after a failure of the network or the server', () => {
    expect(retryTransient(0, new AccountsApiError(404, ''))).toBe(false);
    expect(retryTransient(0, new AccountsApiError(401, ''))).toBe(false);
    expect(retryTransient(0, new AccountsApiError(500, ''))).toBe(true);
    expect(retryTransient(1, new AccountsApiError(0, ''))).toBe(true);
    expect(retryTransient(2, new AccountsApiError(500, ''))).toBe(false);
  });
});
