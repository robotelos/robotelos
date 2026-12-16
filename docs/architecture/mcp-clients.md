<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Using the Robotelos MCP server from Claude or Codex

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: `cmd/robotelos-mcp-server`. The setup script and the server settings were not rerun.

The MCP server (`cmd/robotelos-mcp-server`) serves the Control API to MCP clients over streamable HTTP. It is an OAuth
**resource server**: an unauthenticated call gets `401` with a `resource_metadata` pointer, the metadata
(`/.well-known/oauth-protected-resource`) names the authorization server, and the server verifies the access tokens that
authorization server gives out (audience `robotelos-api`) and forwards the caller's own token to the Control API. Every tool
runs as the person who signed in.

The authorization server is the OIDC issuer you configure (`ROBOTELOS_MCP_OIDC_ISSUER`), Keycloak in the local stack. An MCP
client registers itself with it (Dynamic Client Registration, RFC 7591), sends the person through the authorization code
flow with PKCE, and gets a token. Robotelos owns none of this.

## One-time setup of Keycloak

Run `scripts/keycloak-mcp-clients.ps1` against the realm (it can be run again):

```powershell
./scripts/keycloak-mcp-clients.ps1 -KeycloakUrl http://127.0.0.1:8081 -Realm robotelos -AdminPassword <admin password>
```

It makes `robotelos-api` a default client scope of the realm, so every client that registers gets tokens with the audience the
MCP server and the Control API check, and it opens the anonymous registration policy: the request may come from any host,
and the redirect URIs of a client must be on a trusted host. The defaults are loopback (`localhost`, `127.0.0.1`, for
Codex and Claude Code) and `claude.ai`, `claude.com` (for Claude on the web); pass `-TrustedHosts` to admit others. The
other default policies stay: the person must consent, the full scope is disabled, and the number of clients is limited.

## What a client may do

Not every client gets the same permissions. A token carries one or both scopes, and the MCP server enforces them on every
tool call:

| Scope | Allows |
|---|---|
| `mcp:read` | the tools that only read (`list_*`, `get_*`: the ones annotated read-only) |
| `mcp:write` | everything, including the tools that create, change or delete |

A token with neither scope is refused. A refused call says which scope is missing, as a tool error.

- **A client that registers itself is `pending`:** `mcp:read` is a default scope of the realm and `mcp:write` is not, and the
  registration policy refuses a client that asks for scopes the realm does not allow, so a new client can read and never
  change anything.
- **An administrator trusts it** on the platform page *MCP OAuth clients* (`/admin/mcp-oauth-clients`), which adds `mcp:write`
  to that client in Keycloak. Blocking disables the client, and resetting takes `mcp:write` away again. The scope is fixed
  when a token is issued, so a change reaches a client when its person signs in again.
- **The first-party `robotelos-cli` client** gets both scopes from the setup script.

The page works through the Keycloak admin API with a client of its own (`robotelos-platform-admin`, a service account that may
view and manage clients; the setup script creates it and writes its secret to the file named by `-AdminClientSecretFile`).
The control plane needs `ROBOTELOS_MCP_ADMIN_CLIENT_ID` and `ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE` (and `ROBOTELOS_WEB_OIDC_ISSUER`,
which it has); without them the page says the administration is not configured. Only clients that registered themselves
(public clients that need consent) can be changed there, never `robotelos-cli` or a built-in client. Keycloak does not keep
when a client registered, so the page shows its open sessions and not a registration date.

## The server

The control plane needs the native API (`ROBOTELOS_API_GRPC_ADDR`, `ROBOTELOS_API_OIDC_AUDIENCE=robotelos-api`). The MCP server:

| Variable | Meaning |
|---|---|
| `ROBOTELOS_MCP_HTTP_ADDR` | where it listens (loopback unless TLS is configured; default `127.0.0.1:8791`) |
| `ROBOTELOS_MCP_PUBLIC_URL` | the address clients reach it at, without `/mcp` |
| `ROBOTELOS_MCP_API_ADDR` | the native gRPC API of the control plane |
| `ROBOTELOS_MCP_OIDC_ISSUER`, `ROBOTELOS_MCP_OIDC_AUDIENCE` | the authorization server and `robotelos-api` |

The endpoint is `<public URL>/mcp`. Claude on the web reaches only a public https address, so it needs a TLS-terminating
proxy in front; Codex and Claude Code can use the loopback address.

## The clients

Codex and Claude Code, on the machine that runs the server (the commands are the ones their documentation gives; the
OAuth path itself is what `ui/e2e/mcp/mcp-connect.live.spec.ts` runs against the real stack):

```text
codex mcp add robotelos --url http://127.0.0.1:8791/mcp
codex mcp login robotelos

claude mcp add --transport http robotelos http://127.0.0.1:8791/mcp
# then run /mcp in Claude Code and sign in to robotelos
```

These commands are for a server that listens on loopback without TLS. The server of the local kind install
(`scripts/k8s-install.sh up`) listens with TLS and a self-signed certificate, so a plain `http://` address fails with
"Client sent an HTTP request to an HTTPS server". There, register the `https://` address and start the client with the
certificate authority the install wrote:

```text
claude mcp remove robotelos
claude mcp add --transport http robotelos https://127.0.0.1:8791/mcp
# start Claude Code with NODE_EXTRA_CA_CERTS=<repository>/.k8s-install/mcp-ca.crt, then run /mcp and sign in
```

`add` does not overwrite an entry of the same name, hence the `remove`. The sign-in goes to Keycloak at
`keycloak.robotelos.localhost:8081`, which the browser has to resolve (`*.localhost` names normally resolve to loopback).

Each client registers itself on first use, opens the browser for sign-in and consent, and keeps its token. A client that
registered shows up as a client of the realm in Keycloak (the platform administration page for MCP OAuth clients lists
them).

## What is tested

`ui/e2e/mcp/mcp-connect.live.spec.ts`, against the real stack (`scripts/ui-e2e.ps1` starts Keycloak, the control plane and the
MCP server): the server refuses a call without a token and names its authorization server; a client registers itself, a
person signs in with the authorization code flow and PKCE, the token carries the `robotelos-api` audience, and the MCP server
lists its tools and runs one as that person; a client whose redirect host is not trusted cannot register. What is not
tested is a specific third-party client (Claude, Codex) against it.
