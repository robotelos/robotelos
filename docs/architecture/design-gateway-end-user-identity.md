<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: a gateway call acts as the verified end user

> Status: TARGET | 2026-12-14, accepted by the owner 2026-12-16 | Built: slices 1 and 2 (section 11), 2026-12-29 | Issue robotelos/robotelos#521. Owner decisions of 2026-12-14 and 2026-12-16 are in section 2; on 2026-12-16 the owner accepted recommendations O1 to O8 (section 12; O8 was replaced on 2026-12-17, see the note below). The owner accepted the document as a whole on 2026-12-16. Code read on `main` at b0961394 (after robotelos/robotelos#570). Every file:line was read. Nothing was built or run. Consistent with [ADR 0050](../adr/0050-who-may-give-an-agent-a-task.md) (Proposed), decisions 3 and 7.

Note 2026-12-17: [design-gateway-token-exchange.md](design-gateway-token-exchange.md), accepted by the owner that day, changes how end-user identity tokens are issued and replaces O8 (its decision 12a). Its section 9 lists each change to sections 5, 6, 10, 11 and 12 below; where the two differ, that document holds.

Built as slice 1 (2026-12-29): `auth.Admission` and `auth.EndUserTokens` (`protocol/server/auth/admission.go`, `enduser.go`), used on every route of the gateway. Three points were settled while building. The identity tokens have their own key source and issuer (`ROBOTELOS_GATEWAY_IDENTITY_JWT_JWKS_URL`, `_ISSUER`, `_AUDIENCE`, set together), because a gateway may verify its credentials with another provider's keys or a shared secret; what a marked static token needs is these settings, not JWT credentials. The mark is on the principal: a tokens file that marks one token of a principal and not another is refused. Until slice 5 a gateway credential is refused in `refresh_auth`, and its connection ends when the first of the two tokens expires.

Built as slice 2 (2026-12-29): the principal of a gateway call is the end user; `server.Principal.Via` (`ViaDirect`, `ViaGateway`), `via` on every event a person causes, `owner_via` on an added agent. One difference from section 3: `via` and `owner_via` are stored but not sent to clients (`eventFor`, `protocol/server/server.go`), because they name the operator's gateway credential and internal ids do not reach clients (ADR 0064). Until slices 3 to 6 are built, the engine does not compare paths, a personal agent stays reserved to direct logins, and the limits count each end user, not the gateway as a whole. Where gateways are configured, a direct credential with an id of the form the control plane gives end users (`par_x` and 26 base32 characters) is refused, because its issuer could otherwise take over their conversations. A gateway run makes no delegated Control API call even before slice 4: such an id is not a control-plane user id.

Built ahead of slice 3 (2026-12-30, robotelos/robotelos#946): `engine.Origin.Via`, stored as `owner_via` on every run, and the run of an answer keeps a path only when question and answer came by the same one. The engine still does not compare paths for a change, an approval, a replan or a resume. That is the rest of slice 3 and has to be built before a personal connection (ADR 0060) is used in production. A run or standing goal from before this version has no path and never counts as direct; its owner sets the standing goal up again.

Deploying slice 2: a gateway process of an earlier version does not read a participant with `owner_via`. If it handles the message that ends a conversation's segment, the agent is missing in the successor for good, and it sends `owner_via` to clients. So replace the old gateway processes before the new ones take traffic, and do not roll back past this version once agents were added. From this version on the rollover reads fields it does not know.

## 1. Why

A gateway (a product in front of Robotelos) logs in with its own credential in `Authorization` and passes the end user's token in `X-Auth-Identity`. Today the engine sees the credential, not the end user.

- `WithIdentity` verifies the end-user token and the account, then copies only its `Claims` and sets `CallerClass=gateway`. The principal ID stays the credential's (`protocol/server/auth/auth.go:130-144`). The end-user ID that `jwt.go:199-219` computes is dropped.
- The identity verifier exists only when label claims are configured. Without them the header is ignored (`runtime/dataplane/gateway/config.go:529-536`). The identity verifier is the credential verifier: same issuer, same audience (`config.go:503-527`, `:535`).
- Everything that asks "who is this" uses `Principal.ID`: conversation access (`protocol/server/session.go:338-342`), sender and owner of a new conversation (`protocol/server/commands.go:305-322`), sender of a message (`commands.go:350-358`), receipts (`commands.go:146`, `:261`) and their lookup by `get_receipt` (key `Sender: se.p.ID`, `session.go:678`), limits (`protocol/server/limits.go:160`, used at `session.go:113`, `:400`), the run's subject (`runtime/dataplane/goalagent/agent.go:90`) and so run commands (`runtime/dataplane/engine/starter.go:20-31`, called from `abandon.go:104`, `approvals.go:195`, `changes.go:75`, `replan.go:120`, `suspend.go:122`) and answers (`waits.go:122`, `:167`, `obligation.go:160-173`).
- A2A and inspect authenticate without identity (`runtime/dataplane/gateway/a2a_route.go:31`, `inspect_route.go:24`).

So all end users behind one gateway credential are one participant. They can read and post in each other's conversations and answer each other's approvals.

Since robotelos/robotelos#570 (ADR 0050 decisions 3 and 7), `requireStarter`, `requireResponder` and `Obligation.admits` refuse an empty caller and a run without a starter (read: `starter.go:27`, `waits.go:183-189`, `obligation.go:170`). This design extends that rule (section 4).

**Assumed, not verified:** that a real deployment uses one shared credential per gateway. No deployment was checked.

## 2. Owner decisions

2026-12-14:

1. Behind a gateway, the verified end user is the principal ID everywhere. The account stays the gateway credential's. The ID has the same form as for a direct login (configured ID claim, `par_` prefix, default claim `sub`; `jwt.go:91-103`, `:205-207`).
2. Gateway credentials are marked explicitly in config. A marked credential without a verified end-user token is rejected at authentication, on every route.
3. Identity verification is enabled independently of label claims.

2026-12-16 (recommendations of section 12 accepted):

- O1. Only a run with `Via="direct"` makes delegated Control API calls.
- O2. Old gateway-owned conversations are not migrated and are unreachable after the cut-over.
- O3. Per-gateway aggregate limits default to 10 times the per-principal defaults.
- O4. End-user identity tokens have their own audience (requirement).
- O5. JWT credentials are marked by a config list, not a token claim.
- O6. Reducing commands (suspend, abandon, `CancelWait`) compare the subject only, on any path.
- O7. Protocol-server approvals and choices are answered only through the path of the agent's owner (`owner_via`, section 4); reading and membership stay keyed on ID. An empty `owner_via` counts as direct.
- O8. Each marked credential lists the clients whose identity tokens it may present (section 5). Replaced 2026-12-17, see the note above.

Out of scope: parties (ADR 0036), an authorization store (ADR 0035), the cancel of #300. ADR 0023, ADR 0029 and ADR 0050 apply.

## 3. The principal and the path

`server.Principal` (`protocol/server/server.go:52-68`) gets one field, `Via`, set only by the server's authentication, never read from a token claim, like `Channel` and `CallerClass` (`auth.go:168`):

- `"direct"` for a direct login;
- `"gateway:"` followed by the gateway credential's principal ID for a gateway call, for example `gateway:par_gw-shop`.

This encoded string is the only form stored or compared anywhere: the durable `via` on events and approval decisions, `engine.Call`, `SameIdentity`, the per-gateway limit key and audit. The raw credential ID is never stored as `Via`. The prefix keeps a credential whose ID is literally `direct` (static tokens accept any ID, `LoadTokens`, `runtime/dataplane/gateway/config.go:468-475`) apart from a direct login. After authentication it is never empty. An empty or missing `Via` anywhere downstream means **unknown**, never direct. The one exception is an empty `owner_via` on an agent participant added before the change: it counts as direct (O7, section 4).

For a marked credential with a verified end-user token:

| Field | Value |
|---|---|
| `ID`, `Display` | from the end-user token |
| `Account` | the credential's. The end-user token must name the same account, else 401 (as today, `auth.go:138-140`) |
| `Claims` | from the end-user token (as today) |
| `CallerClass` | `gateway` |
| `Via` | `gateway:` plus the credential's ID |
| `ExpiresAt` | the earlier of both tokens. A credential without expiry (static) gives the end-user token's |

`SameIdentity` (`server.go:71-73`) also compares `Via`. A direct login and a gateway call of the same person are not the same connection identity.

**Durable record (requirement e).** The server writes `Via` on every message and participant event it appends, next to `sender` (envelope, `protocol/wire.go:196`), and the engine records it with every approval decision, answer and command it stores. A trace attribute or metric label is added too, but it is not the audit record.

**`CallerClass` is not the path.** It is fixed on the conversation event at creation (`commands.go:305-307`) and copied into every run of that conversation (`goalagent/agent.go:563-564`, `:581-601`). A later message through another path keeps it. No check in this design reads it.

## 4. The engine: origin, commands and calls

- `engine.Origin` (`runtime/dataplane/engine/types.go:70-77`) gets `Via`, copied by `goalagent` from the triggering message event's stored `via` next to `Principal = last.Sender` (`agent.go:90`). Every command the agent derives from a message (`By: last.Sender` at `agent.go:331`, `:372`, `obligations.go:205`, `:242`, `:271`, `:326`; `req.Origin.Principal` at `:630`, `:649`, `:663`) carries the `Via` of that message the same way.
- **Advancing a run** (answer, approval, change, replan, resume, `KeepPartial`): `requireStarter`, `requireResponder` and `Obligation.admits` compare Subject **and** Via with the run's stored origin. A command through another path, or with unknown Via, or for a run with unknown Via or no subject, is `ErrNotYourWork` / `ErrWrongResponder`. A run is advanced only through the path it was started on. This extends the ADR 0050 rule in `starter.go`; it does not relax it.
- **Responders stay ID lists** (`robotelos_engine_waits.responders`, `Obligation.Responders`, `obligation.go:83-85`). The Via check reads the asking run's origin through the wait's `run_id`. No migration of waits.
- **Reducing a run** (suspend, abandon, `CancelWait`): compare Subject only, because they only reduce effects. A non-empty subject is still required (ADR 0050 decision 3). Decided (O6). Suspend and resume share `requestPause` (`suspend.go:69-122`), so the check there depends on the kind.
- **Protocol-server approvals and choices (O7).** Today they compare only the participant ID (`protocol/server/approvals.go:166`, `bindings.go:47`, `:116`, `reask.go:83`, `:139`), so a direct login of a gateway end user could answer them.
  - *Path fixed when an agent is added.* The server sets a new field `owner_via` on the agent's `ParticipantContent` (`protocol/wire.go:343-351`) from the adding owner's `Via` (`protocol/server/commands.go:314-319`, `participants.go:110-117`). It is never taken from client input. It travels with the content when participant events are re-appended (rollover `segments.go:70-77`, leave `participants.go:181-193`).
  - *Read without a migration.* It is read from the raising agent's latest participant event (`currentParticipant`, `participants.go:213`, keyed by the obligation's `RaisedBy`).
  - *Rule.* Answering an approval or choice (button or text) requires the sender in `Responders` **and** the `Via` of the answering principal (button) or of the trigger event (text) equal to that `owner_via`. An unknown or empty answering `Via` refuses; a non-empty `owner_via` must match exactly. Who posted the earlier message that led the agent to raise the approval or choice does not matter. Reading and membership stay keyed on ID (`session.go:339`).
  - *Pre-change agents (owner decision 2026-12-16).* An empty `owner_via` counts as `"direct"`: before the change no gateway end user was an owner, so only that owner through a direct login can answer, and nobody gains rights over today.
  - *Empty values stay pre-change only.* After the change, adding an agent with an empty adder `Via` is refused. Callers that do not come through the auth package (for example `protocol/cmd/robotelos-mockserver/main.go:91`, and every direct caller of `Server.Serve`, `session.go:91`) set `Via="direct"` explicitly.
- **Calls.** `engine.Call` (`types.go:89-102`, built at `engine.go:933`) gets `Via` from the run's origin. The delegation guard sits in the shared path: `UserIDOf` (`runtime/dataplane/capabilities/agentauthoring/provider.go:221-231`), called by both `WithDelegation` (`agentauthoring/provider.go:238`, `capabilities/platform/provider.go:209`), takes subject and Via and refuses (`ErrNoSubject`, wrapped as `engine.ErrRefused`, before any call) unless Via is exactly the encoded value `"direct"`. Unknown Via and every `gateway:` value never delegate, including `gateway:direct`.

## 5. Marking and verification

- **Static credential:** the tokens file entry gets `"gateway": true` (`LoadTokens`, `config.go:447-479`; `DisallowUnknownFields` at `:460` already refuses unknown keys, so an old binary refuses a new file instead of ignoring the mark).
- **JWT credential:** a new setting `ROBOTELOS_GATEWAY_CREDENTIALS` lists account-qualified principal IDs, for example `acct_1/par_gw-shop`. A JWT credential is a gateway if its account and the ID after prefixing are in the list. The mark is in operator config, not in a token claim, so an identity provider cannot make a token a gateway.
- **Identity verifier:** built whenever JWT and the identity audience are configured, independent of label claims (decision 3). End-user tokens are JWT only. A static token is never accepted as an identity.
- **Separate audience (requirement, O4).** End-user identity tokens have their own audience (new setting, for example `ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE`, scoped by environment and fleet like the credential's, `config.go:517`), checked by a second verifier. It is required only when at least one credential is marked as a gateway, by either source: the config list or `"gateway": true` in the tokens file. When no credential is marked, a request carrying `X-Auth-Identity` is refused (401). Whenever an identity audience is set, each verifier refuses a token whose `aud` contains the other's audience: `aud` may be an array and `hasAudience` accepts any matching element (`protocol/server/auth/jwt.go:196`, `:255-267`), so a two-audience token would pass both today. Startup fails when a credential is marked and the identity audience is empty, and whenever a set identity audience equals the credential audience.
  - The delegation guard, the Via audit and the per-gateway aggregate limit depend on it: they are only as good as the server's decision "credential or end user".
  - Residual risk without it: an end-user token is also a valid credential. Presented alone in `Authorization` it authenticates as a direct login with `Via="direct"`: no gateway in the audit, outside the gateway's aggregate limit, and delegation allowed if the ID is `par_`+UUID. The other refusals below catch only known IDs and identical tokens.
- **Client binding (O8, replaced 2026-12-17, see the note at the top).** Each marked credential carries its allowed client IDs: in the tokens file `"identity_clients": ["shop-web", "shop-app"]`, in the config list `acct_1/par_gw-shop=shop-web|shop-app`. The token's client is `azp`, else `client_id`. Refused (401), also on refresh: both claims present and different, neither present, a client not listed, or an empty list (an entry without clients, or a marked tokens entry without `identity_clients`, is an empty list). Malformed entries fail startup (below). `protocol/server/auth/jwt.go` reads neither claim today, so this is new verifier code. Slice 1 first verifies that the issuer can mint the separate identity audience and emits one of the claims; if not, the slice stops and returns to the owner, with no weaker fallback.
- **A gateway credential is never an identity.** An end-user token whose account and ID are a marked credential is refused. The same token in both headers is refused.
- **ID collision.** An end-user ID equal to the ID of any static token, or of any marked credential, is refused (401). Without this, an end user with `sub=bot` becomes `par_bot` and joins the conversations of a configured `par_bot`. The collision between a direct JWT login and a static token exists today and is not changed here.
- **Unmarked credential with `X-Auth-Identity`:** refused (401), not ignored. This catches a forgotten mark.
- **Marked credential without `X-Auth-Identity`, or with a token that fails or names another account:** refused (401) on every route.
- **Startup fails closed** when: a list entry is not `account/id` or `account/id=client|client`, or names an empty client; `identity_clients` is not a list of non-empty strings, or is set on an entry that is not marked `"gateway": true`; the list is set without JWT; a static entry is marked and JWT is not configured; a credential is marked (list or tokens file) and the identity audience is empty; a set identity audience equals the credential audience; `ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS` is set without JWT (as today, `config.go:353-354`). *(Changed 2026-12-17: the client lists and the issuer check are replaced, see the note at the top.)*

One function in `protocol/server/auth` applies these rules for HTTP and gRPC metadata. `auth.HTTP` stays for a server without gateways, and the gateway uses the new function on every route (section 7).

## 6. Refresh and per-request checks (requirement a)

Today `refresh_auth` re-authenticates one token with the credential authenticator and compares `SameIdentity` (`protocol/server/expiry.go:73-82`, wired at `runtime/dataplane/gateway/gateway.go:120`). Under the new principal a refresh with only the end user's token would pass as a direct principal with the same ID and account. That is closed so:

- `RefreshAuthRequest` (`protocol/wire.go:463-465`) gets `identity_token`. A direct connection sends `token` only, as today.
- On a gateway connection the server requires both. `token` must authenticate as the same marked credential (`Via`), and `identity_token` as the same end user and account, with a client listed for that credential (O8). Otherwise `not_authenticated`; the connection keeps its old expiry (as today, `expiry.go:58-59`). *(Changed 2026-12-17: the client lists and the issuer check are replaced, see the note at the top.)*
- On a direct connection a refresh with `identity_token` is refused.
- The new expiry is the earlier of both tokens.
- SSE: every `POST /v1/rpc` authenticates again and compares `SameIdentity` with the stream's principal (`protocol/transport/httpsse/server.go:392-398`). With `Via` in the comparison, a POST with only the end user's token, or through another credential, gets "unknown connection". `X-Auth-Identity` is already forwarded between pods (`httpsse/routing.go:93`).

## 7. Routes and transports

| Route | Auth today | Change | Checked |
|---|---|---|---|
| HTTP `/v1/rpc` and `/v1/stream` (SSE) | `cfg.httpAuth()`, identity only if set (`protocol/server/serve/serve.go:93-97`, `:170`) | new rules; `Via` in the per-POST check | read |
| WebSocket `/v1/ws` | same, once at upgrade (`serve.go:201`) | new rules; refresh needs both tokens | read |
| gRPC | `grpcbind.FromAuthWithIdentity` (`serve.go:126`, `protocol/transport/grpcbind/grpcbind.go:76-94`) | new rules on metadata | read |
| A2A | `auth.HTTP(authn)`, no identity (`a2a_route.go:31`); reads only `p.Account` (`runtime/dataplane/internal/a2abinding/binding.go:118-137`) | new rules; a marked credential without a token is refused | read |
| Inspect | `auth.HTTP(authn)` (`inspect_route.go:24`); participant is `p.ID` | new rules; participant is the end user | read |
| Voice | the voice gateway dials with the person's own `RobotelosToken` (`voice/app/gatewaycmd/run.go:122`, `:133`), a direct login | none | read; not run |
| MCP API | `mcpserver` talks to the Control API with its own clients (ADR 0029 decision 9), not to this gateway | none | read `main.go:95-98` only |

## 8. Rights (requirement c)

| Place | Today | After |
|---|---|---|
| Tenant isolation: row level security, agent directory, A2A cards (ADR 0023 decision 4) | credential's account | **credential's account** (unchanged) |
| Conversation membership, sender, owner, receipts, inspect | credential ID | **end user** |
| Advance a run: answer, approve, change, replan, resume (ADR 0029 decision 8, ADR 0050 decisions 3, 7) | starter's subject, so the credential | **end user, through the same path** (section 4) |
| Answer a protocol-server approval or choice (button or text) | participant ID in `Responders` | **responder, through the agent's `owner_via` path**; empty `owner_via` counts as direct (section 4, O7) |
| Reduce a run: suspend, abandon, put a question aside | starter's subject | **end user, any path** (O6) |
| Personal agent and rollout subject match (ADR 0023 decision 5; `configprovider/engine.go:28`, `releaseagent/agent.go:114`) | credential ID | **end user** |
| Delegated Control API calls (ADR 0029 decisions 3, 5) | subject is the credential's ID; acts if it is `par_`+UUID, else refused | **only for `Via="direct"`**; gateway and unknown-path runs refused before any call (section 4, O1) |

## 9. Limits (requirement d)

The per-principal key (`limits.go:160`) becomes the end user. So a second set of counters is kept per gateway credential (key: account and the encoded `Via`, `gateway:<credential ID>`): connections and command rate, checked after the per-user one. A refusal names which limit was hit. New settings: `ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_GATEWAY`, `..._COMMAND_RATE_PER_GATEWAY`, `..._COMMAND_BURST_PER_GATEWAY`; zero selects a default, negative turns it off, as for the existing ones (`newPrincipalLimits`, `limits.go:44-74`). Defaults (O3): 10 times the per-principal defaults (`limits.go:21-23`), so 200 connections, 200 commands per second, burst 400; tuned with `robotelos.limit.rejected`. A2A keeps its per-account limit (`a2abinding/binding.go:124`). This limit holds only with the separate audience (section 5).

## 10. Existing data and cut-over

- Conversations, receipts and runs created before the change carry the credential's ID as owner, member, sender and run subject, and no `via`. After the change no end user is a member, so they are "unknown conversation" (`session.go:338-342`). The credential cannot act as itself any more (section 5). Not migrated: nothing records which end user was behind a past call.
- **In-flight runs without a stored Via** (gateway and direct alike) lose delegation and cannot be advanced by any command (unknown Via, section 4). A direct run can still be suspended or abandoned by its subject (O6, section 4). Their open questions and approvals lapse at their expiry (`robotelos_engine_waits.expires_at`; protocol-server obligations after `s.ttl`, default 15 minutes, `server.go:281-282`).
- **Agents added before the change** have an empty `owner_via`. It counts as direct (O7): their protocol-server approvals and choices stay answerable by the owner through a direct login and are refused through a gateway path.
- **No run-level expiry.** `robotelos_engine_runs` has `lease_until` and `wake_at`, no expiry (read: `db/migrations/20261113130000_goals_and_engine.sql:85-88`); a waiting run wakes at its earliest open wait's expiry (`engine.go:356-357`). A run that nobody may command stays until the engine ends it.
- **Retries.** Receipts are keyed by sender (`commands.go:146`, `:261`), and `get_receipt` looks them up by the caller's ID (`session.go:678`). After the cut-over a lookup for a command sent before finds nothing, because the receipt carries the credential's ID: for a create it answers "no receipt for this command" (`session.go:726-727`), so the client resends and the create is applied twice; for a command on an existing conversation it answers "unknown conversation" (`session.go:724-725`), and the resent command is refused the same way. Across the cut-over only a create command can be applied twice. So gateway traffic is drained for at least the client retry horizon before the change is enabled.
- A gateway that sends `X-Auth-Identity` today is refused after the upgrade until its credential is marked and its end-user tokens carry the identity audience. The operator marks credentials in the same deploy.

Operator steps: list gateway credentials; mark them, each with the client IDs of its end-user tokens (O8); configure the identity audience and have the issuer mint end-user tokens for it with `azp` or `client_id`; drain gateway traffic; deploy; check the 401 metric (`robotelos.auth.requests` result `denied`). Decided (O2): old gateway-owned conversations stay in the database and are unreachable. *(Changed 2026-12-17: the client lists and the issuer check are replaced, see the note at the top.)*

**Runs without a subject.** ADR 0050 open question 2 (whether `engine.Submit` refuses an empty subject) is still open; `submit` does not require one (`submit.go:88-89`). Whether any production path creates such a run is **not verified** (`goalagent` sets `Principal = last.Sender`, `agent.go:90`; whether a sender can be empty was not traced). Such a run cannot be commanded by any person (section 4) and never delegates (empty subject and unknown Via are both refused).

## 11. Build slices, in order

Each slice starts with a failing test. Integration tests run with a real database and a real gateway configuration, not a mocked authenticator (as `gateway_identity_integration_test.go`).

1. **Marking, audiences, clients and refusal.** First step, before code: verify that the issuer can mint end-user tokens with the separate identity audience and emits `azp` or `client_id`; if not, stop and return to the owner (no weaker fallback). Then config, tokens file, client lists, startup validation, the second verifier, the shared auth function. Tests: each startup error, including malformed client lists, including an empty identity audience with a credential marked only by the list and with one marked only in the tokens file, and an identity audience equal to the credential audience; startup succeeds without an identity audience when nothing is marked, and then a request with `X-Auth-Identity` is refused; a token with both audiences refused by both verifiers; an end-user token in `Authorization` refused; unmarked plus header refused; gateway credential token as identity refused; collision refused; marked without token refused on `/v1/rpc`, `/v1/stream`, `/v1/ws`, gRPC, A2A and inspect, with no engine call; token of another account refused; client binding: listed `azp` accepted, listed `client_id` without `azp` accepted, `azp` and `client_id` different, neither present, client not listed and empty list each refused; direct login and unmarked credential without header unchanged. *(Changed 2026-12-17: the client lists and the issuer check are replaced, see the note at the top.)*
2. **End user as principal, durable Via.** `WithIdentity` sets `ID`, `Display`, `Via`, `ExpiresAt`; direct sets `Via="direct"`; `SameIdentity` with `Via`; `via` on message and participant events; `owner_via` on an added agent's participant content (O7), with the field added to the wire schema (`ParticipantContent` allows no extra fields) and to `protocol-v1-proposal.md`; adding an agent with an empty adder `Via` refused; the mock server and direct `Server.Serve` callers set `Via="direct"`; A2A and inspect on the new function. Tests: two end users behind one credential, B cannot subscribe to, post in, or inspect A's conversation; owner and participant are A's `par_` ID; stored events carry `via="gateway:<credential ID>"`; an agent added through a gateway carries `owner_via="gateway:<credential ID>"`, one added by direct login `owner_via="direct"`; an agent add with empty `Via` refused; receipts keyed per user; direct login unchanged with `via="direct"`.
3. **Engine and obligation path check.** `Origin.Via`, `Call.Via`, the checks of section 4 including the `owner_via` rule for protocol-server approvals and choices, Via recorded with decisions and answers. Tests: a gateway run's answer, approval, change, replan and resume refused from a direct login of the same subject and accepted through the same credential; another credential refused; a run with unknown Via refused for all advancing commands; suspend, abandon and `CancelWait` by the subject through any path accepted, by another subject refused, with no subject refused; the recorded decision carries Via. Obligations (O7): a direct login of the owner cannot answer a gateway-owned agent's approval or choice (button and text), also when member B posted the trigger by direct login, while the owner through the gateway can; an unknown answering `Via` refused; `owner_via` survives a re-append by another participant (rollover, leave); a pre-change agent (empty `owner_via`) is answerable by its owner via direct and refused via a gateway `Via`.
4. **Delegation guard.** `UserIDOf` with Via. Tests: gateway run and unknown-Via run refused before any call, for both providers; a gateway credential whose ID is literally `direct` (a static token, `"gateway": true`) yields `Via="gateway:direct"`, is not treated as direct by `SameIdentity`, the engine checks or the limit key, and its runs never delegate; direct run unchanged.
5. **Refresh.** Wire field, server rules including the client binding, SSE per-POST check. Tests: both tokens accepted, expiry is the earlier; user token alone, credential alone, another end user, another credential, an identity token of an unlisted client refused; identity token on a direct connection refused; SSE POST with only the user token, or through another credential, refused. *(Changed 2026-12-17: client binding is replaced, see the note at the top.)*
6. **Limits.** Aggregate per credential. Tests: per-user limit hit by one user; aggregate hit by many users each under their own limit; release on disconnect.
7. **Docs and cut-over.** Config docs, operator steps; tests that an old gateway-owned conversation is unknown to an end user, that a pre-change run (no Via) is neither advanced nor delegates, and that a pre-change agent (empty `owner_via`) is answerable by its owner via direct and refused via a gateway `Via`.

## 12. Decided (2026-12-16)

The owner accepted every recommendation. Nothing is open here.

- **O1. Delegated Control API calls.** Only `Via="direct"` delegates (section 4). Follow-up, later: acting as the end user with their own live rights, as ADR 0029 allows for a direct login, once the separate audience (O4) is built.
- **O2. Old gateway-owned conversations.** No migration; unreachable after the cut-over (section 10). Follow-up, later: a close command.
- **O3. Aggregate limit defaults.** 10 times the per-principal defaults: 200 connections, 200 commands per second, burst 400; tuned with `robotelos.limit.rejected` (section 9).
- **O4. Separate identity audience.** A requirement (section 5); without it the delegation guard, the Via audit and the aggregate limit can be bypassed with an end-user token.
- **O5. Marking JWT credentials.** By config list, not a token claim (section 5).
- **O6. Reducing commands** (suspend, abandon, `CancelWait`) compare the subject only, on any path; they only reduce effects, and pre-change direct runs stay stoppable (section 4).
- **O7. Protocol-server approvals and choices.** Answered only through the path stored as the agent's `owner_via`; an empty `owner_via` (pre-change) counts as direct; reading and membership stay keyed on ID (section 4). Built in slices 2 and 3.
- **O8. Client binding (replaced 2026-12-17, see the note at the top).** Each marked credential lists its allowed clients; refusal rules in section 5. `protocol/server/auth/jwt.go` reads neither `azp` nor `client_id` today, so this is new verifier code. Whether the issuer emits either claim is not verified; slice 1 checks it first and stops if not. Residual risk it closes: any gateway credential could present any end-user token of its account that carries the identity audience, including one minted for another gateway's client, and so act as that user through its own path.

## 13. What is not verified

- That any deployment shares one credential across end users.
- That a gateway user can reach a delegating capability today.
- Whether any production path creates a run without a subject (section 10).
- That the issuer used by gateways can mint end-user tokens with a separate audience, and whether it emits `azp` or `client_id` in them (O8). *(Changed 2026-12-17: the client lists and the issuer check are replaced, see the note at the top.)*
- Whether external gateway products can send a second token on `refresh_auth`.
- The voice and MCP API rows: read, not run. The `ui/` and web client paths were not checked.
- How every engine command, answer and decision row stores Via (column or recorded body) is left to slice 3.
- Nothing was built or run; all line numbers are from `main` at b0961394.
