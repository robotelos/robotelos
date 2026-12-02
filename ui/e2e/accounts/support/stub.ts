// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page, type Route } from "@playwright/test";
import { useStubApi } from "../../support/stub";

// A stubbed Accounts service of the Control API (accounts.proto, as the gateway renders it): the signed-in person, their
// accounts, the members and invitations of one project, and the invitation behind a token. Writes change the stub's state, so
// a page that reads again sees them.

export const ACCOUNT = "22222222-2222-4222-8222-222222222222";
export const CREATED = "33333333-3333-4333-8333-333333333333";
export const PERSONAL = "11111111-1111-4111-8111-111111111111";

export type Call = { method: string; path: string; body: unknown };

type Invitation = { id: string; email: string; accountRole: string; inviterName: string; isExpired: boolean; expiresAt: string };

export type Stub = {
  signedOut?: boolean;
  /** The role of the signed-in person in the project; the owner by default. */
  role?: string;
  canManageInvitations?: boolean;
  invitations?: Invitation[];
  /** The answer to creating a project or an invitation: a refusal. */
  refuse?: { status: number; message: string };
  /** What `GET /api/v1/invitations/{token}` says; a missing one is a 404. */
  joinInvitation?: { email: string; accountName: string; accountRole: string } | null;
  calls?: Call[];
};

const me = { userId: "u-alex", email: "alex@example.test", displayName: "Alex Example", activeAccountId: ACCOUNT };

export async function stub(page: Page, s: Stub = {}) {
  // The workspace frame loads the accounts on the server: the stand-in Control API answers those calls for this spec.
  await useStubApi(page, test.info());
  const role = s.role ?? "owner";
  const accounts = [
    { id: PERSONAL, name: "Alex Example", slug: "", isPersonalAccount: true, accountRole: "owner", pictureUrl: "" },
    { id: ACCOUNT, name: "Northwind", slug: "northwind", isPersonalAccount: false, accountRole: role },
  ];
  const invitations: Invitation[] = s.invitations ?? [
    { id: "i-active", email: "pat@example.test", accountRole: "developer", inviterName: "Alex Example", isExpired: false, expiresAt: "2099-01-01T00:00:00Z" },
    { id: "i-old", email: "old@example.test", accountRole: "reporter", inviterName: "Alex Example", isExpired: true, expiresAt: "2020-01-01T00:00:00Z" },
  ];
  const members = [
    { userId: "u-sam", email: "sam@example.test", displayName: "Sam Maintainer", accountRole: "maintainer", isPrimaryOwner: false },
    { userId: "u-alex", email: "alex@example.test", displayName: "Alex Example", accountRole: role, isPrimaryOwner: true },
    { userId: "u-dev", email: "dee@example.test", displayName: "", accountRole: "developer", isPrimaryOwner: false },
  ];

  await page.route("**/api/**", async (route: Route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    const method = request.method();
    if (method !== "GET" && s.calls) s.calls.push({ method, path, body: request.postData() ? request.postDataJSON() : null });

    if (path === "/api/v1/users/me") {
      if (s.signedOut) return route.fulfill({ status: 401, json: { code: 16, message: "authentication required" } });
      return route.fulfill({ json: me });
    }
    if (path === "/api/v1/users/me/personal-account" && method === "DELETE") {
      const body = (request.postDataJSON() ?? {}) as { confirmEmail?: string };
      if ((body.confirmEmail ?? "").toLowerCase() !== me.email.toLowerCase()) {
        return route.fulfill({ status: 400, json: { code: 3, message: "confirm email does not match" } });
      }
      if (s.calls) s.calls.push({ method, path, body });
      return route.fulfill({ status: 200, json: {} });
    }
    if (path === "/api/v1/users/me/personal-account" && method === "PATCH") {
      const body = (request.postDataJSON() ?? {}) as { name?: string; pictureUrl?: string };
      const personal = accounts.find((account) => account.isPersonalAccount);
      if (!personal) return route.fulfill({ status: 404, json: { code: 5, message: "personal account not found" } });
      if (body.name !== undefined) personal.name = body.name;
      if (body.pictureUrl !== undefined) (personal as { pictureUrl?: string }).pictureUrl = body.pictureUrl;
      return route.fulfill({ json: personal });
    }
    if (path === "/api/v1/users/me/active-account") return route.fulfill({ json: { account: accounts[1] } });
    if (path === "/api/v1/accounts" && method === "GET") return route.fulfill({ json: { accounts } });
    if (path === "/api/v1/accounts" && method === "POST") {
      if (s.refuse) return route.fulfill({ status: s.refuse.status, json: { code: 13, message: s.refuse.message } });
      const created = { id: CREATED, name: (request.postDataJSON() as { name: string }).name, slug: "new", isPersonalAccount: false, accountRole: "owner" };
      accounts.push(created);
      return route.fulfill({ json: created });
    }
    const membersMatch = /^\/api\/v1\/accounts\/([^/]+)\/members$/.exec(path);
    if (membersMatch) {
      return route.fulfill({
        json: { account: accounts[1], members, invitations, canManageInvitations: s.canManageInvitations ?? role !== "reporter" },
      });
    }
    if (/^\/api\/v1\/accounts\/[^/]+\/invitations$/.test(path) && method === "POST") {
      if (s.refuse) return route.fulfill({ status: s.refuse.status, json: { code: 7, message: s.refuse.message } });
      const body = request.postDataJSON() as { email: string; accountRole: string };
      const existing = invitations.findIndex((i) => i.email === body.email);
      const invitation = { id: `i-${body.email}`, email: body.email, accountRole: body.accountRole, inviterName: "Alex Example", isExpired: false, expiresAt: "2099-01-01T00:00:00Z" };
      if (existing >= 0) invitations.splice(existing, 1);
      invitations.push(invitation);
      return route.fulfill({ json: { invitation: { ...invitation, token: `tok-${body.email.split("@")[0]}` } } });
    }
    const revoke = /^\/api\/v1\/accounts\/[^/]+\/invitations\/([^/]+)$/.exec(path);
    if (revoke && method === "DELETE") {
      const index = invitations.findIndex((i) => i.id === revoke[1]);
      if (index >= 0) invitations.splice(index, 1);
      return route.fulfill({ json: {} });
    }
    const byToken = /^\/api\/v1\/invitations\/([^/]+)$/.exec(path);
    if (byToken) {
      if (!s.joinInvitation) return route.fulfill({ status: 404, json: { code: 5, message: "invitation not found" } });
      return route.fulfill({ json: { id: "i-join", accountId: ACCOUNT, accountSlug: "northwind", ...s.joinInvitation } });
    }
    if (/^\/api\/v1\/invitations\/[^/]+\/accept$/.test(path)) return route.fulfill({ json: accounts[1] });
    return route.fulfill({ status: 404, json: { code: 5, message: "unexpected " + path } });
  });
}

/**
 * Opens the account selector of the workspace frame. The frame is rendered on the server, so a click that comes before React
 * has taken it over is lost; the click is repeated until the selector says it is open.
 */
export async function openAccountSelector(page: Page, name = "Switch project") {
  const trigger = page.getByRole("combobox", { name });
  await expect(async () => {
    await trigger.click();
    await expect(trigger).toHaveAttribute("aria-expanded", "true", { timeout: 1000 });
  }).toPass({ timeout: 15_000 });
}
