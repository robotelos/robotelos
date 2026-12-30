// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package personalconn keeps the connections of single persons to outside services and finds the one a run may use (ADR 0060 decisions 3
// to 6, robotelos/robotelos#946).
//
// A connection belongs to one person. Resolver.Resolve is the only way from a run to a credential, and it takes the run and the
// capability and nothing else: account, person and environment come from the run as it was stored, the kind of service from the
// capability. There is no fallback to another participant, the owner of the agent, a connection of the account or a service account. If the
// lookup were ever wrong, the credential would still not open, because person and connection are part of what is encrypted
// (fleetsecrets.OpenPersonal).
//
// Both types use the database role robotelos_broker, which alone reaches the tables; the engine role does not. No production code uses
// this package yet. The checks of ADR 0060 decision 8 (the signed right, membership, consent), refreshing a real token and the transport
// that attaches it come with robotelos/robotelos#947 and robotelos/robotelos#948; until then only a static test credential may be stored.
//
// Before production code uses it, the engine must also refuse a change, an approval or a resume that comes by another path than the run
// (docs/architecture/design-gateway-end-user-identity.md, slice 3): the path of a run says how the work was started, not who steered it
// since.
package personalconn
