// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { addThread, MAX_THREADS, readThreads, type Thread } from "./threads";

const memory = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), raw: m };
};
const thread = (id: string, agentId = "mock"): Thread => ({ id, agentId, agentName: "Mock agent", title: `Test ${id}`, startedAt: "2026-11-19T12:00:00Z" });

describe("threads", () => {
  it("is empty for an account that has none, or when storage is missing", () => {
    expect(readThreads(memory(), "acct_1")).toEqual([]);
    expect(readThreads(undefined, "acct_1")).toEqual([]);
  });

  it("lists the newest first, once each, and keeps accounts apart", () => {
    const s = memory();
    addThread(s, "acct_1", thread("a"));
    addThread(s, "acct_1", thread("b"));
    addThread(s, "acct_1", thread("a")); // opened again: to the front, not twice
    addThread(s, "acct_2", thread("z"));
    expect(readThreads(s, "acct_1").map((t) => t.id)).toEqual(["a", "b"]);
    expect(readThreads(s, "acct_2").map((t) => t.id)).toEqual(["z"]);
  });

  it("keeps the newest MAX_THREADS", () => {
    const s = memory();
    for (let i = 0; i < MAX_THREADS + 5; i++) addThread(s, "acct_1", thread(`t${i}`));
    const ids = readThreads(s, "acct_1").map((t) => t.id);
    expect(ids).toHaveLength(MAX_THREADS);
    expect(ids[0]).toBe(`t${MAX_THREADS + 4}`);
  });

  it("reads nothing from damaged storage and loses a list it cannot write without failing", () => {
    const s = memory();
    s.raw.set("robotelos.playground.threads.acct_1", "{not json");
    expect(readThreads(s, "acct_1")).toEqual([]);
    s.raw.set("robotelos.playground.threads.acct_1", JSON.stringify([thread("ok"), { id: 7 }, null, "x"]));
    expect(readThreads(s, "acct_1").map((t) => t.id)).toEqual(["ok"]);
    const full = { getItem: () => null, setItem: () => { throw new Error("QuotaExceededError"); } };
    expect(addThread(full, "acct_1", thread("a")).map((t) => t.id)).toEqual(["a"]);
  });
});
