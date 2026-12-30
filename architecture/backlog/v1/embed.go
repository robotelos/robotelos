// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package backlogv1 holds the standard issue templates and schemas. The files
// are both the catalog of this repository and the standard the CLI brings along.
package backlogv1

import "embed"

// Files holds the template catalog and the schemas it uses.
//
//go:embed template-catalog.yaml trace-payload.schema.json snapshot.schema.json
var Files embed.FS
