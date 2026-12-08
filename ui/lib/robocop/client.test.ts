// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from "vitest";

import { CommandRefused, RoboCoPClient } from "./client";
import type { Envelope, Event, Frame, Receipt, Snapshot } from "./types";

const cursor = (sequence: number) => ({ projection_id: "p", epoch: "e", sequence });
const message = (id: string, text: string, sender = "par_agent"): Event => ({ event_id: id, conversation_id: "conv_1", type: "robotelos.message", sender, created_at: "t", content: { parts: [{ text }] } });
const choice = (version: number, status: string): Event => ({
  event_id: `ev_obl_${version}`, conversation_id: "conv_1", type: "robotelos.obligation", sender: "par_agent", created_at: "t", state_key: "obl_1",
  content: { kind: "choice", version, status, raised_by: "par_agent", responders: ["par_me"], prompt: [{ text: "Tea or coffee?" }], options: [{ id: "tea", label: "Tea" }, { id: "coffee", label: "Coffee" }] },
});
const snapshot = (sequence: number, timeline: Event[], state: Event[] = []): Snapshot => ({ type: "snapshot", cursor: cursor(sequence), conversation_version: 1, state, timeline: { events: timeline } });
const frame = (sequence: number, event: Event): Frame => ({ type: "frame", cursor: cursor(sequence), event });
const receipt = (disposition = "ACCEPTED", extra: Partial<Receipt> = {}): Receipt => ({ receipt_id: "r", command_id: "c", disposition, ...extra });

type Call = { op: string; body: any; connection: string };

/** FakeServer is the HTTP+SSE binding of a RoboCoP server, as far as the client uses it. */
class FakeServer {
  calls: Call[] = [];
  streams: { id: string; ctl: ReadableStreamDefaultController<Uint8Array> }[] = [];
  handlers = new Map<string, (body: any) => unknown>();
  tokens: string[] = [];
  private enc = new TextEncoder();

  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = String(input);
    this.tokens.push(String((init?.headers as Record<string, string>)?.Authorization));
    if (url.endsWith("/v1/stream")) {
      const id = `cn_${this.streams.length + 1}`;
      let ctl!: ReadableStreamDefaultController<Uint8Array>;
      const body = new ReadableStream<Uint8Array>({ start: (c) => { ctl = c; } });
      this.streams.push({ id, ctl });
      ctl.enqueue(this.enc.encode(`event: connection\ndata: {"connection_id":"${id}"}\n\n`));
      init?.signal?.addEventListener("abort", () => { try { ctl.close(); } catch { /* closed already */ } });
      return new Response(body, { status: 200, headers: { "Content-Type": "text/event-stream" } });
    }
    const env = JSON.parse(String(init?.body)) as { id: string; op: string; body: unknown };
    const connection = String((init?.headers as Record<string, string>)["Robotelos-Connection"]);
    this.calls.push({ op: env.op, body: env.body, connection });
    const handler = this.handlers.get(env.op);
    const result = handler ? handler(env.body) : {};
    if (result instanceof Error) return Response.json({ id: env.id, ok: false, error: { code: result.message } });
    return Response.json({ id: env.id, ok: true, result });
  };

  push(streamIndex: number, envelope: Envelope): void {
    this.streams[streamIndex]!.ctl.enqueue(this.enc.encode(`data: ${JSON.stringify(envelope)}\n\n`));
  }
  pushFrames(streamIndex: number, frames: Frame[]): void {
    this.push(streamIndex, { push: "frames", body: { conversation_id: "conv_1", frames } });
  }
  dropStream(streamIndex: number): void {
    try {
      this.streams[streamIndex]!.ctl.close();
    } catch {
      /* the client closed it already */
    }
  }
  ops(op: string): Call[] {
    return this.calls.filter((c) => c.op === op);
  }
}

const settle = () => new Promise((r) => setTimeout(r, 20));
async function until(what: string, ok: () => boolean): Promise<void> {
  for (let i = 0; i < 200; i++) {
    if (ok()) return;
    await new Promise((r) => setTimeout(r, 5));
  }
  throw new Error(`timed out waiting for ${what}`);
}

function setup(opts: { capabilities?: any } = {}) {
  const server = new FakeServer();
  server.handlers.set("initialize", () => ({ protocol_version: "1", principal: "par_me", capabilities: {} }));
  server.handlers.set("command", () => receipt());
  server.handlers.set("subscribe", () => ({ snapshot: snapshot(2, [message("m1", "hi", "par_me"), message("m2", "You said: hi")], [choice(1, "open")]), up_to_date: true }));
  const client = new RoboCoPClient({ token: async () => "tok", fetch: server.fetch as typeof fetch, retryMs: 5, maxRetryMs: 10, ...opts });
  return { server, client };
}

const clients: RoboCoPClient[] = [];
afterEach(() => { for (const c of clients.splice(0)) c.close(); });
const started = async (opts: Parameters<typeof setup>[0] = {}) => {
  const s = setup(opts);
  clients.push(s.client);
  await s.client.start();
  return s;
};

describe("RoboCoPClient", () => {
  it("opens the stream, waits for the connection id and initializes as a web client with its capabilities", async () => {
    const { server, client } = setup({ capabilities: { ui: { surfaces: [{ format: "a2ui", versions: ["1.0"] }] } } });
    clients.push(client);
    const init = await client.start();
    expect(init.principal).toBe("par_me");
    expect(client.me).toBe("par_me");
    expect(client.connection).toBe("open");
    const call = server.ops("initialize")[0]!;
    expect(call.connection).toBe("cn_1");
    expect(call.body).toMatchObject({ protocol_versions: ["1"], client: { name: "robotelos-ui", kind: "web" }, capabilities: { ui: { surfaces: [{ format: "a2ui" }] } } });
    expect(server.tokens.every((t) => t === "Bearer tok")).toBe(true);
  });

  it("a page that renders nothing says so with an empty list, and a page that says nothing sends no capabilities", async () => {
    const none = await started({ capabilities: { ui: { surfaces: [] } } });
    expect(none.server.ops("initialize")[0]!.body.capabilities).toEqual({ ui: { surfaces: [] } });
    const silent = await started();
    expect("capabilities" in silent.server.ops("initialize")[0]!.body).toBe(false);
  });

  it("a failed start is an error and leaves the client closed", async () => {
    const server = new FakeServer();
    server.handlers.set("initialize", () => new Error("unsupported_version"));
    const client = new RoboCoPClient({ token: async () => "t", fetch: server.fetch as typeof fetch });
    await expect(client.start()).rejects.toThrow("unsupported_version");
    expect(client.connection).toBe("closed");
  });

  it("follows a conversation from its snapshot and applies pushed frames", async () => {
    const { server, client } = await started();
    let changes = 0;
    client.onChange(() => { changes++; });
    await client.follow("conv_1");
    expect(server.ops("subscribe")[0]!.body).toEqual({ conversation_id: "conv_1" });
    expect(client.conversation("conv_1")!.messages.map((m) => [m.mine, m.text])).toEqual([[true, "hi"], [false, "You said: hi"]]);
    expect(client.conversation("conv_1")!.obligations[0]).toMatchObject({ id: "obl_1", open: true });

    server.pushFrames(0, [frame(3, message("m3", "more"))]);
    await until("the frame", () => client.conversation("conv_1")!.messages.length === 3);
    expect(changes).toBeGreaterThan(0);
    expect(client.conversation("other")).toBeNull();
  });

  it("keeps the frames that arrive before the answer to subscribe and applies them after it", async () => {
    const { server, client } = setup();
    clients.push(client);
    await client.start();
    server.handlers.set("subscribe", () => {
      server.pushFrames(0, [frame(3, message("m3", "early"))]); // on the stream, before the POST returns
      return { snapshot: snapshot(2, [message("m1", "hi")]) };
    });
    await client.follow("conv_1");
    await until("the early frame", () => client.conversation("conv_1")!.messages.length === 2);
    expect(client.conversation("conv_1")!.messages.map((m) => m.text)).toEqual(["hi", "early"]);
  });

  it("rebuilds the view from a snapshot after a gap", async () => {
    const { server, client } = await started();
    await client.follow("conv_1");
    server.handlers.set("subscribe", () => ({ snapshot: snapshot(9, [message("m9", "rebuilt")]) }));
    server.pushFrames(0, [frame(7, message("m7", "skipped ahead"))]);
    await until("the second subscribe", () => server.ops("subscribe").length === 2);
    await until("the rebuilt view", () => client.conversation("conv_1")?.messages[0]?.text === "rebuilt");
    expect(server.ops("subscribe")[1]!.body).toEqual({ conversation_id: "conv_1" }); // no cursor: a fresh snapshot
  });

  it("rebuilds the view when the server says a snapshot is required", async () => {
    const { server, client } = await started();
    await client.follow("conv_1");
    server.handlers.set("subscribe", () => ({ snapshot: snapshot(5, [message("m5", "new state")]) }));
    server.push(0, { push: "resnapshot_required", body: { conversation_id: "conv_1", reason: "capabilities_changed" } });
    await until("the new state", () => client.conversation("conv_1")?.messages[0]?.text === "new state");
  });

  it("reconnects after the stream ends, initializes again and resumes from the cursor", async () => {
    const { server, client } = await started();
    await client.follow("conv_1");
    server.handlers.set("subscribe", (b) => ({ resumed: true, cursor: cursor(2), up_to_date: true, echo: b }));
    server.dropStream(0);
    await until("the new connection", () => client.connection === "open" && server.streams.length === 2);
    await until("the resume", () => server.ops("subscribe").length === 2);
    expect(server.ops("initialize")).toHaveLength(2);
    expect(server.ops("initialize")[1]!.connection).toBe("cn_2");
    expect(server.ops("subscribe")[1]!.body).toEqual({ conversation_id: "conv_1", cursor: cursor(2) });
    expect(client.conversation("conv_1")!.messages).toHaveLength(2); // the view was kept
    server.pushFrames(1, [frame(3, message("m3", "after the reconnect"))]);
    await until("a frame on the new stream", () => client.conversation("conv_1")!.messages.length === 3);
  });

  it("creates a conversation with the agent and returns its id", async () => {
    const { server, client } = await started();
    server.handlers.set("command", () => receipt("ACCEPTED", { conversation_id: "conv_77" }));
    expect(await client.createConversation("mock", "Playground")).toBe("conv_77");
    const cmd = server.ops("command")[0]!.body;
    expect(cmd).toMatchObject({ type: "robotelos.create_conversation", content: { kind: "direct", title: "Playground", participants: [{ agent_id: "mock" }] } });
    expect(cmd.command_id).toMatch(/^cmd_/);
  });

  it("sends a text message, and a retry with the same command id is the same command", async () => {
    const { server, client } = await started();
    await client.send("conv_1", "hello", "cmd_fixed");
    await client.send("conv_1", "hello", "cmd_fixed");
    const [a, b] = server.ops("command").map((c) => c.body);
    expect(a).toEqual({ type: "robotelos.submit_message", conversation_id: "conv_1", content: { parts: [{ text: "hello" }] }, command_id: "cmd_fixed" });
    expect(b).toEqual(a);
  });

  it("a refused command is an error that carries the receipt", async () => {
    const { server, client } = await started();
    server.handlers.set("command", () => receipt("REJECTED", { error: { code: "not_participant", message: "you are not in this conversation" } }));
    const err = await client.send("conv_1", "x").catch((e) => e);
    expect(err).toBeInstanceOf(CommandRefused);
    expect(err.message).toBe("you are not in this conversation");
    expect(err.stale).toBe(false);
  });

  it("answers a choice against the version it saw, and an answer that came too late is stale", async () => {
    const { server, client } = await started();
    await client.follow("conv_1");
    await client.choose("conv_1", "obl_1", "coffee");
    expect(server.ops("command")[0]!.body).toMatchObject({
      type: "robotelos.answer_obligation", conversation_id: "conv_1",
      target: { obligation_id: "obl_1", expected_version: 1 },
      content: { answer: { kind: "select", option_id: "coffee" } },
    });
    server.handlers.set("command", () => receipt("STALE"));
    const err = await client.choose("conv_1", "obl_1", "tea").catch((e) => e);
    expect(err).toBeInstanceOf(CommandRefused);
    expect(err.stale).toBe(true);
    await expect(client.choose("conv_1", "nope", "tea")).rejects.toThrow("not in the view");
  });

  it("approves and rejects an approval with the right answer kind", async () => {
    const { server, client } = await started();
    await client.follow("conv_1");
    await client.decide("conv_1", "obl_1", true);
    await client.decide("conv_1", "obl_1", false);
    expect(server.ops("command").map((c) => c.body.content.answer.kind)).toEqual(["approve", "reject"]);
  });

  it("reports changed capabilities and reports them again after a reconnect", async () => {
    const { server, client } = await started({ capabilities: { ui: { surfaces: [] } } });
    const next = { ui: { surfaces: [{ format: "a2ui", versions: ["1.0"] }] } };
    await client.updateCapabilities(next);
    expect(server.ops("update_capabilities")[0]!.body).toEqual({ capabilities: next });
    server.dropStream(0);
    await until("the reconnect", () => server.ops("initialize").length === 2);
    expect(server.ops("initialize")[1]!.body.capabilities).toEqual(next);
  });

  it("stops reconnecting after close", async () => {
    const { server, client } = await started();
    client.close();
    server.dropStream(0);
    await settle();
    expect(server.streams).toHaveLength(1);
    expect(client.connection).toBe("closed");
  });
});
