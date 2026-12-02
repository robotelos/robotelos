// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** One server sent event: its name (empty for an unnamed one) and its data. */
export type SseEvent = { event: string; data: string };

/**
 * SseParser turns the chunks of an event stream into events. A chunk may end anywhere, also inside a
 * multi byte character; comment lines (": ping") are skipped.
 */
export class SseParser {
  private pending = "";
  private readonly decoder = new TextDecoder();

  push(chunk: Uint8Array | string): SseEvent[] {
    this.pending += typeof chunk === "string" ? chunk : this.decoder.decode(chunk, { stream: true });
    this.pending = this.pending.replace(/\r\n?/g, "\n");
    const out: SseEvent[] = [];
    let boundary: number;
    while ((boundary = this.pending.indexOf("\n\n")) >= 0) {
      const block = this.pending.slice(0, boundary);
      this.pending = this.pending.slice(boundary + 2);
      let event = "";
      const data: string[] = [];
      for (const line of block.split("\n")) {
        if (line === "" || line.startsWith(":")) continue;
        const colon = line.indexOf(":");
        const field = colon < 0 ? line : line.slice(0, colon);
        const value = colon < 0 ? "" : line.slice(colon + 1).replace(/^ /, "");
        if (field === "event") event = value;
        else if (field === "data") data.push(value);
      }
      if (data.length > 0) out.push({ event, data: data.join("\n") });
    }
    return out;
  }
}
