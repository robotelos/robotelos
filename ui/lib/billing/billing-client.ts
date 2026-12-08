// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createClient, unwrap } from '@robotelos/control-api';

import { type ApiFocusExport, type ApiInvoiceList, type ApiPlanPage, type ApiSubscription, type TimingChoice, timingFromChoice } from './billing-wire';

// The Billing service of the Control API, called from the browser through the Next.js proxy, which carries the session cookie.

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

/** The plan of the account and the plans it can move to. A 403 means the caller lacks billing.read; a 503 means the metering service is down. */
export async function getPlanPage(accountId: string): Promise<ApiPlanPage> {
  return unwrap(await client().GET('/api/v1/accounts/{accountId}/billing/plan', { params: { path: { accountId } } }));
}

/** Puts an account that has no plan on one. Owners only. */
export async function subscribe(accountId: string, planKey: string, planVersion: number): Promise<ApiSubscription> {
  return unwrap(await client().POST('/api/v1/accounts/{accountId}/billing/subscription', { params: { path: { accountId } }, body: { planKey, planVersion } }));
}

/** Moves the account to another plan, naming the subscription the page showed so that a moved one is refused (409). */
export async function changePlan(accountId: string, planKey: string, planVersion: number, when: TimingChoice, basedOnSubscriptionId: string): Promise<ApiSubscription> {
  return unwrap(
    await client().POST('/api/v1/accounts/{accountId}/billing/subscription/change', {
      params: { path: { accountId } },
      body: { planKey, planVersion, timing: timingFromChoice(when), basedOnSubscriptionId },
    }),
  );
}

/** Ends the plan now or at the end of the period. */
export async function cancelSubscription(accountId: string, when: TimingChoice, basedOnSubscriptionId: string): Promise<void> {
  unwrap(await client().POST('/api/v1/accounts/{accountId}/billing/subscription/cancel', { params: { path: { accountId } }, body: { timing: timingFromChoice(when), basedOnSubscriptionId } }));
}

/** The bill preview and the past invoices, at most 24. A 403 means the caller lacks billing.read; a 400 means no billing app is configured. */
export async function listInvoices(accountId: string): Promise<ApiInvoiceList> {
  return unwrap(await client().GET('/api/v1/accounts/{accountId}/billing/invoices', { params: { path: { accountId } } }));
}

/** The FOCUS cost file of one billing month (YYYY-MM): the file name, the CSV and the number of charges. 403: no billing.read; 400: no billing app or a bad month. */
export async function exportFocus(accountId: string, period: string): Promise<ApiFocusExport> {
  return unwrap(await client().GET('/api/v1/accounts/{accountId}/billing/focus', { params: { path: { accountId }, query: { period } } }));
}
