// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package db holds Robotelos's database schema. The SQL migrations are embedded so
// that the robotelos CLI can apply them without a repository checkout.
package db

import "embed"

// Migrations holds the migration chains, as shipped in the binary: the engine's in "migrations", the
// control plane's in "control/migrations" and the data database's in "data/migrations". Its files are the
// same files as db/migrations, db/control/migrations and db/data/migrations on disk. The data chain shares
// version numbers with the control chain, so the two never share a database; the data database holds the engine
// chain and the data chain, each applied by its name.
//
//go:embed migrations/*.sql control/migrations/*.sql data/migrations/*.sql
var Migrations embed.FS
