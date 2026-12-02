# Account, project, and identity

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `Accounts` (`api/proto/robotelos/controlplane/v1/accounts.proto`), packages `runtime/internal/controlplane/accounts` and `accountapi`. The body was not re-checked claim by claim; its "next" items are a plan.

**Current implementation:** The Go Web API provides OIDC, account operations,
invitation flows, and persisted user-level active-account preference.
`ui/` serves the
account journey through Next.js. Account listing/creation, current-user identity on the
Projects page, member listing, invitation creation/revocation, invitation
preview, and acceptance now use the versioned
protobuf `Accounts` service and generated grpc-gateway mappings under
`/api/v1`. The gateway calls the generated gRPC service over a private
in-process gRPC connection; the `go-grpc-middleware` auth interceptor validates
the forwarded opaque session, and recovery middleware maps panics to gRPC
errors. An opt-in native gRPC listener with OAuth2 bearer authentication exists; an MCP server and the `robotelos` CLI expose every operation.
Project members, invite acceptance, Agents, and the Projects page
now read user/account resources from the Control API. The aggregate session
endpoint and session-backed account-selection handler have been removed.
Duplicate hand-written `/api/accounts` and `/api/invitations` handlers have
also been removed, and member listing resolves accounts by stable ID only (no
slug lookup). Conversation access tokens are issued by the Control API
`IssueConversationToken` RPC; the hand-written `POST /api/protocol/token`
handler has been removed. No hand-written authenticated product route remains
in the OIDC handler (login, callback and logout are browser concerns).
The live
Keycloak/PostgreSQL flow passes through the generated account gateway.
Invitation delivery, member-role editing, broader RLS evidence, and transport
parity remain open.

## Goal

The complete account-management journey runs in the Next.js app under `ui/` and
the Go Control API:

1. A human signs in and gets a Robotelos user identity.
2. Robotelos creates the user's personal account.
3. The user creates a team **Project** (a team account in implementation code)
   and becomes its owner.
4. The owner invites another human to the Project by email and assigns a role.
5. The invitee authenticates, accepts the invite, and becomes a member.
6. A Project administrator creates a scoped service account for M2M access.
7. User and service-principal access is checked by Go and isolated by
   PostgreSQL RLS.

## What CNCF projects suggest

There is no single CNCF-mandated identity product. The recurring integration
pattern is standard OIDC, with application authorization kept in the
application. Argo CD supports connecting directly to an existing OIDC issuer;
it uses Dex when connector support or protocol bridging is useful. Dex is a
CNCF Sandbox project, an OIDC issuer/broker with pluggable connectors, rather
than a complete application-specific account and project-membership system.
Backstage provides provider integrations including Azure and GitLab, plus a
generic OIDC path. These are examples of provider choice at the edge, not
reasons for Robotelos to depend on their application-specific auth models.

## Proposed boundaries

### Schema and React app

The account schema is Robotelos's own:

| Table or flow | Convention |
|---|---|
| `public.accounts`: UUID `id`, `primary_owner_user_id`, `name`, `slug`, `email`, `is_personal_account`, timestamps, audit users, `picture_url`, `public_data` | A Robotelos-owned UUID user table is the owner foreign key. A personal account keeps the `id = user_id` convention. |
| `public.accounts_memberships`: `(user_id, account_id)` key and `account_role` | Role names are `owner`, `maintainer`, `developer`, `reporter`, `operator`, not `admin/member/guest`. |
| `public.roles`: role hierarchy | The `name` / `hierarchy_level` shape and the seeded hierarchy. Permission assignments follow with the matching account settings flow. |
| Sign-in, home account list, account selector, members and join flows | Next.js routes and product-specific React behavior in `ui/`, calling the generated Go Control API client. No starter-kit code or assets are used. Project name, invited email, role, expiry and verified-email acceptance are part of the contract. |

The PostgreSQL account shape and the user-visible React flow are the contract;
there is no hosted-backend API surface.

### Identity provider

- Use OpenID Connect Authorization Code flow with PKCE.
- The Go Auth edge owns generic OIDC redirects/callbacks and the opaque,
  `HttpOnly`, `Secure`, same-site browser session. Next.js owns the sign-in
  presentation and forwards the session only server-side. Provider tokens and
  caller-supplied identity claims never reach browser code. Cookie-authenticated
  mutations require same-site and CSRF/origin protection.
- Use the existing Go OIDC/OAuth libraries (`coreos/go-oidc/v3` and
  `golang.org/x/oauth2`) rather than writing discovery, token validation, or
  the authorization-code exchange.
- Use a maintained Go server-side session manager with a PostgreSQL store
  (candidate: `alexedwards/scs/v2` and its PostgreSQL store) rather than
  inventing cookie/session lifecycle code.
- Treat identity as `(issuer, subject)`. Do not auto-link accounts only because
  an email string matches. Require a verified email and an explicit linking
  flow for additional identities.
- Never implement password storage, MFA, or password reset in Robotelos Go. Use
  maintained libraries for OIDC protocol handling.

### Existing-user identity continuity

Account rows and memberships of a person who existed before the Go login
refer to that person's earlier user UUID, and the personal-account convention
uses `accounts.id = user_id`. Before such a user's first Go-backed login:

- Backfill the same earlier UUID into `robotelos_users`; do not generate a new
  Robotelos UUID for an imported person.
- Bind that UUID to the new `(issuer, subject)` only through a proved link:
  either the person is authenticated in the earlier application while linking
  the new OIDC identity, or an administrator imports an audited, independently
  verified mapping.
- Never auto-link on matching email. If no mapping exists but earlier account
  data exists for the user, block automatic account creation and enter the
  explicit recovery/linking path.
- Test that a linked person sees the same personal account and team
  memberships; an unlinked person cannot claim them; duplicate email does not
  merge identities; concurrent first login cannot create duplicate users or
  personal accounts.

This mapping and its tests are a prerequisite for account writes, not a
cleanup task for the final phase.

### Robotelos Projects and authorization

- Model **human identity**, **Robotelos account**, and **service principal** as
  separate concepts. One human can have multiple external identities, one
  personal account, and memberships in multiple team Projects.
- A personal account is created once for each human and is not an invitation
  target. A team Project has multiple human members and can own service
  accounts. The UI calls the team account a Project.
- Go and PostgreSQL own local user profiles, personal/team accounts, Project
  memberships, roles, service-account grants, and invitations. This is product
  authorization state and must remain available regardless of which IdP
  authenticates a person.
- An IdP organization/group can help route a user to the right sign-in flow;
  its claims do not grant Robotelos Project access by themselves.
- Go verifies the login, resolves Project membership, then sets subject and
  Project context transaction-locally before accessing tenant tables.
- The database application role is not the schema owner and has no
  `BYPASSRLS`. Policies use fail-closed `USING` and `WITH CHECK`; RLS tests
  connect as the actual application role.
- Project creation inserts the Project and its owner membership in one
  transaction. Any welcome/invitation mail is emitted from an outbox after
  commit.
- Store only a hash of an invitation token. Enforce expiry, revocation,
  email match, inviter authority, role hierarchy, and idempotent acceptance.
  The invite acceptance transaction creates membership and marks the invite
  accepted together.
- A service account is a non-human principal attached to one Project, with
  explicit scopes/permissions, lifecycle state, expiry, rotation and audit
  metadata. It cannot use the human browser-login flow or receive owner/admin
  permissions by default. Its secret is shown once and stored as a hash; the
  system records a stable service-account ID separately from each credential.
- Start with project-scoped API credentials for SDK/automation callers. Keep
  credential validation behind a Go authentication port so OAuth2
  client-credentials or workload OIDC can be added without changing service
  identity or authorization semantics.

### Principal model and resource access

```text
Human user ── external identity (issuer, subject)
     │
     ├── owns one Personal Account
     └── memberships ── Team Project ── service accounts / API credentials
```

Human and service identities must be distinguishable in audit records and
authorization decisions. A service account's Project grant is checked by Go;
the RLS context supplies the authenticated principal and active account to
PostgreSQL. RLS is tenant isolation and defense in depth, not the only
permission check. Current conversation RLS similarly does not replace the
protocol server's participant authorization.

The current Go schema already uses `robotelos_users`,
`robotelos_external_identities(issuer, subject, user_id)`, `accounts`,
`accounts_memberships`, and `invitations`. Keep the account and membership
columns/semantics described above; do not replace them with a generic
`accounts(kind, display_name)` model. Additional tables are needed only for
scoped service identities and credentials:

- `service_accounts(account_id, name, status, created_by, expires_at)`
- `service_account_credentials(service_account_id, key_id, secret_hash, expires_at, revoked_at, last_used_at)`
- `service_account_grants(service_account_id, resource, action)`

### Federation options

| Approach | Benefit | Cost / boundary |
|---|---|---|
| Keycloak as a self-hosted reference IdP and identity broker | One testable issuer; supports local users plus upstream GitLab, Microsoft Entra/Azure, generic OIDC, and SAML; Apache-2.0; Organizations can associate identity providers and invitation flows with organizations. | Adds an identity service to operate. Keep Keycloak's organization membership from becoming a second authority for Robotelos Project roles. |
| Direct OIDC connection from Go to each customer's issuer | Uses the customer's existing IdP directly and keeps the app contract small and standards-based. | Robotelos must store per-Project issuer/client config, validate issuer policy and callback routing, and operate onboarding for each provider. SAML-only IdPs need a broker. |
| Both | A simple local reference IdP and direct customer OIDC where desired. | More configuration and conformance cases; add only if a real customer needs direct issuer access. |
| Better Auth as a dedicated TypeScript identity service | React client, PostgreSQL adapters, OIDC/SAML SSO, organization/member/invitation plugins, and JWKS-backed JWTs for Go resource servers. | Adds a TypeScript server deployment and its own identity/session schema. It can work if that split is accepted, but overlaps with Robotelos's account/membership model. Current choice remains Go-owned OIDC sessions and accounts. |

Current implementation accepts one issuer through configuration and keeps the
Go RP generic OIDC. The dev Compose profile starts Keycloak with a checked-in
local realm for browser development; it is not a production IdP deployment.
Enterprise federation configuration remains a later deployment decision; it
does not change Robotelos's local membership authority.

## First implementation sequence

1. **Identity contract (implemented and locally verified):** stable
   `(issuer, subject)` identity, Go login/callback/logout/session endpoints,
   issuer/signature/audience/nonce/state/PKCE checks, and verified-email gate.
   Next add provider conformance and browser e2e checks.
2. **RLS base (partial):** migration creates user, identity, account,
   membership, and session tables with policies. Next add restricted-role pgTAP
   checks and transaction-scoped context for Project selection.
3. **Personal and team accounts (create/list/select flow implemented):** first
   sign-in creates the personal account idempotently; an authenticated user can
   create a team Project and becomes its owner. The user can choose an active
   account preference through the Control API, persisted on the Robotelos user
   profile. Account selection checks membership; each product operation must
   still authorize its requested account and set transaction-local RLS context.
4. **Invite and accept (initial flow implemented):** authorized invite creation,
   one-time hashed token, seven-day expiry, role hierarchy enforcement, login
   return to the invite route, verified-email check, and atomic membership
   insertion. The member page lists team members and pending invitations and
   allows invite managers to revoke an invite. The UI presents a one-time link
   to copy; email delivery and member-role editing remain to be added.
5. **Service accounts:** create/revoke/rotate a Project-scoped non-human
   identity, issue a credential, enforce grants, and test audit attribution.
6. **Next.js account route shell (implemented):** `ui/` routes sign-in,
   account selection, Project creation, member management, and invite
   acceptance. The pages call the Go
   API through same-origin Next.js Route Handlers. The
   local Keycloak/PostgreSQL sign-in, Project creation, invite, and acceptance
   journey passes through this proxy. Account list/create and the invite
   lifecycle use generated `/api/v1` REST mappings from the protobuf
   `Accounts` service over a private gRPC connection. Session profile, account
   selection, and conversation token issuance remain interim HTTP handlers.
   Next expose the native gRPC listener and move those remaining identity
   operations to the Control API. Other product routes follow when their Go
   operations exist.

## What the reference systems do and do not own

| System | Useful pattern | Not a replacement for |
|---|---|---|
| Temporal | JWT/mTLS authentication mapped through a ClaimMapper and per-call Authorizer; Temporal Cloud additionally models users, groups, and service accounts with account and Namespace roles. | Robotelos's account and project model. Temporal Cloud's user-management capabilities are product features, not part of the self-hosted Temporal server defaults. |
| Centrifugo | Application-issued connection JWT identifies a user; short-lived subscription tokens or authorization proxies decide channel-level access. | Human login, organizations, Project roles, or durable service-account grants. |
| Watermill | Router middleware can handle cross-cutting message processing; the app's transport/handler owns authentication and authorization. | An identity provider or account system; Watermill is a Go messaging library. |
| Hosted auth services (for example Supabase Auth) | User credential lifecycle and identity-provider flows; invitation/magic-link workflows and JWT issuance. | Robotelos Project memberships and product permissions. If used as a separate auth service, it still leaves Go to validate identities and manage Robotelos's own tenant roles/RLS. |

## PostgreSQL access and existing functions

The Go services currently use native `pgx` with explicit parameterized SQL and
transactions; no ORM is in use. That fits a PostgreSQL-only service and makes
RLS context and transaction boundaries visible at call sites. We can add
`sqlc` for repetitive, stable query sets if it improves safety without hiding
those boundaries; an ORM is not required.

Product operations are Go commands or queries. SQL functions and triggers
exist only where they enforce a true database invariant, provide a carefully
bounded atomic operation shared by multiple writers, or are needed for
set-based database work. None depends on `auth.uid()`, hosted-backend roles,
JWT claims, or starter-kit-specific permission helpers. Go calls each such
function explicitly with parameterized SQL, and keeps the surrounding
transaction and RLS context explicit.

## Open decisions

- Does the Go installation need to import existing users and let their
  earlier passwords keep working, or can existing users re-authenticate
  and recover/reset their IdP credentials? Password hashes and MFA factors must
  not be assumed portable until an import path is proven.
- Which email delivery service or customer SMTP configuration sends project
  invitations?
- Is enterprise federation configured once at platform level, through
  Keycloak per organization, or directly by each Project owner?
- Which local OIDC issuer should be used for the first live browser run? A
  Keycloak realm is checked in under `deploy/dev/keycloak/`; verify its
  current client configuration and end-to-end test before treating it as a
  proven setup. Production issuer/client provisioning remains open.

## References

- [CNCF Dex project](https://www.cncf.io/projects/dex/)
- [Argo CD user management: existing OIDC and bundled Dex](https://argo-cd.readthedocs.io/en/stable/operator-manual/user-management/)
- [Backstage authentication providers](https://backstage.io/docs/auth/)
- [Keycloak Server Administration Guide: identity brokering and organizations](https://www.keycloak.org/docs/latest/server_admin/)
- [Go OIDC client (`coreos/go-oidc`)](https://github.com/coreos/go-oidc)
- [Go OAuth2 client (`golang.org/x/oauth2`)](https://pkg.go.dev/golang.org/x/oauth2)
- [SCS Go session manager](https://github.com/alexedwards/scs)
- [Better Auth React client](https://better-auth.com/docs/concepts/client), [SSO](https://better-auth.com/docs/plugins/sso), [organizations](https://better-auth.com/docs/plugins/organization), [JWT](https://better-auth.com/docs/plugins/jwt)
- [Temporal self-hosted security](https://docs.temporal.io/self-hosted-guide/security)
- [Temporal Cloud account access](https://docs.temporal.io/cloud/manage-access)
- [Centrifugo client JWT authentication](https://centrifugal.dev/docs/server/authentication)
- [Centrifugo channel permission model](https://centrifugal.dev/docs/server/channel_permissions)
- [Watermill router middleware](https://watermill.io/learn/getting-started/)
