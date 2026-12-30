# ADR 0019: Personal profile avatars

- **Status:** Accepted, 2026-11-26
- **Scope:** How signed-in users set a profile picture on the personal workspace.

## In short

**Problem.** The Control API exposes a picture URL on personal accounts, but Robotelos has no object store for uploaded files.

**Options.**

- Add an upload and an object store now
- Accept external HTTPS URLs only

**Decision.** Only external HTTPS URLs are accepted for avatars. No upload is built until a storage backend is chosen in a later record.

## Context

The Control API exposes `picture_url` on personal accounts (`UpdatePersonalAccount`). Robotelos has no object store for user-uploaded blobs. earlier version used Supabase Storage for avatar files.

The control-plane `accounts` table has the column `picture_url VARCHAR(1000)` on `accounts` (see `docs/architecture/account-identity.md`). Postgres never held image bytes—only a URL string.

### Reference: the earlier version's `account_image`

| Piece | earlier version behavior |
|-------|----------------|
| **Postgres** | `public.accounts.picture_url` updated after upload; no avatar table or `bytea` column. |
| **Storage** | Public Supabase bucket `account_image` (`storage.buckets` / `storage.objects`; schema `16-storage.sql`). |
| **Object key** | Personal account id (same as user id): upload path = UUID, `upsert: true`. |
| **Client flow** | Upload to storage → `getPublicUrl` + optional `?v=` cache buster → `UPDATE accounts SET picture_url = …` (Supabase client + RLS). |
| **Signup** | `kit.setup_new_user` may seed `picture_url` from OAuth `raw_user_meta_data.avatar_url`. |
| **Team accounts** | Same column on team rows; storage RLS allows objects keyed by account UUID when the member has `settings.manage`. |

Migrated rows keep working while `picture_url` remains a reachable HTTPS URL (typical earlier version values are Supabase public object URLs). Replacing Supabase Storage is a **blob rehost or user re-upload** problem, not a schema migration.

## Decision

1. **Ship external HTTPS URLs only** in the UI and API (`picture_url`, max 1000 characters). Users may clear the field with an empty string.
2. **Do not** add multipart upload, S3, or a dedicated avatar RPC until product chooses a storage backend and documents it in a follow-up ADR.
3. **Optional later:** sync `picture_url` from the OIDC `picture` claim on login (parity with earlier version `avatar_url` seeding), or hosted storage behind a new upload endpoint. A future upload slice should still write only `accounts.picture_url` (object key = account UUID, same contract as `account_image`).

## Consequences

- Self-hosters rely on Gravatar, corporate CDNs, or other HTTPS URLs.
- No new infrastructure in this slice; OpenAPI and SDK carry `pictureUrl` only.