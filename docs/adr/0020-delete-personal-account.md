# ADR 0020: Self-service delete personal account

- **Status:** Accepted, 2026-11-26
- **Scope:** Preconditions and ordering when a signed-in user deletes their Robotelos identity via `DeletePersonalAccount`.

## In short

**Problem.** Users must be able to delete their own account, but team ownership and foreign keys can block it, and credentials live in the identity provider.

**Options.**

- Admin-only deletion
- Self-service deletion with confirmation and blocking rules

**Decision.** A user deletes their account by confirming their email. Deletion is blocked while they own a team account or other blocking resources, which they must transfer or delete first.

## Context

Robotelos stores users in `robotelos_users` with OIDC linkage in `robotelos_external_identities`. Team workspaces have owners. Some control-plane rows reference `owner_user_id` with `ON DELETE RESTRICT`. Credentials and email live in the IdP (Keycloak). ADR 0007: Robotelos does not store passwords.

## Decision

1. **Confirmation:** `confirm_email` on the RPC must match the session user's email (case-insensitive). No OTP until Robotelos sends mail itself.
2. **Block delete** while the user is **owner of any team (non-personal) account**. They must transfer ownership or delete those projects first (`FailedPrecondition`).
3. **Block delete** while **control-plane resources** still reference the user as `owner_user_id` with `ON DELETE RESTRICT` (for example agents, prompts, skills). Message guides the user to remove or transfer them.
4. **Order of operations:** validate → `DELETE FROM robotelos_users` under RLS (CASCADE removes personal account, memberships, external identities) → remove the user in Keycloak when an admin adapter is configured (subjects collected before delete). If external identities exist and no adapter is configured, the operation fails with `FailedPrecondition`. Non-configured issuer rows are skipped for Keycloak delete. Session revocation after delete uses `POST /auth/logout` in the UI; server-side session index is a follow-up.
5. **Not** the same as platform `DeleteAccount` (team slug confirm, admin actor).

## Consequences

- Keycloak admin client needs `manage-users` (or equivalent) in environments that enforce IdP deletion.
- Integration tests use users without blocking resources; contract tests avoid deleting the shared fixture user.