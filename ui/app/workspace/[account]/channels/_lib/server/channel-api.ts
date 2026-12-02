// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { controlApi } from '~/lib/control-api';

import type { ApiChannel, ChannelChange, ChannelSpec } from '../channel-wire';

const collection = (account: string) => `/api/v1/accounts/${encodeURIComponent(account)}/channels`;
const resource = (account: string, id: string) => `${collection(account)}/${encodeURIComponent(id)}`;

interface ChannelPage {
  channels?: ApiChannel[];
  nextPageToken?: string;
  totalSize?: number;
}

/** The channels of an account are a short catalog: the page follows every cursor and lists them all in sort order. */
export async function listAllApiChannels(account: string): Promise<ApiChannel[]> {
  const channels: ApiChannel[] = [];
  let pageToken: string | undefined;
  do {
    const search = new URLSearchParams({ pageSize: '100', orderBy: 'sort_order' });
    if (pageToken) search.set('pageToken', pageToken);
    const page = await controlApi<ChannelPage>(`${collection(account)}?${search}`);
    channels.push(...(page.channels ?? []));
    pageToken = page.nextPageToken || undefined;
  } while (pageToken);
  return channels;
}

export async function createApiChannel(account: string, spec: ChannelSpec) {
  return controlApi<ApiChannel>(collection(account), { method: 'POST', body: { spec } });
}

export async function updateApiChannel(account: string, id: string, spec: ChannelChange, expectedVersion: number) {
  return controlApi<ApiChannel>(resource(account, id), { method: 'PUT', body: { spec, expectedVersion, force: false } });
}

export async function deleteApiChannel(account: string, id: string, expectedVersion: number, force = false) {
  const query = new URLSearchParams({ expectedVersion: String(expectedVersion), force: String(force) });
  await controlApi<void>(`${resource(account, id)}?${query}`, { method: 'DELETE' });
}
