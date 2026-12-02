// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { MIN_REMAINING_MS, tokenSource, type ConversationToken } from "./token";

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
