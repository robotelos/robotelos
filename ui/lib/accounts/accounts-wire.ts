// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// What the Accounts service of the Control API sends (accounts.proto, as the gateway renders it: camelCase), and the view
// the team-accounts components take. Pure functions, no I/O.

export interface ApiAccount {
  id: string;
  name: string;
  slug?: string;
  isPersonalAccount?: boolean;
  accountRole?: string;
  pictureUrl?: string;
  /** What the caller's role may do in the account, sorted. */
  permissions?: string[];
  /** Who uses the account's agents; set at creation, never changes. */
  audience?: 'members' | 'customers';
}

export interface ApiMember {
  userId: string;
  email: string;
  displayName?: string;
  accountRole: string;
  isPrimaryOwner?: boolean;
}

export interface ApiInvitation {
  id: string;
  email: string;
  accountRole: string;
  invitedBy?: string;
  inviterName?: string;
  accountName?: string;
  accountSlug?: string;
  accountId?: string;
  token?: string;
  expiresAt?: string;
  isExpired?: boolean;
}

export interface ApiAccountMembers {
  account?: ApiAccount;
  members?: ApiMember[];
  invitations?: ApiInvitation[];
  canManageInvitations?: boolean;
}

/** The roles of the database (db/control/migrations, table roles) from the most to the least privileged: the hierarchy level is the position + 1. */
export const ACCOUNT_ROLES = ['owner', 'maintainer', 'developer', 'reporter', 'operator'] as const;

/** The hierarchy level of a role, 1 for the owner; a role the database does not know ranks below all of them. */
export function roleHierarchy(role: string | undefined): number {
  const index = ACCOUNT_ROLES.indexOf(role as (typeof ACCOUNT_ROLES)[number]);
  return index < 0 ? ACCOUNT_ROLES.length + 1 : index + 1;
}

/**
 * The roles a person may invite to: their own and the less privileged ones. The Control API refuses a role above the
 * inviter's (`inviterLevel > targetLevel`), so the form does not offer it. The list is the roles at or below the own hierarchy
 * level.
 */
export function invitableRoles(ownRole: string | undefined): string[] {
  const level = roleHierarchy(ownRole);
  return ACCOUNT_ROLES.filter((_, index) => index + 1 >= level);
}

export interface MemberRow {
  userId: string;
  displayName: string;
  email: string;
  role: string;
  isPrimaryOwner: boolean;
  roleHierarchy: number;
}

export interface InvitationRow {
  id: string;
  email: string;
  role: string;
  invitedBy: string;
  expiresAt: string | null;
  isExpired: boolean;
  roleHierarchy: number;
}

export interface MembersView {
  accountId: string;
  accountName: string;
  accountSlug: string;
  ownRole: string;
  canManageInvitations: boolean;
  members: MemberRow[];
  invitations: InvitationRow[];
}

/** The name a person is shown by: the display name, else the part of the email before the @. */
export function memberDisplayName(member: { displayName?: string; email: string }): string {
  const name = member.displayName?.trim();
  return name ? name : (member.email.split('@')[0] ?? member.email);
}

/**
 * The members page's data. Members are sorted (the primary owner first, then by hierarchy, then by
 * name), so the order does not depend on how the server happened to return them.
 */
export function toMembersView(raw: ApiAccountMembers): MembersView {
  const members = (raw.members ?? [])
    .map<MemberRow>((m) => ({
      userId: m.userId,
      displayName: memberDisplayName(m),
      email: m.email,
      role: m.accountRole,
      isPrimaryOwner: m.isPrimaryOwner === true,
      roleHierarchy: roleHierarchy(m.accountRole),
    }))
    .sort((a, b) => Number(b.isPrimaryOwner) - Number(a.isPrimaryOwner) || a.roleHierarchy - b.roleHierarchy || a.displayName.localeCompare(b.displayName));
  const invitations = (raw.invitations ?? [])
    .map<InvitationRow>((i) => ({
      id: i.id,
      email: i.email,
      role: i.accountRole,
      invitedBy: i.inviterName?.trim() || '',
      expiresAt: i.expiresAt ?? null,
      isExpired: i.isExpired === true,
      roleHierarchy: roleHierarchy(i.accountRole),
    }))
    .sort((a, b) => a.email.localeCompare(b.email));
  return {
    accountId: raw.account?.id ?? '',
    accountName: raw.account?.name ?? '',
    accountSlug: raw.account?.slug ?? '',
    ownRole: raw.account?.accountRole ?? '',
    canManageInvitations: raw.canManageInvitations === true,
    members,
    invitations,
  };
}

/** The link to send a person an invitation by: the page `/join` takes the token the Control API returned once, on creation. */
export function invitationLink(origin: string, token: string): string {
  return `${origin.replace(/\/+$/, '')}/join?token=${encodeURIComponent(token)}`;
}

/** The path a workspace of an account opens on (the page every project has). */
export function workspaceHomePath(accountId: string): string {
  return `/workspace/${encodeURIComponent(accountId)}/agents`;
}

/** Personal accounts first, then the teams by name: the order of the account selector. */
export function sortAccounts<T extends ApiAccount>(accounts: readonly T[]): T[] {
  return [...accounts].sort((a, b) => Number(b.isPersonalAccount === true) - Number(a.isPersonalAccount === true) || a.name.localeCompare(b.name));
}
