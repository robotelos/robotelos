# ADR 0004: Retention, erasure and GDPR

- **Status:** Proposed, 2026-11-13. Partly built: retention classes, segment columns, the class-and-month partitioned journal (migration `20261113120700`), idle close, expiry purge with tombstones, and receipt and turn sweeps (`runtime/cmd/retention`, migration `20261113120900`). Segment rollover is built for the explicit-successor design (`conversation_ended` error with the successor id; `ConversationContent.predecessor` and `successor`; `protocol/server/segments.go`). The Go client SDK follows the successor (`protocol/client/robotelos`, `client.Successor`). Not built: other SDKs and channel adapters following it, a thread view across segments, encryption and key destruction, subject erasure and export, partition drops. Raised by the project owner while preparing the partitioning in ADR 0003. Not legal advice: the legal bases, retention periods and the Telekom-specific duties below must be confirmed by the data protection officer and counsel before this is accepted.
- **Implemented:** partly (2026-11-25), as the status line above lists. Verified by existence: `runtime/cmd/retention`, migrations `20261113120700` and `20261113120900`.
- **Amended by:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29): goals, runs, standing goals and Operations are kept and erased per owner, not with a conversation's segments (decision 9).
- **Scope:** How stored data is deleted automatically, the unit of deletion, how a data subject's data is erased or exported, and what the storage design must provide so that this is possible.
- **Evidence:** `db/migrations/*` (2026-11-13), ADR 0002 (chain digests, append-only ledger), ADR 0003 (partitioning, replicas), `queues-and-schedulers.md` (retention sweeps). Statements about GDPR articles are from general knowledge.

## In short

**Problem.** The conversation journal is append-only for integrity and replay, while GDPR requires storage limitation and erasure. Conversations hold personal data, and the engine adds copies in transcripts, ledger rows, object storage, replicas and backups.

**Options.**

- A time-to-live per event
- Plain row deletion without encryption
- One encryption key per data subject
- Retention per conversation, with a key per conversation that can be destroyed

**Decision.** The unit of retention is the conversation, never the single event. Goals and their runs are kept and erased per owner instead (changed on 2026-12-29). A conversation moves from active to closed to expired to purged. Erasure destroys the conversation's key (crypto-shredding), so copies in backups and replicas become unreadable without breaking replay.

## Context

The journal is append-only with contiguous `seq`, and the application role can insert and read events but never update or delete them. That is right for integrity and replay, and it is the opposite of what storage limitation (Art. 5(1)(e)) and erasure (Art. 17) need. Conversations carry free text, names, phone numbers and attachments. The engine adds more copies: transcripts, Operation ledger rows, model requests, payloads in object storage, replicas, backups, and hints on a bus.

Deutsche Telekom would be the controller and Robotelos its processor (Art. 28), so Robotelos must make the controller's retention and erasure decisions executable and provable. Telephony adds telecommunications-secrecy rules and sector retention duties (billing and traffic data) that can require keeping some data longer than conversation content and deleting other data sooner.

## Decision

1. **The unit of retention is the conversation, never the single event.** Events are not given a TTL: deleting one would break the contiguous `seq`, the replay of an execution and the chain digests. A conversation moves `ACTIVE -> CLOSED` (explicitly or after an idle timeout) `-> EXPIRED` (when `retention_until` passes) `-> PURGED`. `retention_until` is `closed_at` plus the period of the conversation's **retention class**.
2. **Retention is policy per account and class, set by the controller.** A class is a small fixed set (for example `content-30d`, `content-1y`, `metadata-10y`), chosen by account, channel and conversation type at creation and recorded on the conversation. Content and metadata have **separate classes**: the skeleton of an event (conversation, `seq`, type, timestamps, participant ids as pseudonyms) may be kept for a legal duty while the payload is deleted earlier. A **legal hold** flag blocks expiry and is itself audited.
3. **Content is stored encrypted under a per-conversation data key.** The event payload (`event`) is stored as ciphertext with a `key_id`; a data key is wrapped by a master key in a KMS (envelope encryption). Deleting a conversation's content, and making it unreadable in **every copy including backups, replicas and PITR**, is destroying its data key (crypto-shredding). Row deletion then reclaims space later and is not what makes the data unreadable. This is the practical answer to "deleted data lives on in backups"; confirm with the DPO that it satisfies the supervisory authority's expectation.
4. **Digests and chains are computed over ciphertext (or over a digest that survives key destruction), never over plaintext.** A hash of guessable personal data can itself be personal data, and a chain over plaintext cannot be verified after erasure. ADR 0002's `requested_digest`, `result_digest` and `chain` follow this rule, so an erased conversation's skeleton still verifies.
5. **Erasure of one data subject inside a live or shared conversation is a redaction, not a delete.** A privileged operation replaces the payloads of the subject's events with a tombstone (type, `seq` and time stay), writes an audited `redaction` record without personal data, and never changes `seq`. It runs under a separate database role (`robotelos_retention`) that is the only one with `UPDATE`/`DELETE` on journal tables; `robotelos_app` stays append-only.
6. **A subject index makes access, export and erasure possible.** A table maps a pseudonymous `subject_id` (supplied by the account, for example a customer id; no phone numbers or names) to the conversations they took part in. Art. 15/20 export and Art. 17 erasure are **durable jobs** that read this index, fan out per conversation (and so per shard), and record a receipt; the job is complete only when every store has confirmed.
7. **Every copy follows the same lifecycle.** The purge job covers the journal, members, pending approvals, agent turns, the engine's executions, ledger and wakeups, payloads in object storage, search or analytics projections, caches, and the model-provider side (a sub-processor under the controller's contract, with its own retention). Replicas follow by replication; backups by decision 3 or, where crypto-shredding is not used, by a short backup retention plus re-applying deletions after a restore. The hint bus carries ids only, never content.
8. **Short-lived operational data has its own short TTL**, independent of the conversation: command receipts (the idempotency window, for example 30 days; a retry later than that is a new command), finished agent turns, finished wakeups and dispatch rows. They hold responses and so may contain personal data. This replaces the unbounded growth of the receipts table.
9. **A purged conversation leaves a tombstone** in a table that holds only the id, account, purge time, reason and the job receipt, so reads answer "gone", an id is never reused, and the controller can prove deletion (Art. 5(2)) without keeping the data. Tombstones have their own long retention.
10. **Deletion runs as scheduled jobs, per shard, in bounded batches** (`queues-and-schedulers.md`: `robotelos_jobs` with `run_at`, claimed with `SKIP LOCKED`). An expiry sweep claims conversations with `retention_until < now()` and `legal_hold = false`, destroys the key, deletes rows in batches (or marks them for partition drop), and writes the tombstone, all idempotent and resumable after a crash. Failures retry and alert; a conversation that cannot be purged is visible on an operator list.
11. **Partitioning follows retention (changes ADR 0003 decision 4).** Dropping a partition is the cheap bulk delete, but it works only if every row in it has expired. A partition by *creation month* is pinned by any long-lived conversation, and accounts with different retention classes expire at different times. Therefore: (a) cap the lifetime of a conversation segment (for example 12 months; a longer customer thread is a chain of linked segments), so a partition by creation month becomes fully expired after `cap + longest class`; (b) put the retention class in the partition key (list partition by class, sub-partition by month), so each partition has one expiry date; (c) until volume demands it, purge by batched `DELETE` plus key destruction, and keep the key shape ready. Recommended: (a) and (b), with (c) first.
12. **Data minimisation and security by design (Art. 25, 32).** Only durable turns, decisions and Operations are stored; no audio frames, partial transcripts or token deltas. Payloads carry no personal data in ids, event types or `state_key`. Tenant isolation by row level security stays; access to decrypt is per service role through the KMS and is logged. Data stays in the contracted EU region, including replicas and backups.
13. **Records the controller needs from us (Art. 28, 30, 35).** Machine-readable retention policy per account, the erasure and export job log, the sub-processor list (cloud, KMS, model providers), and input for a data protection impact assessment; the telephony recording and AI-assistance cases will need one.

## Consequences

- The journal stays append-only for the application and for replay; erasure becomes a key operation plus a controlled redaction path, both audited.
- Event payloads become `bytea`: no SQL-side inspection of event JSON (current code reads columns such as `event_type` and `state_key`, not JSON fields), and a KMS call or a cached key on each read and write. Per-conversation data keys are cached with a short TTL; measure the added latency.
- Retention class, `retention_until`, `legal_hold`, key id and status columns are added to the conversation row; the partition key changes as in decision 11.
- Shared conversations need a rule for whose retention governs when participants belong to different controllers or subjects; open below.

## Alternatives considered

- **TTL per event.** Simple, but breaks `seq` contiguity, replay and chains. Rejected.
- **Plain row deletion with no encryption.** Leaves data in backups and replicas until they age out; every erasure becomes a data-engineering project. Acceptable only with a documented short backup retention; weaker.
- **Per-subject keys instead of per-conversation.** Gives subject-level erasure cleanly but needs a key per participant and per-event key selection, and shared conversations make it unclear which key encrypts a message. Per-conversation keys plus redaction (decision 5) is simpler; revisit if redaction volume is high.
- **Never store personal data in the journal** (pointers to the customer's own systems only). Strongest for GDPR, but the product is the conversation; useful for specific fields (account numbers, identifiers) and should be applied there.

## Open questions

1. **Policy numbers from the controller and counsel:** retention per class and channel; the legal basis and period for call and chat content, and for AI-processed content; which metadata falls under sector retention duties; legal-hold process.
2. **Shared conversations:** several subjects, or an employee and a customer, in one conversation. Who may demand erasure, and what exactly is redacted?
3. **Conversation segments:** is a 12-month cap acceptable for customer threads, and how are segments linked without a long-lived row that pins data? (Same question as customer identity across channels, ADR 0003.)
4. **KMS and key handling on AWS:** use KMS envelope encryption with a key per account and a data key per conversation; confirm quotas and latency, and the key-deletion waiting period (KMS enforces a minimum, which delays "immediate" shredding; a Robotelos-side wrapped data key that is deleted at once may be required).
5. **Backups and PITR on RDS:** retention window of snapshots and PITR, and whether crypto-shredding alone is accepted by the DPO.
6. **Digest design:** which digests survive erasure (ciphertext digest, or a keyed MAC), and how the chain is verified after redaction.
7. **Model providers and tools:** each is a sub-processor; confirm zero-retention terms, and how a deletion request reaches them.
8. **Spikes:** (a) a purge job at target volume per shard, including the partition-drop path; (b) the cost of per-conversation encryption on the commit path; (c) an erasure job end to end across journal, ledger, object storage and replicas, with proof that nothing readable remains, backups included.
