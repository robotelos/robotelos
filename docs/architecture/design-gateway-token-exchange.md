<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: end-user identity tokens by token exchange

> Status: PROPOSED | 2026-12-17 | Built: nothing | Issue robotelos/robotelos#521. Written on the owner decisions of 2026-12-17 (section 2). Code read on `main` at debe286e; every file:line was read. Nothing was built or run. It would change parts of the accepted [design-gateway-end-user-identity.md](design-gateway-end-user-identity.md) (TARGET); section 9 lists each change. Until the owner accepts it, the accepted text holds.

## 1. Why

Slice 1 of the accepted design starts by verifying that the issuer of end-user tokens can mint a separate identity audience (O4) and emits `azp` or `client_id` (O8); if not, the slice stops. By reading, no issuer in the repository does this: the control plane signs conversation tokens for members only, with the conversation audience and without `azp` or `client_id` (`runtime/controlplane/internal/conversationaccess/issuer.go:134`, `:152-155`; claims in `token.go:15-26`). Each tenant's own identity provider is not under our control. This design makes the control plane the issuer of end-user identity tokens, by token exchange (RFC 8693) against identity providers that tenants configure themselves.

## 2. Owner decisions (2026-12-17)

1. Use token exchange (RFC 8693).
2. Tenants configure their own identity providers.
3. Participant IDs are separate per account and per issuer.
4. The identity provider is configured per gateway (one exchange client per gateway, section 4).
5. Improve on the TypeScript predecessor where needed (table below).

| Predecessor weakness (earlier TypeScript service; reported from an earlier reading, not re-read here) | Here |
|---|---|
| Nothing verified when a provider was saved | Discovery and JWKS fetched and validated at save, through the SSRF guard; a verify command (section 4) |
| A subject token passed with `aud` **or** `azp` | `aud` must contain the client's expected audience **and** `azp`/`client_id` must be in the client's allowed list (section 5) |
| Trailing slash stripped from the issuer, which was then compared exactly | No normalisation anywhere; stored and compared byte for byte |
| Configuration and secret changes not audited | Every change audited in the same transaction (`core.Audit`, `runtime/controlplane/core/core.go:307-325`) |
| Secret rotation without grace | Two active credentials per client (section 4) |
| Issued tokens not revocable | **Not fixed either**: only the short lifetime bounds them (section 8) |

## 3. IdentityProvider (account resource)

- **Name:** immutable; not reusable after delete within the account.
- **Issuer:** immutable; unique among the account's providers; stored and compared exactly, no trailing-slash or case normalisation. Two accounts may register the same issuer; their parties stay separate (section 6).
- **Fetched at save:** `<issuer>/.well-known/openid-configuration`; its `issuer` must equal the configured value exactly; its `jwks_uri`, then the JWKS. Optional explicit `jwks_uri` for an issuer without discovery. The JWKS must hold at least one asymmetric signing key (RS, PS, ES or EdDSA family) with a key id; symmetric keys are ignored. A failure refuses the save with the reason.
- **SSRF guard:** every fetch (save, verify, refresh) dials through the operator `mcpclient.Policy`: https only unless the operator allows http; no private, loopback, link-local or reserved address, judged on the resolved address at dial time. `dialControl` is unexported today (`runtime/controlplane/mcpclient/guard.go:141`, used only at `client.go:156`); this design exports it as a guarded dialer (for example `Policy.Dialer(timeout) *net.Dialer`) with the same tests. URL check: `Policy.CheckURL` (`guard.go:107-136`).
- **Fetch limits** (pattern of `runtime/internal/intakegrant/fetcher.go:66-84`, which has no SSRF guard because its URL is operator config): no redirects; 64 KiB per document; 5 s timeout; cache 5 minutes per replica; an unknown `kid` refetches at most once per 30 s per provider; a failed fetch is not cached as "no keys" past its retry gap.
- **`create_parties`:** default on (ADR 0036 decision 8). Off: an unknown subject is refused; known ones still exchange.
- **Maximum subject-token age:** default 1 hour, at most 24 hours (section 5).
- **Enabled** flag.
- The expected audience and the allowed client IDs are not provider settings: they belong to each exchange client (section 4), so gateways sharing one provider are each bound to their own `azp`.
- **Rights and audit:** account admin permission for every write; every change is audited by `core.Audit` in the same transaction; a save without a change writes nothing (no version, no audit row).
- **Delete:** refused while an exchange client uses the provider; party identities of the issuer stay, disabled (section 6).

## 4. ExchangeClient (account resource), one per gateway

- **Bound at create, immutable:** one account, one IdentityProvider of that account, one environment (`dev`, `stg`, `prod`) and fleet, and one **gateway credential ID**: the principal ID of a gateway credential of the same account, in the form the data plane computes (`par_` prefix; `protocol/server/auth/jwt.go:205-207`). At most one enabled client per (account, gateway credential ID). The control plane cannot check that the operator marked that credential (section 9, known gap); an unmarked one makes every token useless, not dangerous (accepted design section 5: unmarked plus header is refused).
- **Subject-token binding, both required, mutable, every change audited:**
  - *Expected audience:* one string the subject token's `aud` must contain.
  - *Allowed client IDs:* a non-empty list; the subject token's `azp`, else `client_id`, must be in it. Two gateways on one provider list different client IDs, so a token minted for gateway A's application is refused at gateway B's client.
  - At save the expected audience must not be one of the allowed client IDs, and no client ID may be allowed on two exchange clients of the same provider, so gateways are kept apart by construction. An ID token's `aud` names the client ID, so section 5 refuses any subject token whose `aud` contains an allowed client ID.
- **Client authentication** (decision 12b): either
  - *client secret:* 32 random bytes, shown once, stored as SHA-256 only. No slow password hash, deliberately: the secret has 256 bits of entropy, so a slow hash adds no protection and turns every request into CPU work an attacker can force. Compared in constant time. Or
  - *`private_key_jwt`* (RFC 7523): the client registers up to two public keys, each with its asymmetric `alg` pinned at registration (RS, PS, ES or EdDSA family; never `none` or HMAC); nothing secret is stored server-side. The assertion must have header `alg` equal to the key's pinned `alg`; `iss` = `sub` = the client ID; `aud` = exactly the token endpoint URL, a setting validated at startup (absolute https URL; the endpoint refuses to start without it); `exp` required and at most 60 s ahead; `jti` required, at most 128 bytes. The `jti` is stored only after the signature verifies, so an unauthenticated caller cannot fill the store. **Replay store:** an unpartitioned table with a unique key (client, `jti`) and the assertion's `exp`, row level security per account; the request role only inserts, and a unique violation is a replay (`invalid_client`). Expired rows are purged by the maintenance job of section 5 (decision 12g).
- **Rotation:** up to two active secrets (or public keys) at once; add the new one, switch the gateway, remove the old one. Each step audited.
- Secrets are never returned through MCP or in `apply -f` output, and never logged.
- **Verify command:** takes an exchange client and a token, runs every subject-token check of section 5 for that client and its provider, and reports which check failed. It issues nothing, creates no party and writes one row to the attempt table of section 5 (marked as a verify), without the token. Only for account admins; the reason is never returned by the exchange endpoint.
- Update (expected audience, allowed client IDs), disable (immediate, section 8) and delete; admin permission; audited like section 3.

## 5. The exchange endpoint (control plane)

`POST /oauth2/token`, registered on the control plane mux next to the JWKS (`runtime/controlplane/internal/server/accounts.go:187-191`), outside the member authentication of the Control API.

1. **Only** `grant_type=urn:ietf:params:oauth:grant-type:token-exchange`. `subject_token_type` must be `...:token-type:access_token` or `...:token-type:jwt`. ID tokens are not accepted (they are meant for the client, not for another party); this is enforced by the token's content (step 4), not by the declared type. `actor_token` is refused. A `requested_token_type`, `audience` or `resource` parameter is refused unless it equals what the client is bound to.
2. **Rate limit before any identity provider call.** The control plane has no rate limiter today (none in `accounts.go`). Proposed: a per-source limit on requests that fail client authentication or are malformed (default 10/s, burst 20), then client authentication, then a per-client limit on authenticated requests (default 50/s, burst 100), all configurable. Failed authentication does not count against the client's own budget, so an outsider cannot exhaust a gateway's budget by naming its client ID. **Source** = the connection's `RemoteAddr`, or the `X-Forwarded-For` entry selected by a configured trusted-proxy count (counted from the right; default 0 = header ignored). Behind an ingress with the default, every caller has the ingress's address and shares one bucket, so an outsider sending bad requests can lock out valid gateways: operators behind a proxy must set the count. State is in memory per replica, so the effective limit is replicas times the setting (decision 12f). A refusal is 429 with `Retry-After`.
3. **Client authentication** as in section 4; a disabled or unknown client, a bad secret or a bad assertion is `invalid_client` (401).
4. **Subject token:** JWT only; `alg` from the asymmetric list of section 3 and equal to the key's `alg` (no `none`, no HMAC); key chosen by `kid` from the provider's JWKS; `iss` equals the provider's issuer exactly; `exp` required and in the future; `iat` required, not in the future, not older than the provider's maximum age; `nbf` honoured; leeway 30 s; `sub` non-empty, at most 255 bytes; `aud` contains the client's expected audience **and** the client from `azp`, else `client_id`, is in the client's allowed list; both present and different, or neither present, is refused. A token whose `aud` contains one of the allowed client IDs, and a token that carries `nonce` or `at_hash`, is refused as an ID token.
5. **State checked at every exchange:** provider and client enabled; the client's environment still enabled for the account and its fleet still active and granted, through the same `FleetResolver` as `conversationaccess.Issuer.Issue` (`issuer.go:54-56`, `:138`); party identity not disabled; party created only when allowed (section 6).
6. **Refusals carry no detail.** Every token or state refusal is `invalid_grant` (400) with no description; a malformed request is `invalid_request`. The reason is only in the attempt record and the verify command. Unavailable provider keys are 503: fail closed.
7. **Attempts.** Every attempt by an authenticated client is recorded for its account, accepted or refused: time, account, client, provider, outcome and internal reason, party ID if known, source; never the token. Requests that are malformed, name an unknown client or fail client authentication go only to metrics and a log line (source and reason; never the token, secret or assertion): attributing them to the named client's account would let an outsider write rows into any account. Tenants therefore do not see failed client authentications. This deviates from ADR 0036 proposed item 3 ("audit of every attempt"). At 50/s the recorded attempts are about 4.3 million rows per client per day, so they go to their own append-only table in the control database, partitioned by day, with row level security per account, and dropped after 30 days (configurable; decision 12g). `audit_events` (no retention, `db/control/migrations/20261117100001_control_plane_resources.sql:813-823`) keeps configuration changes only.
8. **Maintenance job.** Running as the migration role, as `robotelos_ensure_event_partitions` does for the journal (`db/README.md:145-147`), it creates day partitions ahead (default 7 days), drops attempt partitions older than the retention, and deletes replay-store rows whose `exp` has passed. The request role has no DDL right. There is no default partition: a missing partition makes the attempt insert fail and the request fails closed with 503, no token issued. Why not a default partition: rows in it block creating that day's partition (`db/README.md:148-149`) and cannot be dropped by day, so retention would stall unseen; a failing exchange is visible at once. The job alerts when fewer than 2 days lie ahead. Deleting attempt partitions and replay rows is an exception to the no-delete rule of `db/AGENTS.md` and needs the owner's approval (decision 12g); once built, the approved exception is recorded in `db/AGENTS.md`.

## 6. The issued identity token

| Part | Value |
|---|---|
| Signature | ES256 from the signing key ring (`signingkeys.Provider`, `runtime/controlplane/internal/signingkeys/signingkeys.go:187-196`). Never HS256: the endpoint refuses to start without an asymmetric signer, unlike `Issue`, which allows a shared secret outside prod (`issuer.go:128-133`) |
| `typ` header | its own, for example `robotelos-identity+jwt`. Both providers hard-code `typ: JWT` today (`signingkeys.go:71-72`; `signingkeys/openbao/openbao.go:201`), so `Provider` needs a way to set it |
| `iss` | the control plane issuer (the conversation token's, `issuer.go:106-108`) |
| `aud` | one value: `Audience(identityBase, environment, fleet)`, shaped like the conversation audience (`issuer.go:67-69`). The identity base is a new setting and must differ from the conversation and intake bases (`intakegrant.go:35-36`) |
| `sub` | the party ID |
| `account` | from the client registration, never from a claim of the subject token |
| `client_id` | the exchange client |
| `gateway` | the client's bound gateway credential ID |
| `jti`, `iat`, `exp` | `exp` = 5 minutes after issue, and never after the subject token's `exp` |

No `name` or role claim in this design; the data plane falls back to the ID as display name (`jwt.go:208-210`).

**Party identities** (answers ADR 0036 open item 2): a table in the control database, key (account, exact issuer, subject) to a random party ID `par_x` plus 26 base32 characters of 128 random bits. Never `par_` plus a UUID, so ADR 0029 decision 5 can never read it as a control-plane user, and it cannot equal a member's participant ID (`issuer.go:142-145`; `x` is not a hex digit). A `disabled` flag; row level security per account; the row is created at the first exchange when `create_parties` is on, concurrently safe (one row for one key). Removing a provider keeps its rows, disabled. A new provider with the same issuer does not re-enable them (decision 12h). The full party model of ADR 0036 (agent audiences, visibility, connections, linking, provisional parties, the `real`/`test` category of decision 12j) stays out.

## 7. Lifetime and load

A gateway re-exchanges before each identity token expires, so it makes about connections / 300 exchanges per second (100 000 connections: about 333/s). The per-client default of 50/s therefore carries about 15 000 connections per gateway; above that the operator raises it. Each exchange costs one client lookup, with `private_key_jwt` one replay-store insert, one party lookup (or insert), one fleet check and one attempt insert, and no provider call while the JWKS is cached. If the control plane, the provider's keys or the day's attempt partition are unavailable, no new identity token is issued and connections end at their token's expiry, within 5 minutes. That is fail closed by intent.

## 8. Revocation

- Disabling a provider, a client or a party identity stops new exchanges at once (checked at every exchange, section 5).
- An issued token stays valid until it expires: at most 5 minutes. A gateway connection then fails its next refresh (accepted design section 6).
- There is no `jti` revocation list. This deviates from ADR 0036 proposed item 3 and is decision 12d.

## 9. Changes to the accepted design

- **Section 5, identity verifier:** verifies only ES256 tokens from the control plane's published JWKS, with the control plane issuer, the identity audience and the new `typ`; never a shared secret, also on a non-prod gateway that verifies credentials with HS256 (`runtime/dataplane/gateway/config.go:514-525`). `sub` must start with `par_x`; `account`, `client_id`, `gateway` and `jti` are required. The data plane verifier reads no `typ` today (`protocol/server/auth/jwt.go`), so this is new code.
- **Section 5, separate audience (O4):** met by the identity audience of section 6. The issuer check of slice 1 is answered by construction; what remains to verify is that each tenant provider emits `aud` and `azp` or `client_id`, which the verify command and the E2 scenarios check.
- **Section 5, client binding (O8), replaced:** no operator list of client IDs. A marked credential accepts an identity token only if its `gateway` claim equals the presenting credential's principal ID, its `account` equals the credential's account, and `client_id` is present. `identity_clients`, the `=client|client` list syntax and their startup checks are dropped. The ID collision, "a gateway credential is never an identity" and all other rules of section 5 stay.
- **Section 6, refresh:** `identity_token` must pass the same `gateway` check against the connection's credential, with the same `sub`, `account` and `client_id` as the connection's first identity token; "a client listed for that credential" is dropped. SSE: each `POST /v1/rpc` re-verifies `X-Auth-Identity` including the `gateway` check; with 5-minute tokens a POST normally carries a newer token than the stream opened with, and `SameIdentity` (ID, account, `Via`) still matches.
- **Section 10, operator steps:** "mark them, each with the client IDs" becomes "mark them; the tenant creates one exchange client per marked credential". New for operators behind a proxy: set the trusted-proxy count (section 5).
- **Section 11, slice 1 tests:** the client-binding tests become: `gateway` claim of another credential, of another account's credential, missing, or an `account` mismatch refused; missing `client_id` refused; an identity token signed with the gateway's HS256 secret refused on a dev gateway; a ring-signed conversation token in `X-Auth-Identity` refused (audience and `typ`); a ring-signed identity token in `Authorization` refused. **Slice 5:** a refresh with an identity token whose `gateway` names another credential, or with another `client_id`, refused.
- **Section 12, O8** is replaced as above; **O5** (marking stays operator config) is unchanged.
- **Known gap:** the operator still issues and marks every gateway credential. No tenant machine credential exists (`docs/architecture/authorization/README.md:54`). Within an account, an admin decides which marked credential a client binds to.

## 10. Surfaces

| Operation | CLI | MCP | UI | `apply -f` |
|---|---|---|---|---|
| Identity provider: create, get, list, update, enable or disable, delete | yes | yes | yes | yes (`IdentityProvider`) |
| Exchange client: create, get, list, update (expected audience, allowed client IDs), disable, delete | yes | yes | yes | yes (`ExchangeClient`, without secrets) |
| Verify a token for an exchange client | yes | yes (the reason, never the token, in the result) | yes | no |
| Add or remove a client secret | yes (shown once) | **no**: a model must never see it | yes (shown once) | no |
| Add or remove a client public key (`private_key_jwt`) | yes | yes | yes | yes |
| Party identities: list, disable, enable | yes | yes | yes | no |
| Exchange attempts of authenticated clients: list | yes | yes | yes | no |

With client secrets, MCP lacks one operation by design; with `private_key_jwt` all surfaces are equal (decision 12b).

## 11. Build slices

Each slice starts with a failing test, seen red. Integration tests use a real PostgreSQL and a real control plane; the end-to-end scenarios use a real Keycloak as the tenant identity provider (the local stack's, `deploy/dev/keycloak/`) and run through the scenario runner.

- **E1. Identity providers.** Resource, versions, audit, guarded dialer, fetch limits, CLI, MCP, UI, `apply -f`. Tests: discovery `issuer` differs by a trailing slash, refused; issuer resolving to a private, loopback or metadata address, refused at save and at refresh (DNS rebinding through the dial check); redirect not followed; oversized document refused; JWKS with only symmetric keys refused; unchanged save writes nothing; non-admin refused.
- **E2. Exchange clients, verify command, endpoint, party identities, attempts, replay store, maintenance job, rate limit.** Tests: expected audience equal to an allowed client ID refused at save; updating audience or client IDs audited, an unchanged save writes nothing; two clients on one provider: a subject token whose `azp` is allowed for gateway A's client refused at gateway B's client; verify reports each failing check and creates nothing; first exchange creates one party, also for concurrent first exchanges; `create_parties` off refuses an unknown subject; same subject under two issuers or two accounts gives different parties; issued token has every claim of section 6 and `exp` not after the subject token's; authenticated accepted and refused attempts recorded for the account; an unknown client or a failed client authentication writes no row in any account and is counted in metrics; per-client and per-source limits, and failed authentication not counted against the client; `X-Forwarded-For` ignored with the default count, and with count 1 the rightmost entry used and spoofed entries to its left ignored; a missing day partition gives 503 and no token; the job creates partitions ahead, drops those past retention and purges expired replay rows; the request role cannot create or drop partitions; secret rotation with two active secrets.
- **Attack tests (E2):** `alg: none`; HS256 signed with a provider's public key (algorithm confusion); `kid` not in the JWKS (one refetch, then refused, no second fetch within 30 s); wrong issuer, also with a trailing slash; wrong audience; `azp` not allowed; `azp` and `client_id` different; neither present; expired, future `iat`, too old; a real Keycloak ID token as subject (its `aud` is the client ID, and it carries `nonce` or `at_hash`); replay of a valid subject token after the provider, client or party was disabled; an issuer that resolves to an internal address; a client of account A naming a gateway credential of account B, and the data plane refusing its token presented by B's credential; client of another account; every refusal body identical. **`private_key_jwt`:** a third public key refused; assertion `alg` other than the key's pinned one, or HMAC; `iss` or `sub` not the client ID; `aud` not exactly the endpoint URL (also a trailing slash); `exp` missing or more than 60 s ahead; `jti` missing or too long; a replayed `jti` refused; an assertion with a bad signature stores no `jti`.
- **E2E (Keycloak):** a gateway exchanges a Keycloak user's token and opens a conversation as the party; two users behind one gateway cannot see each other's conversations; disabling the client ends the connection within 5 minutes.
- **Then** the accepted design's slices 1 to 7, with the changes of section 9.

## 12. Open owner decisions

- **(a) Replace O8 by the `gateway` claim.** Recommended: yes; the binding then lives where the token is made and needs no second list. Alternative: keep the operator list of client IDs per credential.
- **(b) Client authentication.** Recommended: `private_key_jwt` with the rules of section 4, because the security preference holds, nothing secret is stored server-side, and MCP parity is full. Cost, honestly: each gateway must sign a short assertion per exchange (a JWT library, key storage and rotation on the gateway's side), and the endpoint keeps a replay store of assertion `jti`s for their lifetime (at most 60 s). Alternative: client secret as in section 4, simpler to integrate.
- **(c) Token lifetime 5 minutes.** Recommended. Shorter raises the exchange rate; longer widens the revocation gap.
- **(d) No `jti` revocation list.** Recommended for now; add one if a shorter-than-5-minute stop is ever needed.
- **(e) `create_parties` default on.** Recommended (ADR 0036 decision 8).
- **(f) Rate-limit state per replica.** Recommended now (no shared store exists; a database counter adds a write per request); the setting is documented as per replica.
- **(g) Deleting old rows, an exception to the no-delete rule of `db/AGENTS.md`:** (1) dropping attempt day partitions older than 30 days (own partitioned table), (2) purging replay-store rows whose `exp` has passed; both by the maintenance job of section 5 only. Recommended: approve; the exception is recorded in `db/AGENTS.md` when built. Alternative: keep all rows (about 4.3 million attempt rows per client per day at the default limit, and a replay store that only grows). Legal review of the 30-day period is open.
- **(h) Party identities of a deleted provider** stay disabled, and a new provider with the same issuer does not re-enable them; re-enabling is an explicit admin action. Recommended.
- **(i) Unmarked credential named by a client.** Recommended: allowed (the control plane cannot see marks); the client list shows a warning only if a later operator interface exposes the marks.
- **(j) `real`/`test` party category** set by the server (ADR 0036 proposed item 3). Recommended: later, with test parties, not in this core; until then every party is treated as real.

## 13. Not verified

- The predecessor weaknesses of section 2: from an earlier reading, not re-read for this document.
- That Keycloak access tokens carry `azp` by default and an `aud` only with an audience mapper: from its documentation, not checked here.
- Keycloak before version 24 put `nonce` in access tokens; such tokens would be refused as ID tokens. From memory of its release notes, not checked here.
- Providers whose API audience equals the client's application ID (the same value in `aud` and `azp`) cannot be configured: the save refuses an expected audience that is an allowed client ID. Which providers do this was not checked.
- That external gateway products can perform `private_key_jwt` or re-exchange every 5 minutes.
- How the operator's ingress fills `X-Forwarded-For`, and so which trusted-proxy count is right.
- Database and CPU cost of 50 exchanges per second per client: not measured.
- How the data plane's identity verifier is configured (a second JWKS URL or the existing one): left to slice 1.
- Nothing was built or run; line numbers are from `main` at debe286e.
