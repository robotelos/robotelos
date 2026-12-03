// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useEffect, type ReactNode } from "react";

// The start page. A person who is signed in goes straight into the workspace frame of their active account; a person who
// is not signed in goes to the sign-in page (/auth/sign-in), and everyone else (no project yet, or the API not reachable)
// gets `fallback`, which is the older start page with the creation of a first project. The target is Deployments: the older pages do not link to the frame, and the board is
// the page of the frame that works without the Control APIs that are not on main yet (prompts, skills, MCP servers).
//
// This reads the user and the accounts in the browser, like the older start page does. A server-side redirect would not see
// the stubbed API of the browser tests and would add a second place that decides who is signed in.

type Me = { activeAccountId?: string };
type Accounts = { accounts?: { id: string }[] };

/** The account to open: the active one if the person still belongs to it, otherwise their first. */
export function startAccount(me: Me, list: Accounts): string | null {
  const accounts = list.accounts ?? [];
  if (me.activeAccountId && accounts.some((a) => a.id === me.activeAccountId)) return me.activeAccountId;
  return accounts[0]?.id ?? null;
}

export function StartRedirect({ fallback }: { fallback: ReactNode }) {
  useEffect(() => {
    let active = true;
    void (async () => {
      try {
        const [meResponse, listResponse] = await Promise.all([
          fetch("/api/v1/users/me", { credentials: "same-origin" }),
          fetch("/api/v1/accounts", { credentials: "same-origin" }),
        ]);
        // Not signed in: the sign-in page of the application, not the older start page.
        if (meResponse.status === 401 && active) {
          window.location.replace("/auth/sign-in");
          return;
        }
        if (meResponse.ok && listResponse.ok) {
          const account = startAccount((await meResponse.json()) as Me, (await listResponse.json()) as Accounts);
          if (account && active) {
            window.location.replace(`/workspace/${account}/deployments`);
            return;
          }
        }
      } catch {
        // The older start page shows its own error.
      }
      // The fallback is already visible; leave it in place if session lookup fails.
    })();
    return () => {
      active = false;
    };
  }, []);

  // Keep the start page visible while session discovery runs. Rendering nothing
  // here leaves the app blank if the client-side redirect is delayed or blocked.
  return <>{fallback}</>;
}
