# SDK strategy

> Status: TARGET | 2026-11-25 | Built: the Client SDK (`protocol/client/robotelos`), the Test SDK (`protocol/protocoltest`), the Conformance SDK (`protocol/conformance`) and `server.TextAgent`; the exported names below were read in the code at commit `e286e104`, no test was run. Not built: client conformance for other languages. `agent-sdk` is not a supported surface; `execution-sdk` was removed on 2026-11-27.

Status when written (2026-11-13): proposal. Steps 2 to 4 of the order of work have been built since; step 5 was removed on 2026-11-25 (owner decision, see "Code authoring").

Robotelos is open source, so the packages people import are part of the product. This document names the SDKs of the conversation protocol, who each one is for and the rules they follow. It is not the place where an agent is defined: an agent is defined as data through the Control Plane, which [`robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md`](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) describes.

## Which "SDK" is which

| Name | Where | State (verified 2026-11-25) |
| --- | --- | --- |
| Client SDK | `protocol/client/robotelos` on top of `protocol/client` and `protocol/client/dial` | Built |
| Server SDK | `protocol/server` (`server.New`, the `Agent` port with `Reply` and `Resume`, `TextAgent`), `protocol/server/serve` (`serve.Start`), `protocol/server/store` | Built |
| Test SDK | `protocol/protocoltest` (`Start`, `WithAgent`, `WithFaults`, `Reply`) | Built |
| Conformance SDK | `protocol/conformance` (`Run`, `Scenarios`), `protocol/server/storetest` for stores | Built for Go; no client conformance for other languages |
| Agent authoring contract | Control API, manifests and CLI: [`robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md`](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) | Built in part; see that document |
| `agent-sdk` | `agent-sdk/robotelos/agent` | **Not a supported surface.** No Go file outside the directory imports it |
| `execution-sdk` | removed 2026-11-27 (was `execution-sdk/robotelos/execution`) | Withdrawn by ADR 0001 (provider layer; ADR 0022). Only its own conformance package imported it |

## The four protocol SDKs

| SDK | For | Today | Gap |
| --- | --- | --- | --- |
| **Client SDK** | Someone building an app, a CLI or a bot that talks to a conversation | `protocol/client/robotelos`: `Connect`, `Start`, `StartGroup`, `Join`, `Open`, and on a conversation `Send`, `Ask`, `Next`, `WaitApproval`, `Approve`, `Reject`, `Choose`. The low-level `protocol/client` (`Client`, `Subscription`, `Reliable`, `Follow`) stays for callers who need it | None known for Go |
| **Server SDK** | Someone who runs the protocol or plugs in an agent and a store | `protocol/server`, `protocol/server/serve`, `protocol/server/store` (the seam), `server.TextAgent` for an agent that answers text | The agent port and the store contract are documented only in code |
| **Test SDK** | Someone testing their own client or agent without a database or a network | `protocoltest.Start(t)`: a running in-memory server and a connected client, with options for the agent and for faults | |
| **Conformance SDK** | Someone writing a new store, transport or client who must prove it behaves | `protocol/conformance`; `protocol/server/storetest` for stores | Client conformance for other languages |

The agent a server runs is plugged in through the `server.Agent` port (`protocol/server/server.go:33-36`), not through `agent-sdk`.

## Rules (the human developer's view)

1. **The first program is ten lines.** Connect, start a conversation, send a message, read the reply. If the README example is longer, the API is
   wrong, not the README.
2. **Names say what happens.** `Send`, `Ask`, `Approve`; not `Command` with a type string. The wire stays explicit, the SDK does not have to.
3. **The safe thing is the default.** Command ids are generated and reused on retry, because a retry that creates a second message is a bug the
   caller cannot see. Reconnect resumes from the last cursor; the caller never handles a cursor to get correct behaviour.
4. **Errors can be acted on.** Every error says whether retrying helps (`Retryable`, `RetryAfter`), as the server already reports it.
5. **One concept, one word.** Conversation, participant, obligation, receipt: the same word in the docs, the types, the wire and the UI.
6. **Every exported function has a runnable `Example`.** `go test` runs it, so it cannot rot.
7. **Small surface, stable core.** Convenience lives in one place (a `Conversation` handle); the low-level `Client` stays for people who need
   it. Anything under `internal/` is free to change.
8. **No hidden magic.** Nothing starts a goroutine the caller cannot stop with `ctx` or `Close`.

## What was awkward in the low-level client

These are the reasons the friendly client exists. They still describe `protocol/client`, which is kept.

- A caller must pass a `commandID` to `SendText` and `CreateConversation`, and must know to reuse it when retrying. (Rule 3.)
- Connecting is two steps and two packages: `dial.Client(...)`, then `Initialize(...)`.
- `CreateConversation(ctx, commandID, agentID, title)` takes three untyped strings in a row; a mistaken order compiles.
- Answering an obligation needs the `Subscription` (`AnswerObligation(ctx, sub, id, choice)`), which makes a handler that receives only an
  event impossible to write.
- `Subscribe(ctx, id, prior *View)` makes `nil` a normal argument; the resume case is the interesting one and should be the default.
- `Reliable`, `Follow` and `Subscription` overlap; a newcomer cannot tell which to start with.

## Client SDK as built (`protocol/client/robotelos`)

```go
c, err := robotelos.Connect(ctx, robotelos.Options{URL: "https://gateway.example.com", Token: token})
conv, err := c.Start(ctx, "mock", "Demo")               // agent id, title
reply, err := conv.Ask(ctx, "What is the weather?")     // send and wait for the agent's answer
ob, err := conv.WaitApproval(ctx)                       // an approval the agent asks for
err = conv.Approve(ctx, ob.ID)                          // no subscription needed
```

`Connect` reads the discovery document (`/.well-known/robotelos`) and tries the transports it lists in the order of `Options.Prefer` (default: WebSocket, gRPC, SSE); with `Options.Transport` set it uses exactly that one. The token goes only to the host the caller named, whatever the discovery document lists (`connect.go:150`, `sameHost`). A lost connection is re-established by the client (`Options.Reconnect`: by default up to 6 attempts, 200 ms doubling to 5 s) and open conversations resume where they stopped. The earlier sketch of this section (`robotelos.Token(...)`, `StartConversation`, `conv.Events`) was a proposal and is not the built API.

## Test SDK (`protocol/protocoltest`)

The telephony evidence package, `protocol/protocoltest/telephony`, records typed results from independent audio and resource probes. The existing E2E CLI grades one evidence file with `robotelos-e2e telephony FILE` or `robotelos test telephony FILE`. With `--profile ID` both commands grade a version 2 result file against the required cases of a compatibility profile instead. A missing probe is incomplete and an observed failed probe fails the grade. Without `--profile` the grade covers native SIP participation and passes only for the profile `sip-lab`; for any other profile it says that the criterion does not apply. Full IMS, MRF and carrier conformance each require additional checks. See the [Asterisk lab](../../voice/asterisk/README.md).

`protocoltest.Start(t)` returns a running in-memory server, a connected client and a cleanup, with options for the agent (scripted replies,
approval requests, failures, delays) and for faults (drop a connection, delay a commit). It is what `protocol/e2e` did by hand.

## Conformance SDK (`protocol/conformance`)

`protocol/conformance` holds the scenarios (`Run(t, newTarget)`; `Scenarios()` to pick). It uses only the friendly client, so it checks what an application sees. Its contract (the `mock` agent, the four principals) is in the package documentation. According to the text of 2026-11-17 it runs on the in-memory server, on every transport binding (`protocol/e2e`) and on the gateway over PostgreSQL (`runtime/dataplane/gateway`); this was not rerun for the banner above.

- **Transport and server conformance:** given a way to dial, the suite checks ordering, resume, idempotent commands, receipts, approvals, slow consumers.
- **Client conformance:** given a client implementation (another language later) and a scripted server, the suite checks reconnection and retry
  behaviour. Not built for other languages.
- **Store conformance** stays `protocol/server/storetest`.

## Code authoring: `agent-sdk`

Owner decision of 2026-11-25:

- `agent-sdk` is not a supported surface. It predates the engine of ADR 0002 and nothing imports it. Writing an agent as code is not offered until the remote harness defines code authoring against the harness message set (`Model`, `Invoke`, `Emit`, `Yield`; ADR 0021). Until then the supported ways to build an agent are the Control Plane resources (execution strategies `goal_task` and `react`, ADR 0020) and, for a protocol server of one's own, the `server.Agent` port.
- `execution-sdk` was removed on 2026-11-27. Its record, with the inbound references found, is in `robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md`.

## Order of work

1. This document, reviewed. Done.
2. The `Conversation` handle and `Connect` (the Client SDK), with `Example`s; keep the low-level API. Built.
3. `protocoltest` extracted from `protocol/e2e`. Built.
4. `conformance` extracted from the transport-independent parts of `protocol/e2e`, with its contract written down. Built.

The former step 5 ("the agent contract (`agent-sdk`) documented next to the Server SDK") was removed on 2026-11-25; see "Code authoring" above.

Open work: client conformance for other languages; a written contract for the `server.Agent` port and the store seam.
