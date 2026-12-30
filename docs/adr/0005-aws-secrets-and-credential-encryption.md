# ADR 0005: Secrets and credential encryption on AWS

- **Status:** Proposed. Drafted 2026-11-13 for the owner's decision to deploy Robotelos on AWS. Not accepted until the open questions below are answered and the spikes in ADR 0004 (decision 4) and this ADR (section "Spikes") have run against a real AWS account.
- **Implemented:** no (2026-11-25). No AWS KMS or Secrets Manager client exists in the Go code. The key backends that exist are a file and OpenBao Transit behind `signingkeys.Provider` (`runtime/controlplane/internal/signingkeys`); see ADR 0016.
- **Date:** 2026-11-13
- **Scope:** How the platform stores, encrypts, delivers and rotates secrets: tenant effect credentials and OAuth tokens, platform bootstrap secrets, database access, and workload identity. Not the Broker's policy logic (ADR 0002), not end-user authentication (separate ADR, see open questions).
- **Evidence:** `AGENTS.md` (the Broker holds effect credentials; never commit credentials); `docs/architecture/deployment-units.md` (the `engine` unit holds the Broker's credentials, the `gateway` never does); `docs/adr/0004-retention-erasure-and-gdpr.md` (decision 4, KMS envelope encryption per account and per conversation); an earlier architecture review (not published), section 9 (secrets stay out of actors); `runtime/internal/platform/config/config.go` and `runtime/dataplane/internal/execution/hosts/substrate/dial.go` (file-based Substrate credentials, re-read per call); `deploy/gateway/README.md` (static token file, for development and small installations). Precedent in the earlier version repository (not a binding decision): `.supabase-stack/supabase/schemas/26-z-credential-secrets.sql` (why credentials left the database), `packages/infrastructure/crypto/src/kms-data-key-provider.ts`, `sst.config.ts` (Secrets Manager and KMS grants), `tooling/secrets/pull-env.mjs`, `infra/identity/README.md`.
- **Limits of this draft:** AWS behaviour below is from general knowledge and is **not verified in a running account**. Items marked *verify* are spike questions.

## In short

**Problem.** Robotelos stores tenant credentials (keys and tokens that let an agent act for a customer) and platform secrets (database URLs, provider keys). Whoever can decrypt a tenant credential can act as the customer.

**Options.**

- One secret store for everything
- Three classes of secret in three stores, with the key authority in AWS KMS

**Decision.** Tenant credentials are stored in PostgreSQL as ciphertext with envelope encryption, keyed by AWS KMS, and only the engine's broker sees the plaintext, for one call. Platform secrets live in AWS Secrets Manager and reach pods through the External Secrets Operator.

## Context

Robotelos stores and uses credentials of two kinds. **Tenant credentials** (an API key or OAuth token a customer gives us so an agent can act for them) are the most sensitive data the platform holds: whoever can decrypt them can act as the customer. **Platform secrets** are the database URLs, the Substrate token and client certificate, provider keys and the ingress client credentials.

ADR 0002 and the target architecture put the Broker, the single door for effects, in the `engine` unit. Only the engine may hold tenant credentials. The `gateway` verifies identity and never holds effect credentials. Sandboxed harnesses and Substrate actors receive no master secrets. Today the code reads secrets from files named by environment variables, which fits this model, but nothing yet provides encryption at rest, rotation or a production identity source.

The owner has decided to deploy on AWS. The earlier version project already runs on AWS (ECS Fargate, GitLab CI with OIDC, Secrets Manager with a customer-managed KMS key). It moved tenant credentials out of its database because credentials stored in Supabase Vault were decryptable by anyone who could read the database. The same reasoning applies here.

Two facts are still open and shape the details: whether the workloads run on **EKS or ECS** (Substrate's integration uses Kubernetes service-account tokens and `podidentity`, which points to EKS), and whether PostgreSQL is **Amazon RDS or self-managed** (ADR 0003 names RDS as the starting platform).

## Decision

1. **Three classes, three stores.**
   - *Tenant credentials and OAuth tokens:* ciphertext in PostgreSQL, encrypted in the application with envelope encryption. The key authority is AWS KMS. Plaintext exists only inside the engine's Broker, for the duration of one call.
   - *Platform bootstrap secrets:* AWS Secrets Manager, encrypted with a customer-managed KMS key (CMK), one secret per value, named `/robotelos/<environment>/<NAME>`.
   - *Non-rotating configuration* (hostnames, feature flags, public certificate ARNs): committed only if non-secret, otherwise AWS Systems Manager Parameter Store as SecureString. Never in images or tracked files.
2. **Envelope encryption, one CMK per environment.** Each environment (production, staging, development-in-AWS if any) has one CMK. The Broker generates a data key per account and per conversation with `GenerateDataKey`, stores it wrapped by the CMK, and encrypts the payload with the plaintext data key. The wrapped key is stored next to the ciphertext. *Verify:* one CMK per account instead, against KMS cost and quota. ADR 0004 decision 4 proposes a key per account; the granularity is settled by the spike, but the envelope structure is the same either way.
3. **Bind ciphertext to its row with encryption context.** Every `GenerateDataKey` and `Decrypt` call passes the `account_id` and the `conversation_id` (or the credential id) as KMS encryption context. A ciphertext copied to another row then fails to decrypt.
4. **Crypto-shredding by deleting the wrapped key.** Erasing a conversation or account (ADR 0004) deletes its wrapped data keys. The CMK itself is never scheduled for deletion, because KMS's deletion waiting period would delay shredding. Backups keep ciphertext that can no longer be decrypted.
5. **Data keys are short-lived and in memory only.** The engine caches a plaintext data key for a short time-to-live (value set by the spike), never writes it to disk, a log, a database or an event, and zeroes it when the cache entry expires.
6. **Only the engine decrypts tenant credentials.** Key policy and IAM grant `kms:Decrypt` and `kms:GenerateDataKey` only to the engine's role. The gateway's role has no access to the CMK or to tenant-credential secrets. Harnesses and actors have no AWS identity at all.
7. **Workload identity, no long-lived AWS keys.** On EKS, pods use EKS Pod Identity or IRSA. On ECS, tasks use task roles. No access keys are created for workloads, and none is stored in a secret.
8. **Delivery through files.** Secrets reach processes as files, following the existing `*_FILE` pattern, so a rotated value is picked up without a restart (the Substrate token is already re-read on every call). On EKS, External Secrets Operator syncs from Secrets Manager into Kubernetes secrets that are mounted as files. On ECS, the task definition's `secrets` field resolves the value at start.
9. **Database access without static passwords where possible.** On RDS for PostgreSQL, the roles `robotelos_app` and `robotelos_worker` use IAM database authentication: short-lived tokens generated per connection. *Verify* the token lifetime and the connection-pool behaviour under load. On self-managed PostgreSQL, Secrets Manager rotation runs the password change. Either way, the DSN never appears in a committed file.
10. **Keys and secrets rotate.** The CMK rotates annually (automatic). Secrets Manager rotates Substrate tokens and provider keys on a schedule owned by the platform team. Each rotation is a tested runbook with rollback, modelled on the earlier version's signing-key rotation, and states what it breaks (a symmetric signing key forces every session out; a token swap does not).
11. **Development without AWS.** The Broker depends on a small key-provider interface, defined where it is consumed, with two implementations: AWS KMS, and a local development provider that uses a key file under `.robotelos/` (gitignored) and refuses to start when the configuration says production. The interface is a real test seam (ADR 0002's crash and idempotency tests need a provider they control), not a speculative abstraction.
12. **Deploy identity is separate from runtime identity.** Infrastructure and IAM policy changes, including KMS key policy, are applied by a human with admin credentials, not by the CI deploy role, following the earlier version's pattern in `infra/identity/README.md`. A permissions boundary caps the deploy role. The deploy role cannot decrypt tenant credentials.
13. **Guard against committed secrets.** A check in `make check` fails when a credential-shaped value appears in a tracked file, ported from the earlier version's `check-no-secrets-in-tracked-files.mjs`. It runs in CI, not as an optional hook.

## Not chosen

- **OpenBao or HashiCorp Vault on AWS.** Both would give transit encryption and dynamic database credentials, which this decision now gets from KMS, RDS IAM authentication and Secrets Manager. They add a cluster to run, unseal and back up. OpenBao is MPL-2.0; Vault is under the Business Source License, which conflicts with the Apache-2.0 intent. Revisit if the platform must run on-premises or on several clouds.
- **Database-resident keys (Supabase Vault style).** Rejected for the reason in section Context.
- **Secrets in git (SOPS or similar) for runtime tenant data.** Acceptable for configuration. Not for tenant credentials, which change at runtime.
- **Parameter Store only.** No rotation for RDS credentials and weaker audit than Secrets Manager. Used for non-rotating configuration only.

## Consequences

- The key authority is AWS. The key-provider interface (decision 11) limits the lock-in to one implementation.
- KMS calls add latency and cost on tenant-credential access. The data-key cache (decision 5) limits how often they happen. *Verify* quotas and latency at target volume.
- Shredding depends on deleting wrapped keys correctly. A test must prove that a shredded credential cannot be recovered from the database, the cache or the backup.
- A compromised engine can decrypt tenant credentials while it runs. Limiting the engine's blast radius and auditing its KMS calls (CloudTrail) are the mitigations, and both need alarms.
- Rotation runbooks are operational work that has to be rehearsed, not written once.

## Spikes before acceptance

1. **Key granularity:** one CMK per environment with wrapped keys per account and conversation (proposed) against one CMK per account. Measure KMS request cost, quota headroom and the latency of a cold data-key fetch.
2. **Shredding:** delete a conversation's wrapped keys and prove that its events and credentials are unreadable from the database, the cache and a restored backup (ADR 0004 spike c).
3. **Cache TTL:** choose the data-key time-to-live from measured latency and an acceptable window of exposure.
4. **Database auth on RDS:** IAM token lifetime, connection reconnection under the gateway's pool, and behaviour during a failover.
5. **Delivery:** the file-mounted rotation of a Substrate token on the chosen platform (EKS with External Secrets Operator, or ECS).

## Open questions

1. **EKS or ECS?** Decides decisions 7 and 8. Substrate's integration suggests EKS.
2. **RDS or self-managed PostgreSQL?** Decides decision 9. ADR 0003 names RDS as the starting platform.
3. **Production end-user authentication.** The static bearer-token file (`deploy/gateway/README.md`) is acceptable only for development and small installations. Production needs an identity provider. That needs its own ADR, and it affects which secrets exist at all.
4. **Telekom requirements:** mandatory resource tags (the earlier version project uses `dtit:sec:*` tags), key residency in the EU region, and who approves key policy changes.
5. **Region and KMS replication:** whether a second region needs multi-Region keys, and what that means for shredding.

## Amendment (2026-12-09, slice 3b; drafted for owner review)

Not accepted; the decisions above are unchanged until the owner accepts this text. What slice 3b (robotelos/robotelos#193) built, read against the code on 2026-12-09:

- **Revocation is not shredding (decisions 4 and 6).** A revoked tenant credential version keeps its row and its ciphertext in the fleet's data database. Revocation is a row in the insert-only table `fleet_secret_revocations`; the store refuses to open a revoked version and does not count it as present (`runtime/dataplane/fleetsecrets`). Destroying key material for one version or account stays with the delete and shred slice of `docs/architecture/design-secrets.md`.
- **The revoke writer never decrypts (decision 6).** The role `robotelos_secret_revoker` may only INSERT into `fleet_secret_revocations`; it cannot read it, cannot read or change the versions, and holds no key provider (`db/data/migrations/20261205100000_fleet_secret_revocations.sql`, `secretrevoke`). Only the engine side still opens a value.
- **Delivery through files (decision 8).** The fleet agent reads the revoker's database URL from `ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE`, a login separate from the release writer.
