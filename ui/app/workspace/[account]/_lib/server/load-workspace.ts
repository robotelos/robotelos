// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { cache } from "react";

import { controlApi } from "~/lib/control-api";

// What the frame of a workspace shows: who is signed in and the accounts they can switch between. A Supabase-backed loader would
// also derive capabilities, product mode and notification context; the
// Go side offers the user and their accounts, which is all the sidebar here needs. A failure leaves the frame without a
// profile and without a switcher: the page itself still opens and says its own error.

export interface WorkspaceUser {
  email: string;
  displayName: string;
}

export interface WorkspaceAccount {
  id: string;
  name: string;
  slug: string;
  isPersonalAccount: boolean;
  /** What the member's role may do in the account (Account.permissions); a page hides what it would be refused. */
  permissions?: string[];
}

export interface WorkspaceFrame {
  user: WorkspaceUser | null;
  accounts: WorkspaceAccount[];
  current: WorkspaceAccount | null;
}

export const loadWorkspace = cache(async (accountId: string): Promise<WorkspaceFrame> => {
  const [me, list] = await Promise.all([
    controlApi<{ email?: string; displayName?: string }>("/api/v1/users/me").catch(() => null),
    controlApi<{ accounts?: WorkspaceAccount[] }>("/api/v1/accounts").catch(() => null),
  ]);
  const accounts = list?.accounts ?? [];
  return {
    user: me?.email ? { email: me.email, displayName: me.displayName ?? "" } : null,
    accounts,
    current: accounts.find((a) => a.id === accountId) ?? null,
  };
});
