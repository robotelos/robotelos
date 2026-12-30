// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package arcstandard holds the standard specification files that the CLI
// writes into other repositories. The files keep their own licence, CC BY-SA 4.0
// (_system/NOTICE.md, ADR 0067); only this Go file is Apache-2.0.
package arcstandard

import "embed"

// Files holds the metamodel, the templates, the anchors, the licence and the notice.
//
//go:embed all:_system/metamodel all:_system/templates all:_system/anchors _system/NOTICE.md _system/LICENSE-CC-BY-SA-4.0.txt
var Files embed.FS
