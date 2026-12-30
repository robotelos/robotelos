# Robotelos Conversation Protocol: Go SDKs

This part of the platform module holds the wire types, a **client SDK** and a **server SDK**. The specification is
[docs/architecture/protocol-v1-proposal.md](../docs/architecture/protocol-v1-proposal.md); what is built is in
[docs/architecture/protocol-slices.md](../docs/architecture/protocol-slices.md).

| Package | Role |
|---|---|
| `protocol` | Wire types, the `View` reducer, ids, digests. No I/O, standard library only. |
| `client` | **Client SDK.** `Client` (commands, subscribe, resume, receipts), `AnswerObligation`, and `Project`, which turns a view into a presentation-ready `Conversation`. |
| `client/robotelos` | **Friendly client.** `Connect` (with transport discovery), `Start`, `Ask`, `Next`, approvals. Start here. |
| `conformance` | **Conformance SDK.** `Run(t, newTarget)`: the scenarios every server, transport and gateway must pass. |
| `protocoltest` | **Test SDK.** `Start(t)` gives a running in-memory server and connected clients; scripted and failing agents. |
| `client/dial` | One call to connect over `ws`, `grpc` or `sse`. |
| `server` | **Server SDK.** `Server`, the `Agent` port, principals. Written against `store.Store`; standard library and the OpenTelemetry API only. |
| `server/store`, `server/memstore`, `server/storetest` | The storage seam (one transaction per conversation), the in-memory store, and the conformance suite every store must pass. |
| `server/auth` | **Authentication.** `Authenticator`, `Static`, `JWT` (secret, public key or JWKS), `Chain`; one provider guards every transport. |
| `server/serve` | One call to listen on HTTP+SSE, WebSocket and gRPC (`Start`, `Shutdown`), or `Handler`: the whole HTTP surface as an `http.Handler` to mount in net/http, chi, Echo or Gin. |
| `transport`, `transport/{httpsse,websocket,grpcbind}` | The `Conn` seam, an in-memory pipe, and the three bindings. Only the bindings pull in third-party code. |
| `mockagent` | A deterministic agent for tests and demos; asks for approval on `run <cmd>`. |

## Client

The short way (`client/robotelos`):

```go
c, err := robotelos.Connect(ctx, robotelos.Options{URL: "https://gateway.example.com", Token: token}) // finds ws, grpc or sse itself
conv, err := c.Start(ctx, "mock", "Demo")
reply, err := conv.Ask(ctx, "Hello")
```

The lower-level client:

```go
c, err := dial.Client(ctx, dial.Options{Transport: dial.WebSocket, URL: "ws://127.0.0.1:8787/v1/ws", Token: "demo-alice"})
_, err = c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "my-app"}})

rcp, err := c.CreateConversation(ctx, protocol.NewID("cmd"), "mock", "hello")
sub, err := c.Subscribe(ctx, rcp.ConversationID, nil) // or pass a prior *protocol.View to resume
c.SendText(ctx, rcp.ConversationID, protocol.NewID("cmd"), "run ls -la")

for {
    f, err := sub.Next(ctx)      // frames in cursor order; the view is already updated
    ui := client.Project(rcp.ConversationID, "par_alice", sub.View()) // messages, surfaces, obligations
    ...
}
```

`sub.WaitUpToDate(ctx)` loads a conversation up to the end of the journal; `sub.AwaitEcho(ctx, commandID)` waits until your own command has come back through the stream (a consumer goroutine must be running). `client.Follow` keeps a conversation flowing across reconnects. It ends when its context ends, when the handler returns an error, or when the server refuses the login (WebSocket only: `transport.RefusedError`, status 401 or 403). A WebSocket client also pings the server (every 30 s, 10 s for the answer; `websocket.WithClientKeepAlive` changes it), so a network that went silent ends the connection and `Follow` dials again.

Retrying a command with the same `command_id` and payload is safe. `ErrResnapshot` and `protocol.ErrGap` mean: subscribe again.

## Groups

```go
conv, _ := c.StartGroup(ctx, "Team", "assistant")        // you are the owner; the agent is yours
_ = conv.Invite(ctx, "par_other", "member")             // they call c2.Join(ctx, conv.ID())
reply, _ := conv.Ask(ctx, "status?", robotelos.Mention(agentID)) // agents answer only when mentioned
```

`SetRole`, `Remove`, `Leave` and `AddAgent` complete the set. The last owner cannot leave.

## Testing your own code

```go
env := protocoltest.Start(t, protocoltest.WithAgent("bot", myAgent))
user := env.Connect(protocoltest.NewPrincipal("user-1", "acct-1"))
conv, _ := user.Start(env.Context(), "bot", "t")
reply, _ := conv.Ask(env.Context(), "hi")
```

Connect more principals with `env.Connect`; same account means shared, different accounts are isolated. `protocoltest.Reply("a", "b")` is a scripted agent.

## Server

```go
srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: myAgent}}})
l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:8787", GRPCAddr: "127.0.0.1:8788",
    Tokens: map[string]server.Principal{"demo-alice": {ID: "par_alice", Account: "acct_alice", Display: "Alice"}}})
defer l.Close()
```

The smallest agent is a function: `server.TextAgent(func(ctx, text) (string, error))`. See the runnable example in `server/serve`. To plug in a fuller agent (approvals), implement `server.Agent` (`Reply` and `Resume`). For a custom transport, implement `transport.Conn` and call
`srv.Serve(ctx, conn, principal)`; the end-to-end suite in `e2e` shows how to run it against the shared scenarios.
The principal needs `Via: server.ViaDirect` (or the principal `auth.Direct` returns): without a known sign-in path no agent is added to a conversation. If the transport offers `refresh_auth`, wrap the authenticator with `auth.Reauthenticate`.

The SDKs are internal to the repository for now: no version is promised, and the `Agent` port and the wire types may still change.

## Mounting in your own router and shutting down

```go
h := serve.Handler(srv, serve.Config{Auth: authn, PublicURL: "https://api.example.com/robotelos"})
e.Any("/robotelos/*", echo.WrapHandler(http.StripPrefix("/robotelos", h)))   // Echo; chi, Gin and net/http are the same idea
```

`Handler` serves `/healthz`, `/readyz`, `/.well-known/robotelos`, `/v1/stream`, `/v1/rpc` and `/v1/ws`; gRPC needs its own listener (`Start`). `Config.Middleware` wraps all routes.
To stop, call `Listener.Shutdown(ctx)` (or `srv.Drain()` when you mount the handler yourself): `/readyz` turns 503, new work is refused with `Retry-After`, open streams end and their clients reconnect and resume elsewhere, requests in flight finish until `ctx` ends. Agent work is never cancelled.
