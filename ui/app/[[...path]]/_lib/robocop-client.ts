// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export type Event = {
  event_id: string;
  conversation_id: string;
  type: string;
  sender: string;
  created_at: string;
  content: { parts?: { text?: string }[]; status?: string };
};

type Envelope<T> = { id: string; ok: boolean; result?: T; error?: { code: string; message?: string } };
type StreamHello = { connection_id: string };

export class RoboCoPClient {
  private connectionID = "";
  private controller?: AbortController;

  constructor(private readonly tokenSource: string | (() => Promise<string>), private readonly onEvents: (events: Event[]) => void) {}

  private async token() {
    return typeof this.tokenSource === "string" ? this.tokenSource : this.tokenSource();
  }

  async connect() {
    this.controller = new AbortController();
    const token = await this.token();
    const response = await fetch("/robocop/v1/stream", {
      headers: { Authorization: `Bearer ${token}`, Accept: "text/event-stream" },
      signal: this.controller.signal,
    });
    if (!response.ok || !response.body) throw new Error(`RoboCoP stream: ${response.status} ${response.statusText}`);
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let pending = "";
    let first = true;
    while (!this.controller.signal.aborted) {
      const { value, done } = await reader.read();
      if (done) break;
      pending += decoder.decode(value, { stream: true });
      let boundary: number;
      while ((boundary = pending.indexOf("\n\n")) >= 0) {
        const block = pending.slice(0, boundary).replace(/\r/g, "");
        pending = pending.slice(boundary + 2);
        const data = block.split("\n").filter((line) => line.startsWith("data:")).map((line) => line.slice(5).trimStart()).join("\n");
        if (!data) continue;
        if (first) {
          const hello = JSON.parse(data) as StreamHello;
          this.connectionID = hello.connection_id;
          first = false;
          continue;
        }
        const envelope = JSON.parse(data) as { push?: string; body?: { frames?: { event: Event }[] } };
        if (envelope.push === "frames" && envelope.body?.frames) this.onEvents(envelope.body.frames.map((frame) => frame.event));
      }
    }
    if (!this.controller.signal.aborted) throw new Error("RoboCoP stream ended");
  }

  async ready() {
    for (let attempt = 0; attempt < 100 && !this.connectionID; attempt++) await new Promise((resolve) => setTimeout(resolve, 20));
    if (!this.connectionID) throw new Error("RoboCoP stream did not provide a connection ID");
  }

  async request<T>(op: string, body: unknown): Promise<T> {
    await this.ready();
    const token = await this.token();
    const id = crypto.randomUUID();
    const response = await fetch("/robocop/v1/rpc", {
      method: "POST",
      headers: {
        Authorization: `Bearer ${token}`,
        "Content-Type": "application/json",
        "Robotelos-Connection": this.connectionID,
      },
      body: JSON.stringify({ id, op, body }),
    });
    if (!response.ok) throw new Error(`RoboCoP request: ${response.status} ${await response.text()}`);
    const envelope = await response.json() as Envelope<T>;
    if (!envelope.ok) throw new Error(envelope.error?.message ?? envelope.error?.code ?? "RoboCoP request failed");
    if (envelope.result === undefined) throw new Error("RoboCoP returned an empty result");
    return envelope.result;
  }

  close() { this.controller?.abort(); }
}

export function commandID() { return crypto.randomUUID(); }
