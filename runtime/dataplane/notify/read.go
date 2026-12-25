// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package notify

import (
	"context"
	"encoding/json"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// ConversationReads is Reads from the conversations: a person has read a message when their read state (robotelos.read, ADR 0053)
// names it or a later event. It reads as the application role, bound to the account.
type ConversationReads struct {
	Store store.Store
}

// HasRead implements Reads. A message or a read state the conversation does not hold is not read.
func (r ConversationReads) HasRead(ctx context.Context, account, conversation, principal, eventID string) (bool, error) {
	var read bool
	err := r.Store.View(store.WithAccount(ctx, account), conversation, func(rd store.Reader) error {
		st, ok := rd.Latest(protocol.TypeRead, principal)
		if !ok {
			return nil
		}
		var rc protocol.ReadContent
		if json.Unmarshal(st.Event.Content, &rc) != nil {
			return nil
		}
		ev, ok := rd.Event(eventID)
		read = ok && ev.Seq <= rc.Seq
		return nil
	})
	return read, err
}
