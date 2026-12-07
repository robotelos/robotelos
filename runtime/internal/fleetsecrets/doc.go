// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleetsecrets keeps tenant secrets in the fleet as versioned envelopes (docs/architecture/design-secrets.md,
// slice 1). A value is encrypted with a random data key per version (AES-256-GCM); the data key is wrapped by a
// key-encryption key that a KeyProvider holds. The authenticated data is the length-prefixed tuple account,
// environment, secret and version, so a ciphertext moved to another tuple does not open.
//
// The package is neutral: it imports nothing of the control plane or the data plane, and no provider or Kubernetes
// type. A Store writes through the intake's database role (insert only) and reads through the engine's (select
// only, scoped to one account by row-level security). Errors and logs never hold a value or a key.
//
// Keys. The file provider is for development: it derives one key-encryption key per account from one master key
// (HKDF-SHA256), so a data key wrapped for one account does not unwrap for another. It cannot shred a single account,
// because every account key comes from the same master key. Shredding one account needs a key per account in a key
// service (an OpenBao Transit key or a KMS key per account), which is a later provider. A provider reports an
// authentication failure as ErrOpen and any other failure (an outage, an unreadable key) as ErrProvider.
//
// Slice 1 has no revoke, no rewrap and no delete. The only writer is the fleet intake (dataplane/intake), which calls Put under the
// intake role; Put returns ErrOutcomeUnknown when the commit's result was not learned.
package fleetsecrets
