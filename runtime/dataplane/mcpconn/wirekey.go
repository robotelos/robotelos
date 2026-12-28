// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// wireKeyVersion tags the framing of WireKey. Changing the framing needs a new tag, because a server that stored
// a key recognises a repeated call only if every deploy derives the same value.
const wireKeyVersion = "v1"

// WireKey is the idempotency key the server sees: the lowercase hex SHA-256 of three parts, the version tag, the
// account and the engine's idempotency key, each written as an 8-byte big-endian length followed by its bytes. The
// length prefix keeps ("a","bc") and ("ab","c") apart; the account keeps two accounts apart on a shared server; the
// hash keeps the run and operation identifiers of the engine key off the wire. Every attempt of one operation has
// the same engine key and so the same wire key. An empty engine key gives an empty wire key: nothing is sent.
func WireKey(accountID, idempotencyKey string) string {
	if idempotencyKey == "" {
		return ""
	}
	h := sha256.New()
	var n [8]byte
	for _, part := range []string{wireKeyVersion, accountID, idempotencyKey} {
		binary.BigEndian.PutUint64(n[:], uint64(len(part)))
		h.Write(n[:])
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}
