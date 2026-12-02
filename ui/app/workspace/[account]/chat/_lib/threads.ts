// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The playground's list of earlier test conversations. The protocol has no list of a person's conversations, so the page
// keeps the ids of those it started, per account, in the browser: a convenience of this browser and this person, never the
// record. A conversation that is not in the list is still there; a list that is lost or full of old ids costs nothing.

export type Thread = { id: string; agentId: string; agentName: string; title: string; startedAt: string };

export const MAX_THREADS = 50;

const keyOf = (accountId: string) => `robotelos.playground.threads.${accountId}`;

type Store = Pick<Storage, "getItem" | "setItem">;

export function readThreads(store: Store | undefined, accountId: string): Thread[] {
  try {
    const raw = store?.getItem(keyOf(accountId));
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((t): t is Thread => !!t && typeof t === "object" && ["id", "agentId", "agentName", "title", "startedAt"].every((k) => typeof (t as Record<string, unknown>)[k] === "string"));
  } catch {
    return []; // storage that is blocked or holds something else is an empty list
  }
}

/** addThread puts a thread first, once (an id already listed moves to the front), and keeps the newest MAX_THREADS. */
export function addThread(store: Store | undefined, accountId: string, thread: Thread): Thread[] {
  const next = [thread, ...readThreads(store, accountId).filter((t) => t.id !== thread.id)].slice(0, MAX_THREADS);
  try {
    store?.setItem(keyOf(accountId), JSON.stringify(next));
  } catch {
    /* the list is a convenience: a full or blocked store loses it, nothing else */
  }
  return next;
}

/** browserStore is localStorage where it can be read, and undefined where the browser refuses it (a private window, blocked data). */
export function browserStore(): Store | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}
