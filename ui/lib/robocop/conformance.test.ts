// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createHmac } from "node:crypto";
import { readFileSync } from "node:fs";

import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { proxyRoboCoPRequest } from "../robocop-proxy";
import { buildTree, commandOf } from "./a2ui";
import { CommandRefused, RoboCoPClient } from "./client";

// The TypeScript client against the real gateway (the data plane in its gateway role, with the mock agent), through the real
// /robocop proxy. The gateway takes the tokens of the control plane: HS256 with the secret of a file, an issuer and an audience.
// This is the contract test of the client: initialize, create, follow, send, a choice, a stale answer.
//
// It used to build and start protocol/cmd/robotelos-protocol-server, an in-memory server that is no longer in the repository.
// The gateway needs PostgreSQL, so the suite runs against the one scripts/ui-e2e.ps1 starts (set ROBOTELOS_E2E_CONFORMANCE=1
// for that script to run this file) and is skipped, with the reason in its name, when there is none.
// TODO: a protocol server that starts without PostgreSQL (in memory, mock agent, the control plane's tokens) would let this
// suite run with `pnpm test` alone again.
const secretFile = process.env.ROBOTELOS_E2E_PROTOCOL_JWT_SECRET_FILE;
const port = process.env.ROBOTELOS_E2E_PROTOCOL_PORT;
const haveGateway = Boolean(secretFile && port);
const issuer = process.env.ROBOTELOS_E2E_PROTOCOL_JWT_ISSUER ?? "robotelos-control";
const audience = process.env.ROBOTELOS_E2E_PROTOCOL_JWT_AUDIENCE ?? "robotelos-gateway";
// The gateway accepts only a token for its environment and fleet (scripts/ui-e2e.ps1 sets both).
const environment = process.env.ROBOTELOS_E2E_PROTOCOL_ENVIRONMENT ?? "dev";
const fleetId = process.env.ROBOTELOS_E2E_PROTOCOL_FLEET_ID ?? "00000000-0000-4000-8000-00000000e2e0";

const b64 = (v: unknown) => Buffer.from(JSON.stringify(v)).toString("base64url");
let secret = "";
function token(sub: string, account = "acct_conf"): string {
  const iat = Math.floor(Date.now() / 1000);
  const signing = `${b64({ alg: "HS256", typ: "JWT" })}.${b64({ iss: issuer, aud: `${audience}:${environment}:${fleetId}`, sub, account, name: sub, iat, exp: iat + 3600 })}`;
  return `${signing}.${createHmac("sha256", secret).update(signing).digest("base64url")}`;
}

let proxyFetch: typeof fetch;

beforeAll(() => {
  if (!haveGateway) return;
  secret = readFileSync(secretFile!, "utf8").trim(); // the control plane and the gateway trim the file too
  // The client is given the proxy as its network: what it asks for goes through proxyRoboCoPRequest to the gateway.
  proxyFetch = ((input: RequestInfo | URL, init?: RequestInit) => proxyRoboCoPRequest(new Request(new URL(String(input), "http://ui.test"), init), fetch, { ROBOTELOS_PROTOCOL_URL: `http://127.0.0.1:${port}` })) as typeof fetch;
});

const until = async (what: string, ok: () => boolean, ms = 10_000) => {
  const end = Date.now() + ms;
  while (!ok()) {
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 20));
  }
};

describe.skipIf(!haveGateway)(`RoboCoPClient against the gateway${haveGateway ? "" : " (skipped: needs the gateway of scripts/ui-e2e.ps1, run it with ROBOTELOS_E2E_CONFORMANCE=1)"}`, () => {
  const clients: RoboCoPClient[] = [];
  afterAll(() => clients.forEach((c) => c.close()));
  const connect = async (sub: string, caps = { ui: { surfaces: [{ format: "a2ui", versions: ["1.0"] }] } }) => {
    const c = new RoboCoPClient({ token: async () => token(sub), fetch: proxyFetch, capabilities: caps, name: "conformance" });
    clients.push(c);
    await c.start();
    return c;
  };

  it("initializes with a control plane token and learns who the person is", async () => {
    const c = await connect("par_alice");
    expect(c.me).toBe("par_alice");
    expect(c.connection).toBe("open");
  });

  it("is refused with a token that is not the control plane's", async () => {
    const c = new RoboCoPClient({ token: async () => "demo-alice", fetch: proxyFetch });
    await expect(c.start()).rejects.toThrow(/401/);
  });

  it("creates a conversation with the mock agent, sends a message and receives the answer", async () => {
    const c = await connect("par_alice");
    const id = await c.createConversation("mock", "Conformance");
    await c.follow(id);
    await c.send(id, "hello");
    await until("the agent's answer", () => c.conversation(id)!.messages.some((m) => !m.mine && m.text === "You said: hello"));
    const mine = c.conversation(id)!.messages.find((m) => m.mine);
    expect(mine?.text).toBe("hello");
  });

  it("shows a choice as a surface the page can draw, answers it by tap as ui, and calls a second answer stale", async () => {
    const c = await connect("par_alice");
    const id = await c.createConversation("mock", "Choice");
    await c.follow(id);
    await c.send(id, "pick tea,coffee,water");
    await until("the open choice", () => c.conversation(id)!.obligations.some((o) => o.open) && c.conversation(id)!.surfaces.length > 0);

    const view = c.conversation(id)!;
    const obligation = view.obligations[0]!;
    expect(obligation).toMatchObject({ kind: "choice", open: true });
    expect(obligation.options.map((o) => o.id)).toEqual(["tea", "coffee", "water"]);

    // The surface carries one button per option, and each button's action is the answer that the page would send.
    const tree = buildTree(view.surfaces[0]!.messages)!;
    const commands: unknown[] = [];
    const walk = (n: typeof tree): void => { commands.push(commandOf(n.action)); n.children.forEach(walk); };
    walk(tree);
    expect(commands.filter(Boolean)).toEqual(["tea", "coffee", "water"].map((optionId) => ({ kind: "choose", obligationId: obligation.id, optionId })));

    await c.choose(id, obligation.id, "coffee");
    await until("the answer", () => c.conversation(id)!.obligations[0]!.status === "answered");
    expect(c.conversation(id)!.obligations[0]).toMatchObject({ selected: "coffee", source: "ui", open: false });
    // The surface was revised: the buttons are gone, the answer is shown.
    await until("the revised surface", () => !JSON.stringify(c.conversation(id)!.surfaces[0]!.messages).includes('"Button"'));

    const stale = await c.choose(id, obligation.id, "tea").catch((e) => e);
    expect(stale).toBeInstanceOf(CommandRefused);
  });

  it("opens a conversation again from a second connection and sees the same journal", async () => {
    const a = await connect("par_alice");
    const id = await a.createConversation("mock", "Twice");
    await a.follow(id);
    await a.send(id, "first");
    await until("the answer", () => a.conversation(id)!.messages.length === 2);

    const again = await connect("par_alice"); // the page after a reload: a new connection, no cursor
    await again.follow(id);
    expect(again.conversation(id)!.messages.map((m) => m.text)).toEqual(["first", "You said: first"]);
  });

  it("does not let another person follow the conversation", async () => {
    const alice = await connect("par_alice");
    const id = await alice.createConversation("mock", "Private");
    const bob = await connect("par_bob");
    await expect(bob.follow(id)).rejects.toThrow(/unknown_conversation|not_participant|unknown/);
  });
});
