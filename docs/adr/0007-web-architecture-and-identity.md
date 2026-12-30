# ADR 0007: Web architecture and identity

> [ADR 0060](0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) amends this: "Robotelos does not store credentials" (decision 3) is about logins. A provider token of a person is stored in the fleet.

- **Status:** Proposed, 2026-11-13. The shape (Go control API, embedded React app, identity through standard OIDC) follows the project owner's direction; the choice of a default identity provider (decision 4) and the open questions at the end are not settled.
- **Implemented:** partly (2026-11-25). The embedded React app is superseded by ADR 0012. Identity by tokens of an OIDC provider is built (`protocol/server/auth`, service `Accounts`). Decision 4 (a default identity provider) and the open questions were not checked.
- **Date:** 2026-11-13
- **Scope:** How the product's web surface (accounts, members, invitations, API keys, agent definitions, the user interface) is built in the open-source repository, and how users are identified. Not the conversation protocol (see the protocol proposal) and not the execution engine (ADR 0002).
- **Evidence:** a read-only survey of the earlier version (2026-11-13), the project's own `auth` package, and public pages read through a fetch agent: Better Auth and the starter kit's documentation, the Zitadel licence FAQ, the `supabase/auth` and `netlify/gotrue` repositories. Items marked *unverified* come from memory or from material that was not read.

## In short

**Problem.** The old web UI was built on a commercial starter kit and on Supabase, coupled through hundreds of files. That code cannot go into an Apache-2.0 repository, and a paid licence would block contributors and self-hosters.

**Options.**

- Better Auth
- Zitadel as the only identity provider
- Keep Supabase
- A Go control role with a REST API, and an external OIDC identity provider

**Decision.** A Go control role offers a versioned REST API with an OpenAPI description. Identity comes from an external OIDC provider, Keycloak by default, and Robotelos stores no passwords. The web part of this record was later refined by [ADR 0012](0012-react-web-and-go-backend.md).

## Context

Robotelos is to be open source under Apache-2.0. The current web UI is a Next.js application built on a commercial starter kit and on the Supabase platform. The survey found the coupling to be deep: 859 files import `supabase-js`, 517 files use `auth.uid()` (row level security in SQL), 214 files are Next server actions, 180 call `.rpc(`, 614 migrations exist, and 140 files reference `auth.users` with 279 foreign keys. The kit's code cannot go into an open repository, and a licence that costs money is a barrier for contributors and self-hosters. Everything therefore has to be rebuilt or migrated step by step.

The Go platform already has what a multi-tenant product needs underneath: accounts as the tenant, row level security keyed on `robotelos.account_id`, a JWT/JWKS authenticator (`protocol/server/auth`), and a gateway that refuses to run on a role that bypasses the policies.

Well-known Go platforms share one shape: a Go server as the core, a statically built single-page app served by the same binary or a thin Go server, identity either built in or delegated through OIDC, and a tenant boundary (namespace, organisation, project) enforced by the API. Examples, partly from memory: Temporal (SvelteKit UI served by a Go `ui-server`, namespaces), Grafana (Go with a React app, organisations), Argo CD (Go with a React app, Dex, RBAC), Kubernetes (namespaces, RBAC, OIDC). None of them renders its application on a Node server.

## Decision

1. **A Go `control` role with the web app embedded.** `control` offers a versioned, resource-oriented REST API (`/v1/accounts/{id}/…`) with a generated OpenAPI description, and serves the user interface as static files with `go:embed`, so a self-hoster runs one binary. No server-side rendering of the application. A marketing site stays outside this repository (Hugo today).
2. **The user interface is a React single-page app** built with Vite, TanStack Router and Query, shadcn/ui (MIT) and Tailwind, in this repository. Its API client is generated from the OpenAPI description. **No code from the commercial starter kit, in any form, enters the open repository.**
3. **Robotelos does not store credentials.** Users sign in with an identity provider; Robotelos accepts only what the provider asserts, as an OIDC login for the web app and as a JWT checked against the provider's JWKS for programs and the gateway. Robotelos stays an OIDC relying party, as the PRD requires (the runtime is not an identity source, PRD 5.2).
4. **The identity contract is provider-neutral, with reference providers.** Robotelos is written so that any compliant provider works, and this is proven by tests, not claimed (see "What the contract needs"). Reference providers, to be run against the same conformance test:
   - **`supabase/auth` as a stand-alone service.** MIT, written in Go, active. It keeps today's users, password hashes, MFA factors and OAuth links usable because it is the same code, so it gives the smoothest migration from the earlier version. Recommended as the quick-start default *(open decision 1)*.
   - **Keycloak** (Apache-2.0, Java): the usual enterprise choice; per-customer realms map to per-customer single sign-on.
   - **Zitadel** (Go): native organisations and a close fit to the account model, but AGPL-3.0 since version 3 (see below).
   Better Auth (MIT, TypeScript) is also acceptable as a provider, but not in the open core, because it needs a second language runtime.
5. **Accounts, memberships and roles are Robotelos's own data** in `control`'s tables, under row level security, whatever the provider. The provider says who the person is; Robotelos decides which accounts they belong to and with which role. Authorization starts as a role table checked by API middleware (subject, verb, resource, account); a policy engine (Casbin, OpenFGA) is added only when that stops being enough.
6. **Open core boundary.** Billing, the marketing site, a content system and anything only the hosted offering needs live in a separate, private repository.
7. **Migration is incremental.** Both systems run side by side behind a reverse proxy that routes by path. Order: inventory of features (keep, rebuild, drop), then `control` with accounts and members and no user interface, then the first screens of the new app (login, account switcher, one real feature), then area by area, with Supabase and Next.js switched off last. Users keep their UUIDs, so existing foreign keys remain valid during the move.

## What the contract needs (what must be built so Keycloak, Zitadel and others plug in)

Today `auth.JWT` reads three flat string claims. To be provider-neutral:

1. **OIDC discovery.** Configure an issuer URL; the JWKS location comes from `/.well-known/openid-configuration`. Several issuers at once (for example one Keycloak realm per customer), each mapped to an account or to a claim rule.
2. **Configurable claim mapping,** including nested paths and arrays (Keycloak `realm_access.roles`, Zitadel `urn:zitadel:iam:org:id`, Entra `tid`), for the participant id, display name, account and roles. Mapping lives in configuration, not in code.
3. **A pluggable account resolver.** Either the account comes from a claim, or the token carries only the subject and `control` looks up the memberships and takes the account from the request or the active selection. The second is the default, because an account switch should not require a new token.
4. **Algorithms.** RS256 and ES256 exist; add EdDSA (Better Auth's default) with the standard library.
5. **The web login** is an authorization-code flow with PKCE against any configured provider, with the session kept in an httpOnly cookie by `control`. Logout and, where offered, back-channel logout.
6. **Provisioning.** Create the user and membership on first login from the claims; for enterprises, SCIM later.
7. **Machine identities** (API keys, service accounts) are issued and revoked by Robotelos itself and do not depend on a provider.
8. **A conformance test** that starts each reference provider in a container (Testcontainers), signs a user in, and checks claim mapping, account resolution, expiry and refusal. A provider is "supported" only when it passes.
9. **A recipe per provider** (for example the Keycloak protocol mapper, the Supabase custom access token hook) in the documentation.

## What can be taken from `supabase/auth`, and Netlify GoTrue

- **`supabase/auth`** is MIT-licensed (copyright Supabase; its README says it is based on Netlify's GoTrue). It has email and password, magic link, one-time codes, phone, 18 OAuth providers, SAML, MFA with TOTP and WebAuthn, anonymous sign-in, asymmetric JWT keys, an admin API, rate limiting, CAPTCHA and OpenTelemetry. It runs stand-alone with its own migrations and `GOTRUE_*` settings. Its README says it is not meant to be used as a Go library and promises no stable Go API; it has about 150 dependencies and a different stack from ours (chi, pop, logrus).
  - Code may be copied under MIT if the copyright and permission notice are kept (the repository already has `LICENSES/MIT.txt` for REUSE). **Copying the service wholesale is not advised:** every upstream security fix would be ours to carry. Run it as a separate process and depend only on its HTTP API and its tokens. Copy at most small, self-contained pieces, with attribution.
  - It is single-tenant per instance (its inherited multi-instance mode is declared unsupported), which is fine here because tenants live in Robotelos's tables.
  - Risks: releases seen were release candidates (*a stable release was not confirmed*), and single-vendor control.
- **Netlify GoTrue** (`netlify/gotrue`) is not suitable: no releases, its README describes MySQL, and `supabase/auth` is its maintained descendant. *The archived flag was not confirmed.*

## Why not the alternatives

| Option | Reason against, for the open core |
|---|---|
| Better Auth | Good library, MIT, JWT and organisation plugins; needs a Node service next to a Go platform, and gives no migration path for existing password hashes and factors. |
| Zitadel as the only provider | Go and multi-tenant, but AGPL-3.0 since v3 (licence FAQ): modifying it brings obligations that do not match an Apache-2.0 distribution that bundles it. Used unmodified as a separate service and reached only through OIDC, it does not change Robotelos's licence, *but this is an engineering reading, not legal advice.* It was also reported to use a TypeScript login interface in v3 *(unverified)*. Supported as a provider, not required. |
| Keycloak only | Heavy to run, Java; fine as one provider, wrong as the only one. |
| Own credential handling in Go | Possible with `go-oidc`, `go-webauthn`, `pquerna/otp` and Argon2id, but security-critical code Robotelos would own for no gain over a maintained provider. Kept as a fallback if all providers fail the conformance test. |
| Next.js plus Better Auth plus the starter kit's Better Auth module | Replaces the stack with another proprietary kit and keeps Node in the core. |

## Consequences

- The open core has one deployable (`control`) with the interface inside, plus the gateway and engine roles, and no JavaScript server at runtime.
- Authentication becomes configuration plus a contract test, not code Robotelos must secure itself.
- A migration cannot be time-boxed before the feature inventory exists.
- Row level security written for `auth.uid()` moves, area by area, to the identity set per transaction by the server (as the gateway already does).

## Open decisions and spikes

1. **Default quick-start provider:** `supabase/auth` (smoothest migration, light) or Zitadel (native organisations) or Keycloak (enterprise acceptance).
2. **Does one person belong to several accounts?** (The starter kit's teams say yes.) It fixes the membership table and the account switch.
3. **Where the active account lives:** in the token (custom claim through the provider's hook) or in `control` per session.
4. **Spike:** run `supabase/auth` stand-alone against a copy of the `auth` schema; check that existing users sign in, which migrations it needs, which schema and roles it assumes, and whether a JWKS endpoint exists. *Not yet verified: schema name, extensions, hook behaviour, JWKS, stable releases.*
5. **Spike:** the conformance test against Keycloak and Zitadel containers.
6. **Legal:** the starter kit's licence terms (what may be reused or published), and the AGPL reading above.
