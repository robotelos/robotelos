// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** A platform account as the Control API renders it (proto3 JSON leaves out a zero or an empty string). */
export interface ApiPlatformAccount {
  id: string;
  name: string;
  slug?: string;
  isPersonalAccount?: boolean;
  primaryOwnerUserId: string;
  ownerEmail: string;
  createdAt?: string;
  members?: number;
}

export interface ApiPlatformAccountMember {
  userId: string;
  email: string;
  displayName?: string;
  role: string;
  createdAt?: string;
  isPrimaryOwner?: boolean;
}

/** What the accounts table works with. */
export interface AdminAccountRow {
  id: string;
  name: string;
  slug: string | null;
  email: string;
  is_personal_account: boolean;
  primary_owner_user_id: string;
  members: number;
  created_at: string;
}

/** What the members table works with. */
export interface AdminMemberRow {
  user_id: string;
  name: string;
  email: string;
  role: string;
  created_at: string;
  is_primary_owner: boolean;
}

export function toAdminAccountRow(account: ApiPlatformAccount): AdminAccountRow {
  return {
    id: account.id,
    name: account.name,
    slug: account.slug ? account.slug : null,
    email: account.ownerEmail,
    is_personal_account: account.isPersonalAccount === true,
    primary_owner_user_id: account.primaryOwnerUserId,
    members: account.members ?? 0,
    created_at: account.createdAt ?? '',
  };
}

export function toAdminMemberRow(member: ApiPlatformAccountMember): AdminMemberRow {
  return {
    user_id: member.userId,
    name: member.displayName ? member.displayName : member.email,
    email: member.email,
    role: member.role,
    created_at: member.createdAt ?? '',
    is_primary_owner: member.isPrimaryOwner === true,
  };
}
