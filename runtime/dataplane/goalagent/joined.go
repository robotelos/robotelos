// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"errors"

	"github.com/robotelos/robotelos/protocol/server/store"
)

// Joined says whether a person has joined a conversation (engine.Config.Joined). Nobody is in a conversation that is gone.
func Joined(st store.Store) func(ctx context.Context, account, conversation, subject string) (bool, error) {
	return func(ctx context.Context, account, conversation, subject string) (bool, error) {
		joined := false
		err := st.View(store.WithAccount(ctx, account), conversation, func(rd store.Reader) error {
			m, ok := rd.Member(subject)
			joined = ok && m.Membership == "join"
			return nil
		})
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return joined, err
	}
}
