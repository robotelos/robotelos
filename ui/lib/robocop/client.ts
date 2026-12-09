// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { project, type ConversationProjection } from "./projection";
import { SseParser } from "./sse";
import {
  ACCEPTED, CMD_ANSWER_OBLIGATION, CMD_CREATE_CONVERSATION, CMD_SUBMIT_MESSAGE, PROTOCOL_VERSION,
  type ClientCapabilities, type Command, type Envelope, type Frame, type InitializeResult, type Receipt, type SubscribeResult, type WireError,
} from "./types";
import { GapError, View } from "./view";

/** CommandRefused: the server did not accept a command. `stale` is an answer to an obligation that was answered already. */
export class CommandRefused extends Error {
  constructor(readonly receipt: Receipt) {
    super(receipt.error?.message ?? `command ${receipt.disposition.toLowerCase()}`);
    this.name = "CommandRefused";
  }
  get stale(): boolean {
    return this.receipt.disposition === "STALE";
  }
}

/** ProtocolError: the server answered a request with an error. */
export class ProtocolError extends Error {
  constructor(readonly wire: WireError) {
    super(wire.message ?? wire.code);
    this.name = "ProtocolError";
  }
}

export type ConnectionState = "idle" | "connecting" | "open" | "reconnecting" | "closed";

export type ClientOptions = {
  /** The path the protocol server is reached at, without a trailing slash. The UI proxies /robocop to it. */
  baseUrl?: string;
  /** Called for each request, so a renewed token is used without reconnecting. */
  token: () => Promise<string>;
  fetch?: typeof fetch;
  name?: string;
  kind?: string;
  /** What this page renders. Without it the server sends everything (the default). */
  capabilities?: ClientCapabilities;
  /** The wait before the first reconnect; it doubles up to `maxRetryMs`. */
  retryMs?: number;
  maxRetryMs?: number;
};

type Entry = { view: View; buffered: Frame[]; subscribed: boolean };

/**
 * RoboCoPClient speaks the Robotelos Conversation Protocol over HTTP and server sent events (GET /v1/stream, POST /v1/rpc),
 * as the Go client does: one connection, a view per conversation kept from snapshots and frames, resume from the
 * cursor after a dropped stream, a rebuild after a gap. It never decides what a message means; it keeps the journal.
 */
export class RoboCoPClient {
  private readonly base: string;
  private readonly fetchImpl: typeof fetch;
  private connectionId = "";
  private abort?: AbortController;
  private state: ConnectionState = "idle";
  private readonly entries = new Map<string, Entry>();
  private readonly listeners = new Set<() => void>();
  private principal = "";
  private wantClosed = false;
  private refresh?: ReturnType<typeof setTimeout>;
  private caps: ClientCapabilities | undefined;

  constructor(private readonly opts: ClientOptions) {
    this.base = (opts.baseUrl ?? "/robocop").replace(/\/+$/, "");
    this.fetchImpl = opts.fetch ?? ((...a) => fetch(...a));
    this.caps = opts.capabilities;
  }

  get connection(): ConnectionState {
    return this.state;
  }

  /** me is the participant id of the person, known after start(). */
  get me(): string {
    return this.principal;
  }

  /** onChange is called after every change of a view or of the connection state. It returns the function that stops it. */
  onChange(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private notify(): void {
    for (const fn of this.listeners) fn();
  }

  /** start opens the stream and initializes. It fails if the first attempt fails; after that, a lost stream is reconnected on its own. */
  async start(): Promise<InitializeResult> {
    if (this.state !== "idle") throw new Error("the client was started already");
    this.state = "connecting";
    this.notify();
    try {
      return await this.connectOnce();
    } catch (e) {
      this.state = "closed";
      this.notify();
      throw e;
    }
  }

  close(): void {
    this.wantClosed = true;
    clearTimeout(this.refresh);
    this.abort?.abort();
    this.state = "closed";
    this.notify();
  }

  // --- connection ---------------------------------------------------------------------------------------------

  private async connectOnce(): Promise<InitializeResult> {
    const controller = new AbortController();
    this.abort = controller;
    const response = await this.fetchImpl(`${this.base}/v1/stream`, {
      headers: { Authorization: `Bearer ${await this.opts.token()}`, Accept: "text/event-stream" },
      signal: controller.signal,
      cache: "no-store",
    });
    if (!response.ok || !response.body) throw new Error(`RoboCoP stream: ${response.status} ${response.statusText}`);
    let hello!: (id: string) => void;
    const connected = new Promise<string>((resolve, reject) => {
      hello = resolve;
      controller.signal.addEventListener("abort", () => reject(new Error("the stream was closed")), { once: true });
    });
    void this.readStream(response.body, controller, hello);
    this.connectionId = await connected;

    const init = await this.rpc<InitializeResult>("initialize", {
      protocol_versions: [PROTOCOL_VERSION],
      client: { name: this.opts.name ?? "robotelos-ui", kind: this.opts.kind ?? "web" },
      ...(this.caps ? { capabilities: this.caps } : {}),
    });
    this.principal = init.principal;
    this.state = "open";
    this.scheduleRefresh(init.session_expires_at);
    this.notify();
    return init;
  }

  private async readStream(body: ReadableStream<Uint8Array>, controller: AbortController, hello: (id: string) => void): Promise<void> {
    const parser = new SseParser();
    const reader = body.getReader();
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        for (const ev of parser.push(value)) {
          if (ev.event === "connection") hello((JSON.parse(ev.data) as { connection_id: string }).connection_id);
          else this.onPush(JSON.parse(ev.data) as Envelope);
        }
      }
    } catch {
      // an aborted or broken stream ends the loop; the reconnect below decides what to do
    }
    if (!controller.signal.aborted) void this.reconnect();
  }

  private async reconnect(): Promise<void> {
    if (this.wantClosed) return;
    this.state = "reconnecting";
    this.connectionId = "";
    this.notify();
    let wait = this.opts.retryMs ?? 500;
    while (!this.wantClosed) {
      try {
        await this.connectOnce();
        for (const [id, entry] of this.entries) if (entry.subscribed) await this.subscribe(id, entry);
        this.notify();
        return;
      } catch {
        await new Promise((r) => setTimeout(r, wait));
        wait = Math.min(wait * 2, this.opts.maxRetryMs ?? 10_000);
      }
    }
  }

  private scheduleRefresh(expiresAt?: string): void {
    clearTimeout(this.refresh);
    if (!expiresAt) return;
    const delay = Math.max(1000, Date.parse(expiresAt) - Date.now() - 60_000);
    this.refresh = setTimeout(async () => {
      try {
        const res = await this.rpc<{ session_expires_at?: string }>("refresh_auth", { token: await this.opts.token() });
        this.scheduleRefresh(res.session_expires_at);
      } catch {
        // an expired connection ends and is reconnected with a fresh token
      }
    }, delay);
  }

  private async rpc<T>(op: string, body: unknown): Promise<T> {
    const id = crypto.randomUUID();
    const response = await this.fetchImpl(`${this.base}/v1/rpc`, {
      method: "POST",
      headers: { Authorization: `Bearer ${await this.opts.token()}`, "Content-Type": "application/json", "Robotelos-Connection": this.connectionId },
      body: JSON.stringify({ id, op, body }),
      cache: "no-store",
    });
    if (!response.ok) throw new Error(`RoboCoP ${op}: ${response.status} ${(await response.text()).trim()}`);
    const env = (await response.json()) as Envelope;
    if (env.ok === false || env.error) throw new ProtocolError(env.error ?? { code: "internal" });
    return env.result as T;
  }

  // --- pushes -------------------------------------------------------------------------------------------------

  private onPush(env: Envelope): void {
    const body = env.body as { conversation_id?: string; frames?: Frame[] } | undefined;
    const id = body?.conversation_id;
    const entry = id ? this.entries.get(id) : undefined;
    if (!id || !entry) return;
    if (env.push === "frames" && body?.frames) {
      if (!entry.view.loaded) {
        entry.buffered.push(...body.frames); // the answer to subscribe comes on another channel and may be later
        return;
      }
      this.applyFrames(id, entry, body.frames);
    } else if (env.push === "resnapshot_required") {
      void this.subscribe(id, entry, true);
    }
  }

  private applyFrames(id: string, entry: Entry, frames: Frame[]): void {
    try {
      let changed = false;
      for (const f of frames) changed = entry.view.applyFrame(f) || changed;
      if (changed) this.notify();
    } catch (e) {
      if (e instanceof GapError) void this.subscribe(id, entry, true);
      else throw e;
    }
  }

  // --- conversations ------------------------------------------------------------------------------------------

  private async subscribe(id: string, entry: Entry, fresh = false): Promise<void> {
    if (fresh) entry.view = new View();
    const resume = entry.view.loaded ? { cursor: entry.view.cursor } : {};
    const res = await this.rpc<SubscribeResult>("subscribe", { conversation_id: id, ...resume });
    if (res.snapshot) entry.view.applySnapshot(res.snapshot);
    else if (res.resumed && res.cursor) entry.view.applyResume(res.cursor);
    entry.subscribed = true;
    const buffered = entry.buffered.splice(0);
    this.applyFrames(id, entry, buffered);
    this.notify();
  }

  /** follow subscribes to a conversation and keeps its view; a second call for the same conversation returns at once. */
  async follow(conversationId: string): Promise<void> {
    let entry = this.entries.get(conversationId);
    if (entry?.subscribed) return;
    entry ??= { view: new View(), buffered: [], subscribed: false };
    this.entries.set(conversationId, entry);
    await this.subscribe(conversationId, entry);
  }

  unfollow(conversationId: string): void {
    this.entries.delete(conversationId);
    void this.rpc("unsubscribe", { conversation_id: conversationId }).catch(() => undefined);
  }

  /** conversation is what a page shows of a followed conversation, as of now; null for one that is not followed. */
  conversation(conversationId: string): ConversationProjection | null {
    const entry = this.entries.get(conversationId);
    return entry?.view.loaded ? project(entry.view, this.principal) : null;
  }

  // --- commands -----------------------------------------------------------------------------------------------

  private async command(cmd: Omit<Command, "command_id">, commandId = `cmd_${crypto.randomUUID()}`): Promise<Receipt> {
    const receipt = await this.rpc<Receipt>("command", { ...cmd, command_id: commandId });
    if (receipt.disposition !== ACCEPTED) throw new CommandRefused(receipt);
    return receipt;
  }

  /** createConversation starts a direct conversation with an agent and returns its id. */
  async createConversation(agentId: string, title: string): Promise<string> {
    const receipt = await this.command({ type: CMD_CREATE_CONVERSATION, content: { kind: "direct", title, participants: [{ agent_id: agentId }] } });
    if (!receipt.conversation_id) throw new Error("the server did not name the conversation");
    return receipt.conversation_id;
  }

  /** send posts a text message. A retry with the same command id is not posted twice. */
  send(conversationId: string, text: string, commandId?: string): Promise<Receipt> {
    return this.command({ type: CMD_SUBMIT_MESSAGE, conversation_id: conversationId, content: { parts: [{ text }] } }, commandId);
  }

  /** choose answers an open choice by tapping one of its options. Answering one that is answered already is a refusal with `stale`. */
  choose(conversationId: string, obligationId: string, optionId: string): Promise<Receipt> {
    const o = this.conversation(conversationId)?.obligations.find((x) => x.id === obligationId);
    if (!o) return Promise.reject(new Error(`the obligation ${obligationId} is not in the view`));
    return this.command({
      type: CMD_ANSWER_OBLIGATION, conversation_id: conversationId,
      target: { obligation_id: obligationId, expected_version: o.version },
      content: { answer: { kind: "select", option_id: optionId } },
    });
  }

  /** decide approves or rejects an open approval. */
  decide(conversationId: string, obligationId: string, approve: boolean): Promise<Receipt> {
    const o = this.conversation(conversationId)?.obligations.find((x) => x.id === obligationId);
    if (!o) return Promise.reject(new Error(`the obligation ${obligationId} is not in the view`));
    return this.command({
      type: CMD_ANSWER_OBLIGATION, conversation_id: conversationId,
      target: { obligation_id: obligationId, expected_version: o.version },
      content: { answer: { kind: approve ? "approve" : "reject" } },
    });
  }

  /**
   * updateCapabilities tells the server what this page renders now (the person opened a view that can draw widgets, or
   * left it). The server may ask for a rebuild of the views, which follows on its own.
   */
  async updateCapabilities(capabilities: ClientCapabilities): Promise<void> {
    this.caps = capabilities; // a reconnect reports what the page renders now
    await this.rpc("update_capabilities", { capabilities });
  }
}
