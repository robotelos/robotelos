// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package db holds Robotelos's database schema. The SQL migrations are embedded so
// that the robotelos CLI can apply them without a repository checkout.
package db

import "embed"

// Migrations holds the migration chains, as shipped in the binary: the engine's in "migrations" and the
// control plane's in "control/migrations". Its files are the same files as db/migrations and
// db/control/migrations on disk; a test keeps them in step. The data database's chain is
// db/data/migrations and is not embedded: the fleet agent's installation applies it.
//
//go:embed migrations/*.sql control/migrations/*.sql
var Migrations embed.FS
