// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"context"
	"fmt"
)

// formatPersonal is the envelope of a credential that belongs to one person (ADR 0060 decision 6). It differs from format 1 in the
// authenticated data only, which also holds the person and the connection.
const formatPersonal = 2

const maxPrincipal = 512

// PersonalBinding names one version of the credential of one person's connection. SecretID of the Binding is the kind of the connection.
type PersonalBinding struct {
	Binding
	Principal    string // the verified principal, 1 to 512 bytes
	ConnectionID string // uuid
}

// Validate returns ErrInvalidBinding when a field is missing or malformed.
func (b PersonalBinding) Validate() error {
	if err := b.Binding.Validate(); err != nil {
		return err
	}
	if b.Principal == "" || len(b.Principal) > maxPrincipal {
		return fmt.Errorf("%w: the person is empty or longer than %d bytes", ErrInvalidBinding, maxPrincipal)
	}
	if !uuidFormat.MatchString(b.ConnectionID) {
		return fmt.Errorf("%w: the connection is not a uuid", ErrInvalidBinding)
	}
	return nil
}

func (b PersonalBinding) aad() []byte {
	return aadFor(formatPersonal, b.Binding, b.Principal, b.ConnectionID)
}

// SealPersonal is Seal for the credential of one person's connection.
func SealPersonal(ctx context.Context, kp KeyProvider, b PersonalBinding, value []byte) (Envelope, error) {
	if err := b.Validate(); err != nil {
		return Envelope{}, err
	}
	return seal(ctx, kp, b.Binding, formatPersonal, b.aad(), value)
}

// OpenPersonal is Open for the credential of one person's connection. An envelope that was sealed for another person or another
// connection is ErrOpen; an envelope of format 1 is ErrUnsupportedFormat.
func OpenPersonal(ctx context.Context, kp KeyProvider, b PersonalBinding, e Envelope) ([]byte, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return open(ctx, kp, b.Binding, formatPersonal, b.aad(), e)
}
