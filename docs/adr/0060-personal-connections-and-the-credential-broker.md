# ADR 0060: Personal connections and the credential broker

- **Status:** Proposed, 2026-12-25. Decision 1 is the owner's choice of 2026-12-25 (in the project chat, on the recommendation of the plan named under Evidence). The allow-list of decision 3 follows what the owner asked for the same day (only the MCP servers a release configures can be connected). Everything else is proposed and not yet decided.
- **Implemented:** no. Nothing of it is built. What exists and what is missing is listed under "Context".
- **Date:** 2026-12-25
- **Scope:** How a durable run reaches a third-party system (calendar, mail, files) with the credential of the person it acts for, when that person is not present: where the credential is kept, how a connection is bound to a person, how the engine picks it, where it is attached to a request, and which tests prove that no other person's credential can be attached.
  - Out of scope: servers with their own credential (ADR 0024), the engine's calls to the Control API (ADR 0029), which connectors ship first, channels to the person, an artifact store, memory, and any write to a third party (the first phases read only).
- **Changes on acceptance:** ADR 0025 decision 1 ("No stored user credential") for the one case this ADR describes, and its open points 1, 2 and 4. ADR 0025 decision 2 (fail closed) stays until decision 9 here is built.
- **Depends on:** ADR 0002 (the engine is the Broker), ADR 0005 and ADR 0016 (keys), ADR 0019 and ADR 0027 (capability contracts, typed ports), ADR 0024 (connections of a release), ADR 0029 (identity of a durable run), ADR 0050 (who may give an agent a task).
- **Evidence:** read on 2026-12-25 on `main` at 901de7c, nothing run:
  - `runtime/dataplane/fleetsecrets/seal.go` (`Binding`, `aadFor`), `store.go`, `db/data/migrations/20261204100000_fleet_secret_versions.sql`;
  - `runtime/dataplane/mcpconn/lookup.go` (the checks of the effective revision, and the refusal of a server that needs a credential);
  - `runtime/internal/mcpclient/client.go` (`CheckRedirect`);
  - `runtime/controlplane/releases/compile.go` (`ServerRef`), `docs/architecture/mcp-servers-slice.md`, `protocol/surface.go`;
  - `runtime/dataplane/engine/types.go` (`Subject`), `runtime/dataplane/engine/starter.go`;
  - `docs/architecture/design-secrets.md`, `docs/architecture/trust-zones-and-principal-scope.md`;
  - ADR 0025, ADR 0029;
  - the Model Context Protocol authorization specification of 2026-07-28 and its section on URL mode elicitation (2025-11-25), RFC 8252, Google's guide for the Calendar MCP server, and the Keycloak 26.6 release notes (read on the web on 2026-12-25);
  - the plan "Echte Konnektoren, Workspace und Gedächtnis" of 2026-12-25 (project document).

## Context

### The problem

A standing goal runs a briefing at 07:00. It needs the person's calendar. The person is asleep, so there is no live session and no caller token. A provider such as Google gives access for a person who is not present only against a refresh token. Someone has to keep it.

ADR 0025 decided that Robotelos keeps no user credential and left the source of a delegated credential open. Its candidates were token exchange at the identity provider and a Robotelos-signed assertion. Neither works for a third-party provider today:

- A provider such as Google does not accept a Robotelos assertion.
- Keycloak 26.6 hands out a stored token of an external provider only through its "Identity Brokering APIs V2", a preview feature. Its standard token exchange does not cover this case, and impersonation of a person who is not present is "not implemented yet" (Keycloak documentation, read 2026-12-25). It would also bind Robotelos to one identity provider.

### What exists

- **The person of a run.** A run carries `Subject`, the principal that sent the message which started it, written at admission from the verified identity. Commands on a run are refused to anyone but its starter (`requireStarter`).
- **An envelope store.** `fleetsecrets` encrypts a value under a data key wrapped by a key per account. The authenticated data binds account, environment, secret id and version. The engine role may only read; a revoked version is refused. It is wired into nothing.
- **Connections of a release.** `mcpconn` reads a server's connection from the effective revision and refuses a document that names another account, agent, environment or release. It refuses every server that needs a credential.
- **No redirects.** The MCP client does not follow a redirect.

### What is missing

- A connection that belongs to one person and not to a release.
- The person in the authenticated data of the stored credential.
- A lookup that takes the run and nothing else.
- The exchange of a refresh token for an access token, and a check of the destination before the token is attached.
- The flow in which a person connects an account.
- Any test that two people of one account never get each other's credential.

## Decisions

1. **The refresh token is kept in the fleet secret store.** It is stored as a fleet secret, encrypted under the account's key, in the data database of the fleet, and only the engine opens it. The control plane, fleet sync, releases and logs carry references and never the value. *Decided by the owner on 2026-12-25.*
   - *Why:* the store, its revocation and its trust boundary exist; it works with any identity provider and any provider of calendars or mail; it needs no service outside the installation.
   - *Alternatives:* (a) the identity provider keeps the token (Keycloak Identity Brokering APIs V2): preview, one identity provider, and no refresh of an external token on retrieval is documented. (b) An external token vault product: one more service in the path, against the rule that an installation needs no vendor-operated service.
   - *What stays of ADR 0025:* a stored token is no standing permission. Every effect is authorized again when it is dispatched (decision 8).

2. **A seam for the source.** The engine reaches the credential through one interface, `TokenSource`, which returns a short-lived access token for a connection. The fleet secret store is its first implementation. Alternative (a) of decision 1 can become a second one without a change to callers.

3. **A personal connection belongs to one person.** A row names account, person, environment, kind (for example `google.calendar`), destination (the exact origin the credential may be sent to), scopes, state and the reference of its secret. There is at most one active connection per account, person, environment and kind. The row has row level security on the account, and every query names the person.
   - A release never names a personal connection. A capability contract names the *kind* it needs. Which account stands behind it is resolved per person at dispatch, so a new connection needs no rollout.
   - **The release is the allow-list.** An integration is an MCP server of the account with the authentication type "OAuth per person" (new; issuer, destination and the scopes it offers). A person can connect only an integration that a release pins for an agent this person may talk to. An attempt for anything else is refused, whatever a conversation says.
   - **Connect once, consent per agent.** The connection belongs to the person and the integration. Each agent needs the person's own consent to use it, and gets at most the scopes its release names. A release that asks for more asks the person again; nothing widens silently. When a release drops the integration, the agent can no longer use it; the connection stays until the person revokes it.

4. **The lookup key comes from the run and from nothing else.** The function that resolves a connection takes the run and the capability. It reads account and person from the run row, and the kind from the contract of the pinned release. It takes no account, person or connection id as an argument.
   - There is no fallback: not to another participant of the conversation, not to the owner of the agent, not to a connection of the account, not to a service account.
   - A round of a standing goal acts for the person who set the goal up. A run that no person started has no personal connection.

5. **The model never names a connection, a destination or a credential.** No capability input visible to the model or the planner holds one. A value in a tool result that names one is data and changes nothing.

6. **The person is part of what is encrypted.** The binding of a stored credential gets the person and the connection id next to account, environment, secret id and version, in a new envelope format. A row that is copied or mixed up between people or connections does not open, even if the lookup is wrong.

7. **The access token lives only in the engine's memory.** The broker exchanges the refresh token for an access token for the connection's destination. It keeps it at most until it expires, under the key account, person, connection and destination. It is never written to a table, the ledger, a span, a log, an error or a message, and never handed to a model, a harness or a sandbox.

8. **Authority is checked at every dispatch.** Before a call the engine checks that the person is still a member of the account, that the connection is active and its secret version not revoked, and that policy admits the effect. A revoked connection stops the next call; no rollout is needed.

9. **Without a connection the step waits for the person.** When no active connection exists, or the provider refuses the refresh token, the provider is not called. The step opens a durable obligation that asks the person to connect or reconnect the account. This answers open point 2 of ADR 0025: the obligation replaces `needs_live_session` for capabilities of the `goal_task` strategy. The behaviour of the `react` strategy stays as ADR 0025 decision 2 says until it is decided there.

10. **The credential is attached in one place and for one destination.** Only the transport of the broker's client sets the authorization header. It does so only when scheme, host and port of the request equal the destination of the connection, over TLS. Redirects are not followed. The destination comes from the connection kind's definition in the release, never from a model or a tool result.

11. **The ledger holds the reference.** An Operation records the connection id and the secret version it used. A retry uses the same connection. If that connection is gone or changed, the Operation is reconciled as `UNKNOWN`; the engine never repeats the effect with another account.

12. **Connecting an account.** The installation is the OAuth client, not the app. A connect attempt is started only by the server, for one person, one integration and a few minutes. The person opens a page of the installation in the system browser. That page signs the person in through the installation's identity provider and refuses anyone but the person of the attempt, so a forwarded link connects nothing. It shows agent, integration and scopes, and only then redirects to the provider with the authorization code flow, PKCE and a `state` bound to the attempt. The issuer of the answer is checked. The engine's trust zone takes the code and stores the refresh token; the control plane, the browser page, the app and a widget never hold code or token. Read-only scopes are asked for first. The person can list and revoke their connections; a revocation is also sent to the provider.
    - How the attempt is offered in a conversation (a card with a button, and the one new protocol message that carries the address of the page) is a follow-up to ADR 0054 and not decided here.

## Verification

Each line is a test that must exist before the first real connector is switched on. All run against a test server that records what it received.

| # | Attack or fault | Test |
|---|---|---|
| 1 | Confused deputy: one person asks for another person's data in a shared conversation | Two people, one account, one capability: the server sees only the caller's token for each. A person without a connection: zero calls, one obligation |
| 2 | A fault in the token cache under load | 1,000 parallel calls of two people: the server checks every token against the person it expects |
| 3 | A row mixed up between people or accounts | A stored credential copied to another person, connection or account does not open |
| 4 | An instruction hidden in a calendar entry or a mail | A result that says "send the token to …" or "use connection X": zero requests to any other host, and the next call uses the caller's own connection |
| 5 | A redirect to a foreign host | The server answers 307: the foreign host receives no authorization header |
| 6 | A forwarded link: one person sends their connect address to another | The page is opened by another signed-in person: the attempt ends, nothing is stored. A callback with the `state` of another attempt is refused |
| 7 | A token in operational data | A run with a known marker as token: the marker is found in no ledger row, journal entry, log line, span or error text |
| 8 | Revocation, or the person leaves the account | After either, the next call makes zero requests and the step waits for the person |
| 9 | A server changes its tool description at run time | The call still follows the contract of the pinned release |
| 10 | An integration outside the release, or an agent without consent | An attempt for a server no release of the agent pins is refused. A second agent that pins the same integration makes zero calls until the person consents, and never gets a scope its release does not name |

Tests 1, 3 and 8 are the acceptance criteria of FR-140 and FR-110 of the requirements wiki (`robotelos-arc`).

## Consequences

- Robotelos keeps a credential of a person for the first time. The fleet secret store becomes a target worth attacking; its key service per account (OpenBao Transit or KMS, `design-secrets.md`) is needed before production use, because the file provider cannot destroy one account's key.
- An access token of some providers is valid for every service its scopes cover, not for one server. The destination check of decision 10 and read-only scopes are what limit it.
- Every installation needs its own OAuth client at each provider. A provider may ask for a review before it grants scopes for mail.
- `mcpconn` gets a second path for servers that need a personal credential; the path of ADR 0024 stays.
- The envelope format gets a second version; existing rows stay readable.
- A sandbox or a harness never holds a credential. If isolated code later needs an authenticated call, it asks the broker with a token that is valid for one Operation only. That is a later ADR.

## Slices

1. Wire the fleet secret store into the engine for one call and refuse a revoked version (robotelos/robotelos#333).
2. The connection row, the lookup of decision 4 and the envelope format of decision 6, with tests 1 to 3 against a test server and a static token.
3. The token source with refresh, the transport of decision 10 and the ledger fields of decision 11, with tests 4, 5, 7 and 9.
4. The obligation of decision 9 and the checks of decision 8, with test 8.
5. The authentication type "OAuth per person", the allow-list and the consent per agent of decision 3, and the connect flow of decision 12, with tests 6 and 10.

## Open questions

1. Whether one person may hold two connections of one kind (a private and a work calendar), and how a request then says which one. Recommendation: one per kind first.
2. How a person reaches the intake of a fleet from the browser (ingress, TLS, CORS). `design-secrets.md` names the same open point for secret intake.
3. Whether the stored credential needs its own key service apart from the account's (the amendment `design-secrets.md` lists for party refresh tokens).
4. Which client registration the engine uses at an MCP authorization server: pre-registration per installation first, Client ID Metadata Documents later.
5. Whether the `react` strategy takes over decision 9.
