// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { SseParser } from "./sse";

describe("SseParser", () => {
  it("reads a named event and an unnamed one", () => {
    const p = new SseParser();
    expect(p.push('event: connection\ndata: {"connection_id":"cn_1"}\n\ndata: {"push":"frames"}\n\n')).toEqual([
      { event: "connection", data: '{"connection_id":"cn_1"}' },
      { event: "", data: '{"push":"frames"}' },
    ]);
  });

  it("waits for the end of an event that arrives in pieces, also inside a character", () => {
    const p = new SseParser();
    const bytes = new TextEncoder().encode("data: {\"t\":\"é\"}\n\n");
    const cut = bytes.indexOf(0xc3) + 1; // between the two bytes of é
    expect(p.push(bytes.slice(0, cut))).toEqual([]);
    expect(p.push(bytes.slice(cut))).toEqual([{ event: "", data: '{"t":"é"}' }]);
  });

  it("skips pings and joins several data lines", () => {
    const p = new SseParser();
    expect(p.push(": ping\n\n")).toEqual([]);
    expect(p.push("data: a\ndata: b\n\n")).toEqual([{ event: "", data: "a\nb" }]);
  });

  it("accepts CRLF line ends", () => {
    expect(new SseParser().push("data: x\r\n\r\n")).toEqual([{ event: "", data: "x" }]);
  });
});
