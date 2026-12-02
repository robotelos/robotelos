// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// What the Control API says about a client that registered itself with the authorization server (Keycloak).
export type OAuthClientStatus = 'pending' | 'trusted' | 'blocked';

export const OAUTH_CLIENT_STATUSES: readonly OAuthClientStatus[] = ['pending', 'trusted', 'blocked'];

export interface ApiMcpOAuthClient {
  id?: string;
  clientId?: string;
  name?: string;
  redirectUris?: string[];
  status?: string;
  sessions?: number;
}

export interface McpOAuthClientRow {
  id: string;
  client_id: string;
  client_name: string | null;
  redirect_uris: string[];
  status: OAuthClientStatus;
  /** Sessions the client has open now. */
  sessions: number;
}

/** Drops an unknown `?status=` rather than returning an empty list for it. */
export function parseStatus(value?: string): OAuthClientStatus | undefined {
  return OAUTH_CLIENT_STATUSES.find((status) => status === value);
}

export function toMcpOAuthClientRow(client: ApiMcpOAuthClient): McpOAuthClientRow {
  return {
    id: client.id ?? '',
    client_id: client.clientId ?? '',
    client_name: client.name?.trim() ? client.name : null,
    redirect_uris: client.redirectUris ?? [],
    status: parseStatus(client.status) ?? 'pending',
    sessions: client.sessions ?? 0,
  };
}

/** The list the page shows: the filters of the URL applied to what the server returned. */
export function filterMcpOAuthClients(
  rows: readonly McpOAuthClientRow[],
  filters: { query?: string; status?: string },
): McpOAuthClientRow[] {
  const query = filters.query?.trim().toLowerCase();
  const status = parseStatus(filters.status);

  return rows.filter((row) => {
    if (status && row.status !== status) return false;
    if (!query) return true;
    return [row.client_name ?? '', row.client_id, ...row.redirect_uris].some((value) => value.toLowerCase().includes(query));
  });
}