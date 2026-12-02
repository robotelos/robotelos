// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { notFound } from 'next/navigation';

import { toMockUserRow } from '../mock-user-wire';
import { getApiMockUser, listApiMockUsers } from './mock-user-api';

export async function loadMockUsers(account: string, params: { page: number; pageSize: number; query?: string }) {
  const response = await listApiMockUsers(account, params);
  return {
    data: (response.mockUsers ?? []).map((item) => toMockUserRow(item, account)),
    page: response.page ?? 1,
    pageSize: params.pageSize,
    pageCount: response.pageCount ?? 1,
    total: response.total ?? response.totalSize ?? 0,
  };
}

export async function loadMockUserById(account: string, id: string) {
  try {
    return toMockUserRow(await getApiMockUser(account, id), account);
  } catch {
    notFound();
  }
}
