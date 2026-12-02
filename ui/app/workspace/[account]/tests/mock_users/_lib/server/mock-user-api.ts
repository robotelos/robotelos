// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { controlApi } from '~/lib/control-api';

import type { ApiMockUser } from '../mock-user-wire';

export interface MockUserSpec {
  name: string;
  description: string;
  userId: string;
  actorKind: string;
  scope: string;
  linkedAuthUserId: string;
}

const collection = (account: string) => `/api/v1/accounts/${encodeURIComponent(account)}/mock-users`;
const resource = (account: string, id: string) => `${collection(account)}/${encodeURIComponent(id)}`;

interface MockUserPage {
  mockUsers?: ApiMockUser[];
  nextPageToken?: string;
  totalSize?: number;
  page?: number;
  pageSize?: number;
  pageCount?: number;
  total?: number;
}

export async function listApiMockUsers(account: string, params: { page?: number; pageSize: number; query?: string; scope?: string; orderBy?: string }): Promise<MockUserPage> {
  const request = async (pageToken?: string) => {
    const search = new URLSearchParams({ pageSize: String(params.pageSize) });
    if (pageToken) search.set('pageToken', pageToken);
    if (params.query?.trim()) search.set('query', params.query.trim());
    if (params.scope) search.set('scope', params.scope);
    if (params.orderBy) search.set('orderBy', params.orderBy);
    return controlApi<MockUserPage>(`${collection(account)}?${search}`);
  };
  const first = await request();
  const pageCount = Math.max(Math.ceil((first.totalSize ?? 0) / params.pageSize), 1);
  const targetPage = Math.min(Math.max(params.page ?? 1, 1), pageCount);
  let current = 1;
  let result = first;
  while (current < targetPage && result.nextPageToken) {
    result = await request(result.nextPageToken);
    current += 1;
  }
  return { ...result, page: current, pageSize: params.pageSize, pageCount, total: first.totalSize };
}

export async function getApiMockUser(account: string, id: string) {
  return controlApi<ApiMockUser>(resource(account, id));
}
export async function createApiMockUser(account: string, spec: MockUserSpec) {
  return controlApi<ApiMockUser>(collection(account), { method: 'POST', body: { spec } });
}
export async function updateApiMockUser(account: string, id: string, spec: MockUserSpec, expectedVersion: number) {
  return controlApi<ApiMockUser>(resource(account, id), { method: 'PUT', body: { spec, expectedVersion, force: false } });
}
export async function duplicateApiMockUser(account: string, id: string) {
  return controlApi<ApiMockUser>(`${resource(account, id)}:duplicate`, { method: 'POST' });
}
export async function deleteApiMockUser(account: string, id: string, expectedVersion: number, force = false) {
  const query = new URLSearchParams({ expectedVersion: String(expectedVersion), force: String(force) });
  await controlApi<void>(`${resource(account, id)}?${query}`, { method: 'DELETE' });
}
