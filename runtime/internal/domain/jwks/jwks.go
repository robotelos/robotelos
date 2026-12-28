// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package jwks reads the public keys that the control plane publishes (a JWKS document) and finds the ES256 key of a key id.
// The verifiers of the signed grants share it (intakegrant, participationgrant). It is neutral: it imports neither plane nor
// the database. It writes no cryptography; the key format is go-jose's.
package jwks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/go-jose/go-jose/v4"
)

// ErrUnavailable means the keys could not be read, so nothing can be said about a token. A caller refuses the request (fail
// closed) and may retry later.
var ErrUnavailable = errors.New("jwks: the keys are unavailable")

// KeySource returns the published key set (a JWKS document). An error means the keys are unavailable.
type KeySource func(ctx context.Context) ([]byte, error)

func unavailable(cause error) error {
	return fmt.Errorf("%w: %w", ErrUnavailable, cause)
}

// KeyFor returns the one public ES256 key of the key id. When the set of source does not hold it, refresh, if not nil, is
// asked once, so that a rotation needs no restart. found is false when neither set holds exactly one such key. Keys that
// cannot be read are ErrUnavailable.
func KeyFor(ctx context.Context, source, refresh KeySource, kid string) (key any, found bool, err error) {
	key, found, err = lookup(ctx, source, kid)
	if err != nil || found || refresh == nil {
		return key, found, err
	}
	return lookup(ctx, refresh, kid)
}

// lookup reads the key set from source and returns the one key of the key id.
func lookup(ctx context.Context, source KeySource, kid string) (key any, found bool, err error) {
	raw, err := source(ctx)
	if err != nil {
		return nil, false, unavailable(err)
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(raw, &set); err != nil || len(set.Keys) == 0 {
		return nil, false, unavailable(errors.New("the key set is empty or malformed"))
	}
	keys := set.Key(kid)
	if len(keys) != 1 || (keys[0].Algorithm != "" && keys[0].Algorithm != string(jose.ES256)) || !keys[0].IsPublic() {
		return nil, false, nil
	}
	return keys[0].Key, true, nil
}
