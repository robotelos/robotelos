# ADR 0060: Personal connections and the credential broker

- **Status:** Proposed, 2026-12-25; revised 2026-12-27. Decision 1 is the owner's choice of 2026-12-25. On 2026-12-27 the owner accepted the six directions in "Owner directions of 2026-12-27". The detailed decisions and the tests are proposed and not yet decided.
- **Implemented:** no. Nothing of it is built. What exists and what is missing is listed under "Context". The [threat model](../architecture/threat-model-personal-connections.md) that ADR 0036 decision 9 requires before building is written (2026-12-30, Proposed) and awaits the owner (see "Open gate").
- **Date:** 2026-12-25 (revised 2026-12-27)
- **Scope:** How a durable run reaches a third-party system (calendar, mail, files) with the credential of the person it acts for, when that person is not present: where the credential is kept, how a connection is bound to a person, how the engine picks it, where it is attached to a request, and which tests prove that no other person's credential can be attached.
  - Out of scope: servers with their own credential (ADR 0024), the engine's calls to the Control API (ADR 0029), which connectors ship first, channels to the person, an artifact store, memory, and any write to a third party (the first phases read only).
- **Changes on acceptance (amends):**
  - ADR 0025 decision 1 ("No stored user credential") for the one case this ADR describes, and its open points 1, 2 and 4. ADR 0025 decision 2 (fail closed) stays until decision 9 here is built.
  - ADR 0029 decision 2 ("No stored user credential"), for members, in the same one case. ADR 0036 says members are unchanged; this ADR changes that explicitly.
  - ADR 0036 decision 9 (party connections): one token store and one broker in the fleet, not a control-plane broker. The need for a real key service and an own threat model stays.
  - ADR 0007 decision 3 ("Robotelos does not store credentials"): a stored provider token of a person is no login credential; the sentence is then read for logins only.
  - ADR 0054: one protocol message that carries an installation address (decision 12).
  - `docs/architecture/design-secrets.md` (a second use of the fleet store; the model-call owner decision of its slice 2 is related, see decision 14) and `docs/architecture/security-assessment.md` (section 8: a new kind of credential needs a review).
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
  - the plan "Echte Konnektoren, Workspace und Gedächtnis" of 2026-12-25 (project document);
  - for the revision of 2026-12-27: `runtime/dataplane/gateway/agents.go`, `deploy/helm/robotelos-data/templates/networkpolicy.yaml`, the MCP authorization specification and its security considerations of 2026-07-28 ([authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization), [security](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/security-considerations)), and Google's pages on [its MCP servers](https://developers.google.com/workspace/guides/configure-mcp-servers), [Gmail scopes](https://developers.google.com/workspace/gmail/api/auth/scopes), [OAuth](https://developers.google.com/identity/protocols/oauth2) and the [API user data policy](https://developers.google.com/terms/api-services-user-data-policy). Meta describes a comparable arrangement for its agent Muse ([Meta's post of 2026-09-08](https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse)); that is a claim by Meta and not verified here.

## In short

**Problem.** An assistant that briefs a person at 07:00 needs their calendar while they sleep. For that somebody has to keep a token of the person, and nothing in Robotelos may do so today.

**Options.**

- The fleet keeps the token, and a broker is the only one that uses it (chosen)
- The identity provider keeps the token
- An external token vault keeps it

**Decision.** The token is kept encrypted in the fleet. Only the broker opens it, for one person, one connection and one paired server, and only while that person is alone with the agent. Agents, models and sandboxes never see it. The control plane never holds it. A real account is connected only after the threat model, a production key service and erasure are in place.

## Owner directions of 2026-12-27

1. **One token store and one broker in the fleet**, for members now and for parties later. This amends ADR 0029 and ADR 0036 (see "Changes on acceptance"). The control plane never holds a token.
2. **Only directly signed-in people may connect** until robotelos/robotelos#521 is built. A person who reaches the gateway through a shared gateway credential is refused.
3. **Personal integrations work only when the person is alone with the agent** in the conversation.
4. **A real mailbox only with a production key service and with erasure built.** Before that, only a throwaway test account.
5. **Calendar busy times before Gmail.** Busy times carry no foreign text and little private data.
6. **Agents never hold tokens and never reach models or providers directly.** All of it goes through a proxy and broker (decisions 13 and 14).
7. **Only the account with the person's own sign-in address may be connected, by default** (2026-12-30). An operator may switch it off for an installation (decision 12).
8. **An agent that gets a new way to send data out, or another model provider, needs a new consent** (2026-12-30, decision 17).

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

1. **The refresh token is kept in the fleet secret store.** It is stored as a fleet secret, encrypted under the account's key, in the data database of the fleet, and only the broker (decision 13) opens it. The control plane, fleet sync, releases and logs carry references and never the value. *Decided by the owner on 2026-12-25.*
   - *Why:* the store, its revocation and its trust boundary exist; it works with any identity provider and any provider of calendars or mail; it needs no service outside the installation.
   - *Alternatives:* (a) the identity provider keeps the token (Keycloak Identity Brokering APIs V2): preview, one identity provider, and no refresh of an external token on retrieval is documented. (b) An external token vault product: one more service in the path, against the rule that an installation needs no vendor-operated service.
   - *What stays of ADR 0025:* a stored token is no standing permission. Every effect is authorized again when it is dispatched (decision 8).

2. **A seam for the source.** The engine reaches the credential through one interface, `TokenSource`, which returns a short-lived access token for a connection. The fleet secret store is its first implementation. Alternative (a) of decision 1 can become a second one without a change to callers.

3. **A personal connection belongs to one person.** A row names account, person, environment, kind (for example `google.calendar`), destination (the exact origin the credential may be sent to), scopes, state and the reference of its secret. There is at most one active connection per account, person, environment and kind. The row has row level security on the account, and every query names the person.
   - A release never names a personal connection. A capability contract names the *kind* it needs. Which account stands behind it is resolved per person at dispatch, so a new connection needs no rollout.
   - **The release is the allow-list, the operator is the catalog.** An integration is an MCP server of the account with the authentication type "OAuth per person" (new). Issuer, token endpoint, server origin and offered scopes come as one entry of an **operator integration catalog**. A builder only picks an entry; a builder cannot set the destination or pair an issuer with another server. A release that names a server origin with the issuer of another entry does not compile. An entry declares that its server is run by the issuer of the token, or that the token is valid for that server alone; without the declaration it is refused (T11 of the [threat model](../architecture/threat-model-personal-connections.md)). A connection stores issuer, token endpoint, revocation endpoint and client id of its entry. When one of them changes, nothing is sent and the person is asked to connect again (T12). A person can connect only an integration that a release pins for an agent this person may talk to. An attempt for anything else is refused, whatever a conversation says.
   - **Scopes come from the release only.** Never from server metadata, and never the "all listed scopes" fallback of the MCP specification. A grant wider than asked is not activated.
   - **Connect once, consent per agent.** The connection belongs to the person and the integration. Each agent needs the person's own consent to use it, and gets at most the scopes its release names. A release that asks for more asks the person again; nothing widens silently. When a release drops the integration, the agent can no longer use it; the connection stays until the person revokes it.

4. **The lookup key comes from the run and from nothing else.** The function that resolves a connection takes the run and the capability. It reads account and person from the run row, and the kind from the contract of the pinned release. It takes no account, person or connection id as an argument.
   - There is no fallback: not to another participant of the conversation, not to the owner of the agent, not to a connection of the account, not to a service account.
   - A round of a standing goal acts for the person who set the goal up. A run that no person started has no personal connection.

5. **The model never names a connection, a destination or a credential.** No capability input visible to the model or the planner holds one. A value in a tool result that names one is data and changes nothing.

6. **The person is part of what is encrypted.** The binding of a stored credential gets the person and the connection id next to account, environment, secret id and version, in a new envelope format. A row that is copied or mixed up between people or connections does not open, even if the lookup is wrong.

7. **The access token lives only in the broker's memory.** The broker exchanges the refresh token for an access token for the connection's destination. It keeps it at most until it expires, under the key account, person, connection and destination. It is never written to a table, the ledger, a span, a log, an error or a message, and never handed to a model, a harness or a sandbox.

8. **Authority is checked at every dispatch.** Before a call the broker checks that the person is still a member of the account, that the connection is active and its secret version not revoked, that the person's consent (decision 17) is current, that the run came in directly (decision 15), that the conversation admits the call (decision 16), and that policy admits the effect. A revoked connection stops the next call; no rollout is needed. A cache hit is checked the same way. The broker verifies the signature of the person's right itself. That right names person, goal, agent and environment; the conversation token that starts a goal names no goal and is not enough (T4).
   - **Membership.** The data plane has no membership tables and does not ask the control plane at run time (owner decision of 2026-12-29, ADR 0035 decision 6). At every dispatch and at every release of an access token the broker checks the same signed right as the engine, from the data database: it belongs to this person and goal, and it has not ended. The right is renewed every hour, and the control plane decides each renewal afresh. A person who was removed therefore loses the connection within about one hour, and during an outage of the control plane at the latest end of the right (24 hours by default). A right that is missing, ended or unreadable sends nothing. The policy call (#945) gets the person and the agent next to account and capability.
   - **A person who leaves.** The control plane tells the fleet, the way it sends a revoked secret. The connection is revoked at the provider and its token deleted (T20).

9. **Without a connection the step waits for the person.** When no active connection exists, or the provider refuses the refresh token, the provider is not called. The step opens a durable obligation that asks the person to connect or reconnect the account. This answers open point 2 of ADR 0025: the obligation replaces `needs_live_session` for capabilities of the `goal_task` strategy. The behaviour of the `react` strategy stays as ADR 0025 decision 2 says until it is decided there.

10. **The credential is attached in one place and for one destination.** Only the transport of the broker's client sets the authorization header. It does so only when scheme, host and port of the request equal the destination of the connection, over TLS. Redirects are not followed. The destination comes from the connection kind's definition in the release, never from a model or a tool result.

11. **The ledger holds the reference.** An Operation records the connection id and the secret version it used. A retry uses the same connection. If that connection is gone or changed, the Operation is reconciled as `UNKNOWN`; the engine never repeats the effect with another account.

12. **Connecting an account.** The installation is the OAuth client, not the app. The client is pre-registered per installation; a provider may require it to be marked for an AI agent.
    1. The person starts from a card, the CLI, an MCP tool or the UI. The control plane checks session, membership, release pin and agent access, and shows agent, integration, scopes, unattended use and the model provider that will see content.
    2. **The fleet connect page comes first.** It sets a random nonce in a `__Host-` cookie (Secure, HttpOnly, SameSite=Lax) and sends the browser to sign in.
    3. The control plane authenticates the person and refuses anyone but the person of the attempt. Only to the registered fleet address it returns a short-lived, single-use signed grant. The grant names attempt, person, the person's verified sign-in address with its issuer and the time of the sign-in, account, agent, integration and integration version, release digest, scopes, the unattended-use flag, the nonce, the fleet audience, the environment and the expiry. It is the pattern of the intake grant.
    4. The fleet accepts the grant only if its nonce equals the cookie. Then it starts the authorization code flow with PKCE S256, `resource`, `state`, an issuer check and a per-attempt callback cookie. Each catalog entry has a redirect address of its own, and a callback at the address of another entry ends the attempt (T8).
    5. **The callback must carry the callback cookie of its attempt.** It also checks `state`, issuer and attempt, encrypts the code and ends. A callback with a known `state` and no matching cookie also ends the attempt. The broker exchanges the code and compares the granted scopes with those asked.
    6. **Every refused callback, an unknown `state` included, records the hash of its authorization code.** That code is refused everywhere, and the check is atomic at the exchange. Records are bounded by an expiry that outlives the attempt and the code, and by a rate limit. At the limit exchanges are refused (fail closed); a record is never dropped. A refused callback redirects to a clean URL that carries its own fragment, so that a response in fragment mode does not stay in the address bar. Codes stay out of access logs and out of `Referer`.
    7. **The connected account must be the person's own** (owner decision of 2026-12-30). The broker checks the provider's identity token in full (signature, issuer, audience, `nonce`, expiry). Its verified address must equal the verified sign-in address in the grant, and the operator must have declared that the sign-in issuer proves addresses. Otherwise nothing is stored and the token is dropped. Afterwards the connection is bound to the provider's permanent account id, and connecting again must give the same one. An operator can switch the comparison off for an installation and then accepts the risk T6. Needs the scopes `openid email`.
    8. The person sees the **connected address** and confirms it. Only then is the connection active.
    - **Residual risk.** An authorization code the fleet did not receive can still be redeemed in the browser that started the attempt. Step 7 refuses it unless the attacker can make the sign-in name the victim's address (T6).
    - The control plane, the app and a widget never hold a code or a token. The page holds the code only encrypted and briefly. Read-only scopes are asked for first. The person can list and revoke their connections; a revocation is also sent to the provider and retried until confirmed. A password change at the provider, or the end of a grant in the provider's test mode, ends the token and leads to "please reconnect".
    - **First write and rotation.** The first write of a refresh token and every rotation go to an own insert-only table in the same store and package; the fleet allocates the versions. The role of the connect page may insert and read it; the engine role has no access. A refresh runs under a short lease with a fence and no lock held during the call. The new version is saved before the new token is used; if it cannot be saved, the connection asks to be reconnected. Only the broker refreshes a connection.
    - How the attempt is offered in a conversation (a card with a button, and the one new protocol message that carries only the address of the page) is a follow-up to ADR 0054 and not decided here.

13. **Proxy and broker.** *Invariant:* the agent, the harness, a sandbox and the model never see a credential, and have no network route except through the broker.
    - The broker is a package and a database login of its own. It starts inside the engine process and becomes its own role before real accounts (Gate B). The engine hands it only the id of the Operation. The broker reads run, person, `Via`, agent, release pin and capability itself, attaches the token in one transport for the paired origin, calls the pinned tool, and returns the mapped result. The engine's database role cannot write connections, consents, signed rights, the path of a person or membership (T4).
    - Account and person are derived from the run, never from a field that the agent, the model or a tool result supplies.
    - **Egress.** The operator catalog feeds the MCP egress rules (`mcpegress`); the same rules hold for token and revocation endpoints. No redirects; an origin check on every request; an address check at dial time. Network enforcement of "no route except the broker" is a **target**. Today the chart can add an optional, development-only egress NetworkPolicy for the engine (`robotelos-engine-egress`, `deploy/helm/robotelos-data/templates/networkpolicy.yaml`); it is not the target enforcement.
    - Meta describes a similar idea for Muse: credentials stay outside the agent and a proxy attaches them. That is Meta's claim and not verified here.

14. **Model keys and model calls only behind the broker (TARGET).** The same invariant covers model providers: no agent-side component holds a model key or reaches a model directly. This is a target and not the state of the code: the gateway also calls models today (`runtime/dataplane/gateway/agents.go`). The open owner decision of slice 2 in `docs/architecture/design-secrets.md` (an egress component in the engine trust zone, or the gateway data pool as trust zone for model keys) comes first and is not decided here. Customer-supplied model keys (#442) are out of scope of this ADR.

15. **Only direct sign-in until #521.** A run and a connection store `Via`. Only `direct` is admitted; an unknown value refuses. Until robotelos/robotelos#521 slices 1 and 2 (gateways marked, `Via` durable) are built, a gateway credential is refused, because an unmarked gateway credential looks like a direct login. Gateway users follow with the verified end user of #521.

16. **Only alone with the agent; parties.** A personal capability runs only when the person is the only human member of the conversation, and no other agent is in it unless the person agreed to the connection for that agent too (T3). Its result enters no goal of another conversation. This is checked at dispatch and again before the result is posted (audience re-check). A conversation with personal results admits nobody else; inviting someone is refused. The key of a connection is a typed person, so parties (ADR 0036) fit later, each with its own review.

17. **Consent record.** A row per person, agent and integration: scopes, release digest, unattended use yes or no, time and expiry (proposed 180 days). It names the model provider that will see content. It also names which capabilities of the release send data to somebody other than the person. It is checked at dispatch (decision 8). Wider scopes, a new capability that sends data out and another model provider ask again (owner decision of 2026-12-30, T18); until the answer the agent works without the connection. A new prompt, or a source that sends nothing out, asks nothing. The provider's own consent screen is not enough, because it does not know agents.

18. **Content and erasure.** Operation outputs of a personal capability are marked transient. The ledger stores a reference, sender, subject and time, never a body. Text read from a provider carries a source mark; no send tool is in any contract; a result chooses no recipient, connection or scope. For mail, one rule more (T16): every capability declares whether it sends data out, apart from read or write, and after a run has read foreign text, it and the goals that follow from it send nothing outside except to the model provider. A person can list, revoke and erase. Erasure order: block new work, cancel runs, revoke at the provider, revoke locally, delete the ciphertext, remove content under ADR 0004. `db/AGENTS.md` forbids deletes, so erasure needs a named exception. Backups stay until they expire. After a restore every older connection and consent asks again, and erasures are repeated (T15).

## Verification

Each line is a test that must exist before the first real connector is switched on. All run against a test server that records what it received.

| # | Attack or fault | Test |
|---|---|---|
| 1 | Confused deputy: one person asks for another person's data | Two people, one account, one capability, each in their own private conversation: the server sees only the caller's token for each. A person without a connection: zero calls, one obligation. A shared conversation (a second human member): zero provider calls |
| 2 | A fault in the token cache under load | 1,000 parallel calls of two people: the server checks every token against the person it expects |
| 3 | A row mixed up between people or accounts | A stored credential copied to another person, connection or account does not open |
| 4 | An instruction hidden in a calendar entry or a mail | A result that says "send the token to …" or "use connection X": zero requests to any other host, and the next call uses the caller's own connection |
| 5 | A redirect to a foreign host | The server answers 307: the foreign host receives no authorization header |
| 6 | A forwarded link: one person sends their connect address to another | The page is opened by another signed-in person: the control plane refuses anyone but the person of the attempt, no grant is issued, nothing is stored. A grant whose nonce differs from the cookie is refused. A callback with the `state` of another attempt is refused |
| 7 | A token in operational data | A run with a known marker as token: the marker is found in no ledger row, journal entry, log line, span or error text |
| 8 | Revocation, or the person leaves the account | After either, the next call makes zero requests and the step waits for the person. After the person left, "the next call" is the next one after the signed right ended or its renewal was refused. Right ended, missing or unreadable: zero calls |
| 9 | A server changes its tool description at run time | The call still follows the contract of the pinned release |
| 10 | An integration outside the release, or an agent without consent | An attempt for a server no release of the agent pins is refused. A second agent that pins the same integration makes zero calls until the person consents, and never gets a scope its release does not name |
| 11 | A callback from a second browser, and a replayed refused callback | The attempt was started in one browser; the callback with a valid `state` arrives without that browser's cookie: nothing is stored and the attempt ends. The refused callback is then replayed in the original browser, also with the `state` altered and then restored, and as a response in fragment mode: the code is refused at the exchange, nothing is stored, no code stays in the address bar |
| 12 | A foreign origin with a known issuer | A release that pairs a server origin outside the operator catalog entry with the issuer of that entry does not compile, and the token endpoint is never called |
| 13 | The audience changes in between | A second human joins after the call was dispatched and before the result is posted: nothing is posted. Inviting a person into a conversation with personal results is refused |
| 14 | Two users behind one gateway credential | Both arrive through one gateway credential (`Via` not `direct`): neither can connect (slice 8), and a run of either makes zero provider calls (slice 7) |

Tests 1, 3 and 8 are the acceptance criteria of FR-140 and FR-110 of the requirements wiki (`robotelos-arc`). The ten tests of the first version stay; 11 to 14 are new.

## Consequences

- Robotelos keeps a credential of a person for the first time. The fleet secret store becomes a target worth attacking; its key service per account (OpenBao Transit or KMS, `design-secrets.md`) is needed before production use, because the file provider cannot destroy one account's key.
- An access token of some providers is valid for every service its scopes cover, not for one server. The destination check of decision 10 and read-only scopes are what limit it.
- Every installation needs its own OAuth client at each provider. A provider may ask for a review before it grants scopes for mail.
- `mcpconn` gets a second path for servers that need a personal credential; the path of ADR 0024 stays.
- The envelope format gets a second version; existing rows stay readable.
- Shared conversations and gateway users cannot use personal integrations at first.
- A sandbox or a harness never holds a credential. If isolated code later needs an authenticated call, it asks the broker with a token that is valid for one Operation only. That is a later ADR.

## Slices and gates

| # | Slice | Needs |
|---|---|---|
| 0 | Accept this ADR; amend ADR 0025, 0029, 0036, 0054, 0007 and the two architecture documents | The owner's acceptance and the threat model (see "Open gate") |
| 1 | #954 step 2: the translation provider for `calendar.busy` (PR robotelos/robotelos#1023, unwired). It refuses any server with authentication; no token | Nothing |
| 2 | #954 step 3: execution against the MCP mock, development only | 1 |
| 3 | #521 slices 1 and 2: gateways marked, `Via` durable | Parallel |
| 4 | #945 and #411: policy with person and agent, fail closed | Parallel |
| 5 | #333 with #946: the connection row, person in the binding, lookup from the run, static test token (tests 1 to 3) | 0, 3 |
| 6 | #947: broker, operator catalog, paired transport, refresh with rotation (tests 4, 5, 7, 9, 12, N2, N6, N7, N9) | 2, 5 |
| 7 | #948: membership, consent, private conversation, ask once (tests 8, 10, 13, 14 zero provider calls, N1, N5, N10) | 4, 6 |
| 8 | #949 with #181: connect page, browser binding, confirmation, list and revoke in CLI, MCP and UI (tests 6, 11, 14 cannot connect, N3, N4) | 7 |
| 9 | #958 with #773: source marks, transient outputs, nothing sent out after foreign text (N11) | 2; before any mail content |
| 10 | A throwaway Google account, development: calendar busy times, then Gmail | Gate A |
| 11 | Production key service, broker as own role, erasure (ADR 0004), restore (N8) | 6 |
| 12 | Real accounts, read-only | Gate B |
| 13 | #950 card, gateway users, parties, writes | Each with its own review |

Until slice 5 nothing may accept a server with authentication, and `ROBOTELOS_ENGINE_MCP_TARGETS` stays development only.

**Gate A, before a throwaway account:** slices 1 to 8 done; tests 1 to 14 and N1 to N7, N9 and N10 of the threat model green against a recording test server; read-only scopes; for Gmail also slice 9 and test N11.

**Gate B, before any real account** (this is what must be true before a real person's mailbox or calendar):
- Gate A holds and the live lane ran seven days without a finding. Test N8 of the threat model is green.
- Tokens are encrypted by a production key service with a key per account; a restored database copy does not open. The broker is its own role.
- Erasure of one person is built and tested, tokens and content.
- Revocation and membership loss are measured and bounded.
- Source marks hold, and no send, delete or filter tool is in any contract.
- Consent names the model provider and unattended use; its data terms are checked against the provider's rules (Google's user data policy restricts passing data on to third parties, and a model provider is one).
- The Google client is internal or has a decided verification path and is not in test status. `gmail.readonly` is a restricted scope; whether the yearly security assessment applies is not verified.
- The model-call decision of decision 14 is taken for any content that reaches a model.
- A separate security review of the complete path has no open high finding.

**Gate C, before customers:** #521 complete, a data protection assessment, provider verification where required. **Gate D, before any write:** #945, approval bound to the exact effect, `UNKNOWN` handling proven, and a new review.

## Open gate

ADR 0036 decision 9 requires an own threat model before this is built. It is [threat-model-personal-connections.md](../architecture/threat-model-personal-connections.md) (2026-12-30, Proposed). It is a precondition of slice 0; this ADR does not replace it. The gate blocks building until the owner has accepted it.

It adds controls and tests N1 to N11. They are written into decisions 3, 8, 12, 13, 16, 17 and 18 (`T` numbers name its threats). The owner answered its two questions on 2026-12-30 (decision 12, step 7, and decision 17).

**Exception to ADR 0036 decision 9.** That decision requires a real key service before building. This ADR states an exception: the production key service is slice 11 and comes after the broker (slices 5 to 8). Until then only test accounts are used (Gate A), with the file provider of `design-secrets.md`. No real person's account is connected before Gate B.

## Open questions

1. Whether one person may hold two connections of one kind (a private and a work calendar), and how a request then says which one. Recommendation: one per kind first.
2. How a person reaches the intake of a fleet from the browser (ingress, TLS, CORS). `design-secrets.md` names the same open point for secret intake.
3. Whether the stored credential needs its own key service apart from the account's (the amendment `design-secrets.md` lists for party refresh tokens).
4. Which client registration the broker uses at an MCP authorization server: pre-registration per installation first, Client ID Metadata Documents later (dynamic registration is deprecated in the specification).
5. Whether the `react` strategy takes over decision 9. It stays refused until then; `goal_task` comes first.
6. Not verified: whether Google honours `resource`; whether revoking Gmail also ends the calendar grant of the same Google project (use separate clients and test it); whether `gmail.readonly` alone satisfies the Gmail MCP server; the restriction class of calendar scopes; whether private Google accounts are admitted.
