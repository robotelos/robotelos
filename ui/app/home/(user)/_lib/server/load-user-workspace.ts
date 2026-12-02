// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { redirect } from "next/navigation";
import { cache } from "react";

import type { ApiAccount } from "~/lib/accounts/accounts-wire";
import { controlApi } from "~/lib/control-api";

export interface UserWorkspaceUser {
  userId: string;
  email: string;
  displayName: string;
}

export type UserWorkspace = {
  user: UserWorkspaceUser;
  accounts: ApiAccount[];
  /** The personal account; every signed-in person has one after first login. */
  workspace: ApiAccount;
};

const SIGN_IN = "/auth/sign-in";

type MeWire = { userId?: string; email?: string; displayName?: string };

/** Loads the signed-in person and their accounts, or sends them to the sign-in when either is missing. */
export const loadUserWorkspace = cache(async (): Promise<UserWorkspace> => {
  const me = await controlApi<MeWire>("/api/v1/users/me").catch(() => null);
  if (!me?.userId || !me.email) {
    redirect(SIGN_IN);
  }

  const listing = await controlApi<{ accounts?: ApiAccount[] }>("/api/v1/accounts").catch(
    () => ({ accounts: [] as ApiAccount[] }),
  );
  const accounts = listing.accounts ?? [];
  const home = accounts.find((a) => a.isPersonalAccount === true) ?? accounts[0];
  if (!home) {
    redirect(SIGN_IN);
  }

  return {
    user: { userId: me.userId, email: me.email, displayName: me.displayName ?? "" },
    accounts,
    workspace: home,
  };
});
