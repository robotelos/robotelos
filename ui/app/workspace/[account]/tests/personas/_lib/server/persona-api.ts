// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { controlApi } from '~/lib/control-api';

import type { ApiPersona, PersonaSpec } from '../persona-wire';

const collection = (account: string) => `/api/v1/accounts/${encodeURIComponent(account)}/personas`;
const resource = (account: string, id: string) => `${collection(account)}/${encodeURIComponent(id)}`;

interface PersonaPage {
  personas?: ApiPersona[];
  nextPageToken?: string;
  totalSize?: number;
  page?: number;
  pageSize?: number;
  pageCount?: number;
  total?: number;
}

export async function listApiPersonas(account: string, params: {
  page?: number;
  pageSize: number;
  query?: string;
  tone?: string;
  knowledgeLevel?: string;
  emotionalState?: string;
  behaviorModifier?: string;
  scope?: string;
  orderBy?: string;
}): Promise<PersonaPage> {
  const request = async (pageToken?: string) => {
    const search = new URLSearchParams({ pageSize: String(params.pageSize) });
    if (pageToken) search.set('pageToken', pageToken);
    if (params.query?.trim()) search.set('query', params.query.trim());
    if (params.tone) search.set('tone', params.tone);
    if (params.knowledgeLevel) search.set('knowledgeLevel', params.knowledgeLevel);
    if (params.emotionalState) search.set('emotionalState', params.emotionalState);
    if (params.behaviorModifier) search.set('behaviorModifier', params.behaviorModifier);
    if (params.scope) search.set('scope', params.scope);
    if (params.orderBy) search.set('orderBy', params.orderBy);
    return controlApi<PersonaPage>(`${collection(account)}?${search}`);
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

export async function getApiPersona(account: string, id: string) {
  return controlApi<ApiPersona>(resource(account, id));
}

export async function createApiPersona(account: string, spec: PersonaSpec) {
  return controlApi<ApiPersona>(collection(account), { method: 'POST', body: { spec } });
}

export async function updateApiPersona(account: string, id: string, spec: PersonaSpec, expectedVersion: number, force = false) {
  return controlApi<ApiPersona>(resource(account, id), { method: 'PUT', body: { spec, expectedVersion, force } });
}

export async function duplicateApiPersona(account: string, id: string) {
  return controlApi<ApiPersona>(`${resource(account, id)}:duplicate`, { method: 'POST' });
}

export async function deleteApiPersona(account: string, id: string, expectedVersion: number, force = false) {
  const query = new URLSearchParams({ expectedVersion: String(expectedVersion), force: String(force) });
  await controlApi<void>(`${resource(account, id)}?${query}`, { method: 'DELETE' });
}
