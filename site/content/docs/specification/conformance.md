---
title: "Conformance"
description: "What a RoboCoP server must do to pass the Conformance SDK, how to run the suite against your own server, and which scenarios it checks."
weight: 12
---

{{% alert title="For adapter authors" color="info" %}}
Run the conformance suite against the server you build on. A client that passes the scenarios on this page behaves like every other client, and a server that passes them is a valid RoboCoP server.
{{% /alert %}}

The Conformance SDK (`protocol/conformance`) is a suite that any RoboCoP server deployment can run. It talks to the server only through the public client SDK, so it checks what an application sees, not the internals.

## Server contract

A server under test MUST:

1. register an agent with the ID `mock` as `mockagent.Agent{}` (no delay, no failure);
2. accept the principals the suite provides and let the suite connect as any of them;
3. isolate accounts: principals 2 and 3 are in other accounts than principals 0 and 1.

## Running it

```go
func TestConformance(t *testing.T) {
    conformance.Run(t, func(t *testing.T) conformance.Target {
        srv := startMyServer(t) // with the mock agent and the principals
        return conformance.Target{Connect: func(t testing.TB, p server.Principal) *robotelos.Client {
            return dialAs(t, srv, p)
        }}
    })
}
```

`conformance.Run` runs each scenario as a subtest with a fresh target. `conformance.Scenarios()` lists them, so a caller can run a subset.

## Scenarios

| Scenario | Checks |
|---|---|
| `RoundTrip` | A message reaches the mock agent and its reply reaches the client |
| `CommandsAreIdempotent` | A retry with the same `command_id` and payload returns the original receipt and applies nothing |
| `AccountsAreIsolated` | A principal in one account cannot see or change another account's conversation |
| `ApprovalAnswersOnce` | An approval is accepted once; a second answer is `STALE` |
| `GroupInviteJoinAndTalk` | Invite, join and speak in a group |
| `AgentsAnswerGroupMentionsOnly` | In a group, only mentioned agents reply |
| `GroupAuthorization` | Roles restrict who may invite, speak and change membership |
| `RemovedParticipantStopsReceiving` | A removed participant's stream ends with `resnapshot_required` |
| `AgentsLeaveWithTheirOwner` | An agent leaves when its owner leaves |

The scenarios run on every transport and on PostgreSQL. A server that fails any scenario is not conformant for that transport or store.

## Client conformance

Clients are checked the same way: a client library passes if it completes the scenarios through the public API. A client written in another language SHOULD reproduce the same behavior for the cursor, retry and resnapshot rules in [Delivery](/docs/specification/delivery/) and [Commands](/docs/specification/commands/).

## Next steps

- [Versioning](/docs/specification/versioning/)
- [Security](/docs/specification/security/)
