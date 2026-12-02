// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export interface ApiMockUser {
  id: string;
  name: string;
  description?: string;
  userId: string;
  actorKind: string;
  scope: string;
  ownerUserId?: string;
  linkedAuthUserId?: string;
  version: number;
  createdAt?: string;
  updatedAt?: string;
}

export interface MockUserRow {
  id: string;
  account_id: string;
  name: string;
  description: string | null;
  user_id: string;
  actor_kind: string;
  scope: string;
  owner_user_id: string | null;
  linked_auth_user_id: string | null;
  version: number;
  /** Compatibility with the shared confirmation modal's version field. */
  agent_record_version: number;
  created_at: string;
  updated_at: string;
}

export const toMockUserRow = (u: ApiMockUser, account: string): MockUserRow => ({
  id: u.id,
  account_id: account,
  name: u.name,
  description: u.description ?? null,
  user_id: u.userId,
  actor_kind: u.actorKind || 'account_member',
  scope: u.scope || 'team',
  owner_user_id: u.ownerUserId ?? null,
  linked_auth_user_id: u.linkedAuthUserId ?? null,
  version: u.version,
  agent_record_version: u.version,
  created_at: u.createdAt ?? '',
  updated_at: u.updatedAt ?? '',
});
