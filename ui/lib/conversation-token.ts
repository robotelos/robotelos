// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The conversation token: a short lived bearer credential the Control API issues to a member of an account, for the gateway
// of one environment of one fleet (Accounts.IssueConversationToken). It is asked for with the session cookie, through the UI's
// own origin and the generated client, and it is the only credential the protocol connection carries. The environment and the
// fleet are those of the gateway behind /robocop, named by the UI server (GET /robocop/target).

import {
  issueConversationToken as issueFor,
  type ConversationTarget,
  type ConversationToken,
} from "./accounts/accounts-client";

export type { ConversationTarget, ConversationToken };

/** A token with less than this left is not used; a new one is asked for first. */
export const MIN_REMAINING_MS = 60_000;

type Issue = (accountId: string) => Promise<ConversationToken>;

/** The UI server named no gateway: it is not configured for chat (503), or the request carries no session it accepts (401). */
export class ConversationTargetUnavailableError extends Error {
  constructor(readonly reason: "not_configured" | "unauthenticated") {
    super(reason === "unauthenticated"
      ? "Conversation access needs a signed-in session."
      : "Conversation access is not configured: the UI server names no gateway environment and fleet.");
    this.name = "ConversationTargetUnavailableError";
  }
}

/** loadConversationTarget asks the UI server which environment and fleet its gateway serves. */
export async function loadConversationTarget(fetchImpl: typeof fetch = fetch): Promise<ConversationTarget> {
  const response = await fetchImpl("/robocop/target", { credentials: "same-origin", headers: { Accept: "application/json" } });
  const body = (await response.json().catch(() => ({}))) as Partial<ConversationTarget>;
  if (response.status === 401) throw new ConversationTargetUnavailableError("unauthenticated");
  if (!response.ok || !body.environment || !body.fleetId) throw new ConversationTargetUnavailableError("not_configured");
  return { environment: body.environment, fleetId: body.fleetId };
}

let target: Promise<ConversationTarget> | undefined;

/** issueConversationToken asks the Control API for a token for the gateway behind /robocop. */
export const issueConversationToken: Issue = async (accountId) => {
  target ??= loadConversationTarget().catch((error: unknown) => { target = undefined; throw error; });
  return issueFor(accountId, await target);
};

/**
 * tokenSource is the function the protocol client calls for each request: the token in hand while it has time left, a new one
 * otherwise. Calls that arrive while a token is being asked for share that request, so a page never asks twice at once.
 */
export function tokenSource(accountId: string, issue: Issue = issueConversationToken, now: () => number = Date.now): () => Promise<string> {
  let current: ConversationToken | undefined;
  let pending: Promise<ConversationToken> | undefined;
  return async () => {
    if (current && Date.parse(current.expiresAt) - now() >= MIN_REMAINING_MS) return current.accessToken;
    pending ??= issue(accountId).finally(() => { pending = undefined; });
    current = await pending;
    return current.accessToken;
  };
}
