// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package catalog holds the cases that the compatibility profiles of the IMS
// Application Server ask for. It only says what to test. It holds no results.
package catalog

import (
	"bytes"
	_ "embed"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

//go:embed catalog.json
var data []byte

// Load returns the validated catalog.
func Load() (telephony.Catalog, error) {
	return telephony.ReadCatalog(bytes.NewReader(data))
}
