// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { ConversationTargetUnavailableError, loadConversationTarget, MIN_REMAINING_MS, tokenSource, type ConversationToken } from "./conversation-token";

const token = (n: number, expiresInMs: number, now: number): ConversationToken => ({ accessToken: `tok${n}`, expiresAt: new Date(now + expiresInMs).toISOString(), participantId: "par_me", accountId: "acct_1" });

describe("tokenSource", () => {
  it("asks once and reuses the token while it has time left", async () => {
    let now = 1_000_000, asked = 0;
    const source = tokenSource("acct_1", async () => token(++asked, 15 * 60_000, now), () => now);
    expect(await source()).toBe("tok1");
    now += 10 * 60_000;
    expect(await source()).toBe("tok1");
    expect(asked).toBe(1);
  });

  it("asks again when the token has less than the minimum left", async () => {
    let now = 1_000_000, asked = 0;
    const source = tokenSource("acct_1", async () => token(++asked, 15 * 60_000, now), () => now);
    await source();
    now += 15 * 60_000 - MIN_REMAINING_MS + 1;
    expect(await source()).toBe("tok2");
  });

  it("shares one request between calls that arrive together", async () => {
    let asked = 0;
    let release!: () => void;
    const gate = new Promise<void>((r) => { release = r; });
    const source = tokenSource("acct_1", async () => { asked++; await gate; return token(1, 600_000, Date.now()); });
    const all = Promise.all([source(), source(), source()]);
    release();
    expect(await all).toEqual(["tok1", "tok1", "tok1"]);
    expect(asked).toBe(1);
  });

  it("a failed request is not remembered: the next call asks again", async () => {
    let asked = 0;
    const source = tokenSource("acct_1", async () => { if (++asked === 1) throw new Error("401"); return token(2, 600_000, Date.now()); });
    await expect(source()).rejects.toThrow("401");
    expect(await source()).toBe("tok2");
  });
});

describe("loadConversationTarget", () => {
  const fleet = "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f";
  it("reads the environment and the fleet of the gateway from the UI server", async () => {
    const seen: string[] = [];
    const inits: (RequestInit | undefined)[] = [];
    const fetchImpl = (async (url: string, init?: RequestInit) => { seen.push(String(url)); inits.push(init); return Response.json({ environment: "dev", fleetId: fleet }); }) as unknown as typeof fetch;
    expect(await loadConversationTarget(fetchImpl)).toEqual({ environment: "dev", fleetId: fleet });
    expect(seen).toEqual(["/robocop/target"]);
    // The route answers only a signed-in person: the session cookie goes with the request.
    expect(inits[0]?.credentials).toBe("same-origin");
  });

  it("fails when the UI server names no gateway, so no token is asked for without them", async () => {
    const fetchImpl = (async () => Response.json({ error: "conversation_target_not_configured" }, { status: 503 })) as unknown as typeof fetch;
    await expect(loadConversationTarget(fetchImpl)).rejects.toBeInstanceOf(ConversationTargetUnavailableError);
    const partial = (async () => Response.json({ environment: "dev" })) as unknown as typeof fetch;
    await expect(loadConversationTarget(partial)).rejects.toBeInstanceOf(ConversationTargetUnavailableError);
    const signedOut = (async () => Response.json({ error: "unauthenticated" }, { status: 401 })) as unknown as typeof fetch;
    await expect(loadConversationTarget(signedOut)).rejects.toBeInstanceOf(ConversationTargetUnavailableError);
  });
});
