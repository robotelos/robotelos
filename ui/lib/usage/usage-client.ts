// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createClient, unwrap } from '@robotelos/control-api';

import type { ApiMemberBudget, ApiUsageReport } from './usage-wire';

// The Usage service of the Control API, called from the browser through the Next.js proxy, which carries the session cookie.

let browserClient: ReturnType<typeof createClient> | undefined;

function client() {
  if (!browserClient) {
    browserClient = createClient({
      baseUrl: typeof window !== 'undefined' ? window.location.origin : (process.env.NEXT_PUBLIC_APP_ORIGIN ?? 'http://localhost:3000'),
      fetch: (request) => fetch(new Request(request, { credentials: 'same-origin' })),
    });
  }
  return browserClient;
}

/** What the account has used of its allowance. A 403 means the caller lacks usage.read; a 503 means the metering service is down. */
export async function getUsage(accountId: string): Promise<ApiUsageReport> {
  return unwrap(await client().GET('/api/v1/accounts/{accountId}/usage', { params: { path: { accountId } } }));
}

/** Sets what a member may use per period. basedOnVersion is 0 to create and otherwise the version last read; a 409 means it moved. Needs usage.manage. */
export async function setMemberBudget(accountId: string, member: string, credits: number, basedOnVersion: number): Promise<ApiMemberBudget> {
  return unwrap(
    await client().PUT('/api/v1/accounts/{accountId}/usage/member-budgets/{member}', {
      params: { path: { accountId, member } },
      body: { credits: String(credits), basedOnVersion: String(basedOnVersion) },
    }),
  );
}

/** Removes a member's budget. Clearing one that is not there succeeds. Needs usage.manage. */
export async function clearMemberBudget(accountId: string, member: string): Promise<void> {
  unwrap(
    await client().DELETE('/api/v1/accounts/{accountId}/usage/member-budgets/{member}', {
      params: { path: { accountId, member } },
    }),
  );
}
