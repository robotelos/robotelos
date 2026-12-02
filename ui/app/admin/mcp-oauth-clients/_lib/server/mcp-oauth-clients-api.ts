// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { controlApi } from '~/lib/control-api';

import { type ApiMcpOAuthClient, type McpOAuthClientRow, filterMcpOAuthClients, toMcpOAuthClientRow } from '../mcp-oauth-client-wire';

export async function loadOAuthClients(filters: { query?: string; status?: string } = {}): Promise<readonly McpOAuthClientRow[]> {
  const response = await controlApi<{ clients?: ApiMcpOAuthClient[] }>('/api/v1/admin/mcp-oauth-clients');
  return filterMcpOAuthClients((response.clients ?? []).map(toMcpOAuthClientRow), filters);
}