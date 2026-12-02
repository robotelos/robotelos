// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The conversation token: a short lived bearer credential the Control API issues to a member of an account, for the protocol
// server (Accounts.IssueConversationToken). It is asked for with the session cookie, through the UI's own origin, and it
// is the only credential the protocol connection carries.

export type ConversationToken = { accessToken: string; expiresAt: string; participantId: string; accountId: string };

/** A token with less than this left is not used; a new one is asked for first. */
export const MIN_REMAINING_MS = 60_000;

type Issue = (accountId: string) => Promise<ConversationToken>;

/** issueConversationToken asks the Control API (POST /api/v1/accounts/{id}/conversation-token) for a token. */
export const issueConversationToken: Issue = async (accountId) => {
  const response = await fetch(`/api/v1/accounts/${encodeURIComponent(accountId)}/conversation-token`, {
    method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: "{}",
  });
  if (!response.ok) throw new Error(`The conversation token could not be issued (${response.status}).`);
  const body = (await response.json()) as Partial<ConversationToken>;
  if (!body.accessToken || !body.expiresAt) throw new Error("The Control API returned no conversation token.");
  return { accessToken: body.accessToken, expiresAt: body.expiresAt, participantId: body.participantId ?? "", accountId: body.accountId ?? accountId };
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
