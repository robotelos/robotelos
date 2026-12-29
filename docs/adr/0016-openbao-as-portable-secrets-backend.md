# ADR 0016: OpenBao as a portable secrets and key backend

- **Status:** Proposed, 2026-11-17. Raised by a maintainer in a design conversation; not reviewed. It amends, and does not replace, ADR 0005. Numbered 0016 because the branch `claude/robotelos-go-prd-plan-review-c5ae6c` already uses 0008 to 0015; renumber again if that changes.
- **Implemented:** partly (2026-11-25). Built: an OpenBao Transit key backend (`runtime/controlplane/internal/signingkeys/openbao`), so "No Broker or key-provider code exists yet" below is out of date. Tenant credential encryption and secret delivery through OpenBao were not checked. The number 0016 is fixed; the remark about renumbering no longer applies.
- **Date:** 2026-11-17
- **Scope:** Whether and how OpenBao is used for tenant credential encryption, platform secrets, and delivery to the workloads. Not the Broker's policy logic (ADR 0002), not end-user authentication (ADR 0007).
- **Evidence:** `docs/adr/0005-aws-secrets-and-credential-encryption.md` (decisions 1, 2, 3, 6, 8, 11 and "Not chosen"); `docs/adr/0004-retention-erasure-and-gdpr.md` (crypto-shredding); `docs/adr/0007-web-architecture-and-identity.md` (decision 7: API keys and service accounts are issued by Robotelos); `docs/architecture/deployment-units.md` (only `engine` holds effect credentials); `deploy/gateway/k8s/gateway.yaml` (removed in issue 306; secrets are Kubernetes `Secret` objects today); `AGENTS.md` (dependency licences, interfaces only where they are a real seam). From the branch `claude/robotelos-go-prd-plan-review-c5ae6c` (not merged, read 2026-11-17): `docs/architecture/hybrid-control-plane-prd.md` (§12 to §15, §16 criterion 7), `docs/adr/0013-separate-control-plane-and-data-plane-databases.md` (decisions 4 to 6), `docs/adr/0015-fleet-sync-watch-manifest-and-observation-streams.md` (decision 6), the review of the hybrid control plane PRD (secrets and effects; not published). OpenBao facts come from [openbao.org](https://openbao.org) (storage and Kubernetes documentation) and are marked *verify* where not tried.
- **Limits of this draft:** Nothing here was run against a live OpenBao. The **reason** for adding OpenBao is not recorded; it is assumed to be portability (on-premises or several clouds), which is the condition ADR 0005 named for revisiting it. DT's own secrets and KMS policy was **not checked** (the Telecontext server was unreachable when this was written). No Broker or key-provider code exists yet, so this ADR adds no code.

## In short

**Problem.** [ADR 0005](0005-aws-secrets-and-credential-encryption.md) chose AWS, which doesn't fit on-premises or multi-cloud installations.

**Options.**

- AWS only
- HashiCorp Vault
- OpenBao as an additional backend

**Decision.** OpenBao is an additional key backend, chosen by configuration at start-up, and AWS stays correct for AWS deployments. Tenant credentials keep the same structure: ciphertext in PostgreSQL and wrapped data keys, with OpenBao's Transit engine as the key authority.

## Context

ADR 0005 chose AWS (KMS envelope encryption, Secrets Manager, External Secrets Operator) and listed OpenBao under "Not chosen: revisit if the platform must run on-premises or on several clouds". OpenBao is a community fork of Vault 1.14 under MPL-2.0, hosted by the Linux Foundation's OpenSSF, with a largely Vault-compatible HTTP API. It provides encrypted key/value storage with versions, a Transit engine (encrypt, decrypt and generate data keys without handing the key to the caller), policies, audit devices, Kubernetes and OIDC authentication, and dynamic credentials.

Nothing in the repository depends on AWS yet. ADR 0005 itself puts the key authority behind a "small key-provider interface, defined where it is consumed" (decision 11), so a second implementation is an expected change, not a redesign.

## Decision

1. **OpenBao is an additional backend, not a replacement.** ADR 0005 stays correct for deployments on AWS. A deployment chooses one key provider at start-up; the choice is configuration, and the application code does not branch on it.
2. **Tenant credentials keep the ADR 0005 structure: ciphertext in PostgreSQL, wrapped data keys beside it.** OpenBao's **Transit engine** replaces KMS as the key authority. Tenant credentials are **not** stored in OpenBao's KV engine, because ADR 0004 shredding (delete the wrapped key of an account or conversation) and the row binding of decision 3 are simpler and already specified with ciphertext in our own tables.
3. **Mapping to the key-provider interface** (*verify* every call against the OpenBao version pinned):

   | Key-provider operation | AWS KMS (ADR 0005) | OpenBao Transit |
   |---|---|---|
   | Generate a wrapped data key | `GenerateDataKey` | `POST transit/datakey/plaintext/<key>` |
   | Unwrap | `Decrypt` | `POST transit/decrypt/<key>` |
   | Bind to the row | encryption context (`account_id`, `conversation_id`) | `context` on a key created with `derived=true` |
   | Rotate the key | annual automatic rotation | `transit/keys/<key>/rotate`, then `transit/rewrap` for old wrapped keys |
   | Shred | delete the wrapped key | delete the wrapped key; the Transit key is never deleted (set `deletion_allowed` false) |

   Transit's `context` is an input to key derivation, KMS's encryption context is authenticated data. Both make a ciphertext copied to another row fail, but this must be proven by a test, not assumed.
4. **Access is by plain HTTP to `/v1`, with no import of the OpenBao Go client.** MPL-2.0 is not on the `AGENTS.md` list of allowed dependency licences, so importing `github.com/openbao/openbao/api` would need a recorded licence decision. The adapter needs six calls, so the HTTP client is small. If the maintainers accept MPL-2.0 for the client, this decision can be reversed. The *server* is deployed infrastructure and is not a Go dependency.
5. **Identity: Kubernetes auth for workloads.** The `engine` service account is bound to a policy that allows `datakey`, `decrypt` and `rewrap` on the Robotelos Transit keys only. The `gateway` and the harnesses get no policy (ADR 0005 decision 6). Tokens are short-lived and renewed by the adapter; no static OpenBao token is stored. *Verify* TokenReview permissions and the audience configuration.
6. **Platform secrets (provider keys, Substrate token, database URLs) can come from OpenBao KV v2**, delivered as files by the OpenBao Agent or by External Secrets Operator, following ADR 0005 decision 8. This needs no Go code, because the application already reads `*_FILE` paths and re-reads them. With External Secrets Operator the values land in Kubernetes `Secret` objects and therefore in etcd; Agent-rendered files avoid that. *Verify* which of the two is used.
7. **Keys issued by Robotelos are not stored in OpenBao.** API keys, service accounts and personal access tokens are stored as a salted hash in PostgreSQL, because the plaintext is never read back (ADR 0007 decision 7).
8. **OpenBao's own storage is a separate concern.** Use its PostgreSQL backend or integrated Raft, not the Robotelos application database; at minimum a separate database and role, preferably a separate instance. Unseal material (auto-unseal through a cloud KMS, or a static key) and backup are operations decisions this ADR does not make.
9. **The local development provider stays** (ADR 0005 decision 11) and still refuses to start when the configuration says production.
10. **One conformance suite for all key providers.** Local, AWS KMS and OpenBao run the same tests (round trip, context mismatch fails, rotation and rewrap, shredded key is unrecoverable, cancellation). The OpenBao run uses Testcontainers and the `integration` build tag, so a container engine is required as for the PostgreSQL tests.

11. **Secrets are never reconciled to fleets; only references are.** The hybrid control plane documents already fix this: a release carries secret references only, per-environment values sit outside the digest, promotion never copies secrets, and the sync streams carry no secrets (ADR 0013 decision 4, ADR 0015 decision 6). This ADR keeps that rule and does not add a path for values through the control plane or the Fleet Agent.
12. **A reference is a logical name; the environment binding maps it to a locator that each fleet resolves locally.** The release holds, for example, `secretRef: model-openai-main`. The binding for a fleet and environment says which backend and path that name means there (an AWS Secrets Manager name, an OpenBao path, a mounted file). The fleet's engine resolves it through the key-provider and file-delivery seams (decisions 1 and 6). So every fleet can run its own backend, and one digest still promotes unchanged.
    **The binding is control-plane state, distributed like a pointer.** It is a small versioned object per account, environment and fleet class, with its own monotonic `generation`, audit trail and row level security. The release distributor pushes it into the data database through the same restricted login role as releases and pointers (ADR 0013 decision 5); the data plane applies it only if the generation is higher and reads it locally, so it keeps working when the control plane is down. It holds names and locators only, never values, and stays outside the release digest. It lives in the control plane because promotion must validate the target environment's bindings before approving (hybrid plan M5). This reinstates a minimal `EnvironmentRevision`, which the new PRD had dropped.
13. **Values reach a fleet only through that fleet's own credential intake, on the engine side.** A customer's credential is sent to an intake endpoint in the **engine's trust zone**, authenticated as the tenant, and stored as ciphertext in the fleet's own database (ADR 0005). It is not sent through the `gateway`, which never holds effect credentials (`deployment-units.md`), and not through the control plane or the Fleet Agent. Credentials are entered per environment, because production and development differ. Platform secrets (Substrate token, database URLs) are provisioned by the deployer into the fleet's own backend, outside Robotelos.
14. **A missing or unresolvable secret is a status, not a runtime surprise.** The fleet reports a `SecretUnresolved` condition per release and environment on the observation stream (ADR 0015 decision 4), so a fleet that is `Synced` but cannot resolve a reference is `Degraded` or `Blocked`, never `Ready`. Rotation inside a backend is local and does not change the release; revocation of a credential needs an explicit state with a measured propagation limit, like the pointer revocation in ADR 0013 decision 6.

15. **Roles stay as the hybrid control plane defines them.** The distributor pushes releases, pointers and bindings. The Fleet Agent projects pools and reports status, including `SecretUnresolved`; it never carries, receives or stores a credential. The engine side receives credentials and decrypts them. No role is added for secrets.
16. **A run's secret scope comes from its pinned release, not from the pool.** Shared pools (ADR 0014) and their workers hold no secret authority. The engine's Broker resolves a reference only when (a) the run's pinned release declares it and (b) it belongs to the run's account, per operation, with the value held in memory for a short time and never passed to the harness or actor. The account in the encryption context (ADR 0005 decision 3) makes a wrong-account unwrap fail even if the check has a bug. A harness still makes model and tool calls, but through an **engine-side egress proxy**, not with a provider key. The harness sends the request to the proxy with a per-run credential that identifies the run; the proxy checks the run's account and pinned release (above), adds the provider key, forwards the request and streams the response back. The harness never holds the key, and the proxy is also the place for metering, rate limits and audit. Where a provider can issue short-lived scoped credentials (for example a cloud workload role per run), the engine may hand those out instead; that is a later step and provider-specific. *Verify* streaming and latency through the proxy, and how it fits the model-access layer chosen in the sibling branch's ADR 0009 (not read).
17. **SPIFFE/SPIRE is not adopted now.** The designed fleet identity is mTLS with a certificate bound to the fleet's credential plus a bearer token (`control-plane-poc.md`). SPIRE could later issue those certificates and authenticate workloads to OpenBao, without changing the interfaces above. The DT platform diagram shows no SPIRE.

## Not chosen

- **Encrypting credentials client-side to a fleet-held public key and relaying them through the control plane.** It keeps the control plane blind to plaintext but needs fleet key distribution, rotation and browser-side crypto. Revisit only if decision 13's intake is unreachable (open question 6).
- **Credential intake through the gateway or the Fleet Agent.** Both would break their trust boundaries (decision 15).
- **Replacing AWS in ADR 0005.** Nothing says AWS is dropped. Keeping both costs one more adapter, and the conformance suite keeps them equal.
- **Tenant credentials in OpenBao KV.** Rejected in decision 2.
- **HashiCorp Vault.** Business Source License; conflicts with the Apache-2.0 intent (ADR 0005).
- **The OpenBao Go client.** Deferred to a licence decision (decision 4).
- **Dynamic database credentials now.** OpenBao's database engine could issue short-lived Postgres roles, replacing RDS IAM authentication (ADR 0005 decision 9) off AWS. Not needed until a deployment cannot use RDS IAM; revisit then.

## Consequences

- A cluster to run: high availability, unseal, backup, upgrades. If OpenBao is unreachable or sealed, the engine cannot unwrap data keys, so tenant credentials are unusable until it recovers. The data-key cache (ADR 0005 decision 5) softens short outages only for keys already cached.
- Latency and load on Transit calls follow ADR 0005's cache decision; the TTL spike covers both providers.
- Audit moves from CloudTrail to OpenBao audit devices on this backend; alarms on the engine's key use must exist for both.
- OpenBao's policy model does not enforce tenant isolation for the engine, which reads many tenants under one identity. Tenant checks stay in Robotelos (ADR 0002 Broker, ADR 0007 authorization).

## Spikes before acceptance

1. **Derived-key context:** prove that a data key wrapped for one `account_id` and `conversation_id` cannot be unwrapped for another, and decide how this maps to ADR 0005 decision 3.
2. **Transit key granularity:** one key per environment against one key per account. Keys are cheap in OpenBao, unlike KMS, which may change the answer to ADR 0005 spike 1.
3. **Shredding:** the ADR 0004 spike, repeated with Transit (nothing recoverable from the database, the cache, or a restored backup, with the Transit key present).
4. **Kubernetes auth:** login, token renewal and behaviour when OpenBao fails over.
5. **Delivery:** file rotation of a Substrate token through the Agent and through External Secrets Operator.
6. **Pinned version and licence:** the OpenBao release to support, the licence of its container image and Go client, and whether MPL-2.0 is accepted for either.

## Open questions

1. **Why OpenBao?** The driver (on-premises, several clouds, a Telekom requirement, cost) decides how much of this is worth building and whether AWS or OpenBao is the default.
2. **DT requirements:** whether DT mandates a secrets store, key residency or an approval for key policy (as ADR 0005 open question 4). Not checked here. One input is known: the DT platform diagram supplied by the maintainer (2026-11-17) lists **AWS Secrets Manager** and IAM, IAM Roles Anywhere, T-PAM and CyberArk in its Security Plane, and EKS, RDS and S3 in its Resource Plane. It lists no OpenBao or Vault and does not name KMS or External Secrets Operator. On that platform OpenBao would be a self-operated workload outside the offered services, so ADR 0005 stays the default there and this ADR applies to deployments outside it. *Verify* with the platform team that KMS and External Secrets Operator are available.
3. **Storage backend and unseal:** PostgreSQL or Raft, and which auto-unseal.
4. **Who operates OpenBao:** the platform team, or each deployer?
5. **Go client licence:** accept MPL-2.0 for `openbao/api`, or keep the HTTP client. ADR 0008 (Apache-2.0 for the whole repository) does not decide dependency licences; the allowed list is in `scripts/dependency-licenses.ps1`.
6. **Intake reachability (decision 13):** browsers and CLIs must reach the engine-side intake of each fleet. Confirm that this is acceptable on the DT platform, where inbound paths may be restricted. If not, the sealed-envelope option under "Not chosen" returns.
7. **Binding schema (decision 12):** the exact fields of the environment binding and how a locator is written per backend (AWS name, OpenBao path, file).
8. **Short-lived scoped tokens (decision 16):** when, and for which providers, the engine stops proxying calls and issues them. ADR 0014 was only searched for secret mentions (none) and not read in full.

## Amendment to decision 14 (2026-12-09, slice 3b; drafted for owner review)

Not accepted; decision 14 is unchanged until the owner accepts this text. What slice 3b (robotelos/robotelos#193) built, read against the code on 2026-12-09:

- **Revocation is an explicit state.** A person revokes one version of a secret in one environment through the control plane (`POST .../secrets/{id}/versions/{version_id}:revoke`, CLI `revoke secret`). The control plane keeps the revocation in an insert-only, grow-only table and delivers it by pull: the fleet snapshot carries the set `secret_revocations` to agents that declare `supports_secret_revocations`. The account sees one state per version and environment: `GRANTED`, `PENDING`, `REVOKED` (every fleet holding the version applied it) or `UNRESOLVED`.
- **The status is reported, not assumed.** Each fleet reports `APPLIED` or `UNRESOLVED` per revoked version on the observation stream (kind `secret`) or by the unary `ReportSecrets` call. A fleet without a revoker database reports `UNRESOLVED`, never `APPLIED`. The report is per version, not per release as this decision first said; a per-release `SecretUnresolved` needs the engine resolver (design slice 2) and is not built.
- **Measured propagation limit.** Measured in step J of the plan and recorded in `docs/architecture/design-secrets.md`, section "Revocation propagation (measured)". Until that section holds numbers, no limit is claimed.
- **Decision 15 holds.** The Fleet Agent writes a revocation (a reference and a version id) through a database login that can only insert it; it never carries, receives or stores a credential value.
