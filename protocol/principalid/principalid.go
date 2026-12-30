// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package principalid defines the form of a principal's id: Prefix and what the issuer of the token wrote as its subject. The control
// plane writes the id of one of its users there, so that the id of a user and the id of their principal give each other without a table
// that maps them. Whoever builds or reads such an id uses this package.
package principalid

import (
	"strings"

	"github.com/google/uuid"
)

// Prefix begins the id of every principal that a verified token names. The participant id of an agent begins with it too, so the prefix
// alone proves no principal.
const Prefix = "par_"

// OfSubject is the id of the principal that the subject of a token names. A subject that has the prefix already is the id.
func OfSubject(subject string) string {
	if strings.HasPrefix(subject, Prefix) {
		return subject
	}
	return Prefix + subject
}

// Valid reports whether id has the form: the prefix and something after it.
func Valid(id string) bool {
	return len(id) > len(Prefix) && strings.HasPrefix(id, Prefix)
}

// User is the id of the control-plane user that a principal's id names, in its canonical form. It is false for a principal of any other
// kind: the end user of a gateway, a development token, or a subject of another issuer that is no UUID.
func User(id string) (string, bool) {
	subject, ok := strings.CutPrefix(id, Prefix)
	if !ok {
		return "", false
	}
	user, err := uuid.Parse(subject)
	if err != nil {
		return "", false
	}
	return user.String(), true
}
