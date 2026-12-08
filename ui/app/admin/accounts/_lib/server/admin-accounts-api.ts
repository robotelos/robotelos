// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { cache } from 'react';

import { ControlApiError, controlApi } from '~/lib/control-api';

import {
  type AdminAccountRow,
  type AdminMemberRow,
  type ApiPlatformAccount,
  type ApiPlatformAccountMember,
  toAdminAccountRow,
  toAdminMemberRow,
} from '../admin-account-wire';
import { type AdminAllowance, type ApiUsageAllowance, toAdminAllowance } from '../admin-usage-wire';

export async function loadAdminAccounts(params: { page: number; pageSize: number; type: 'all' | 'team' | 'personal'; query: string }) {
  const search = new URLSearchParams({ page: String(params.page), pageSize: String(params.pageSize), accountType: params.type });
  if (params.query) search.set('query', params.query);
  const response = await controlApi<{ accounts?: ApiPlatformAccount[]; totalSize?: number }>(`/api/v1/admin/accounts?${search}`);
  const total = response.totalSize ?? 0;
  return {
    data: (response.accounts ?? []).map(toAdminAccountRow) satisfies AdminAccountRow[],
    total,
    pageCount: Math.max(Math.ceil(total / params.pageSize), 1),
  };
}

export const loadAdminAccount = cache(async (id: string) => {
  const response = await controlApi<{ account: ApiPlatformAccount; members?: ApiPlatformAccountMember[] }>(`/api/v1/admin/accounts/${encodeURIComponent(id)}`);
  return {
    account: toAdminAccountRow(response.account),
    members: (response.members ?? []).map(toAdminMemberRow) satisfies AdminMemberRow[],
  };
});

/** The usage allowance of an account, or null when none is set (the account is then unlimited). */
export async function loadAdminAllowance(id: string): Promise<AdminAllowance | null> {
  try {
    return toAdminAllowance(await controlApi<ApiUsageAllowance>(`/api/v1/admin/accounts/${encodeURIComponent(id)}/usage-allowance`));
  } catch (error) {
    if (error instanceof ControlApiError && error.status === 404) return null;
    throw error;
  }
}
