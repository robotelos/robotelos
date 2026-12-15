// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// maxLineageDepth is how many Predecessor links the walk follows. A rollover chain is usually zero to three segments long.
const maxLineageDepth = 64

// lineageReader is what the walk needs: a segment's home account and predecessor, and the root stored on a conversation's runs.
type lineageReader interface {
	// segment returns store.ErrNotFound for a conversation that does not exist.
	segment(ctx context.Context, conversation string) (account, predecessor string, err error)
	// runRoot is false when the conversation has no run in the account.
	runRoot(ctx context.Context, account, conversation string) (root string, ok bool, err error)
}

// lineageRoot is the candidate lineage root of a conversation for engine.Request.LineageRoot (design-cancel-with-approval.md 3.6). Empty
// when the conversation has no predecessor: the engine then takes the conversation id. A conversation that has runs keeps their root. Else
// the Predecessor links are followed one step at a time, and the nearest ancestor that has runs gives its root; without one the first
// segment is the root. A cycle, the depth cap, a missing segment or a segment of another account ends the walk with the conversation's own
// id and a logged reason. A read that fails is returned: the turn fails rather than guess.
func lineageRoot(ctx context.Context, src lineageReader, log *slog.Logger, account, conversation, predecessor string) (string, error) {
	if predecessor == "" {
		return "", nil
	}
	if root, ok, err := src.runRoot(ctx, account, conversation); err != nil {
		return "", fmt.Errorf("goalagent: read the lineage root of %s: %w", conversation, err)
	} else if ok {
		return root, nil
	}
	fallback := func(reason, at string) (string, error) {
		log.WarnContext(ctx, "goalagent: the lineage root falls back to the conversation", "conversation_id", conversation, "reason", reason, "segment", at)
		return conversation, nil
	}
	seen := map[string]bool{conversation: true}
	first, cur := conversation, predecessor
	for depth := 0; cur != ""; depth++ {
		if depth >= maxLineageDepth {
			return fallback("depth_cap", cur)
		}
		if seen[cur] {
			return fallback("cycle", cur)
		}
		seen[cur] = true
		acct, pred, err := src.segment(ctx, cur)
		if errors.Is(err, store.ErrNotFound) {
			return fallback("not_found", cur)
		}
		if err != nil {
			return "", fmt.Errorf("goalagent: read the predecessor %s of %s: %w", cur, conversation, err)
		}
		if acct != account {
			return fallback("foreign_account", cur)
		}
		root, ok, err := src.runRoot(ctx, account, cur)
		if err != nil {
			return "", fmt.Errorf("goalagent: read the lineage root of %s: %w", cur, err)
		}
		if ok {
			return root, nil
		}
		first, cur = cur, pred
	}
	return first, nil
}

// storeLineage reads segments from the conversation store and roots from the engine runs.
type storeLineage struct {
	conversations store.Store
	db            *sql.DB
}

func (s storeLineage) segment(ctx context.Context, conversation string) (account, predecessor string, err error) {
	// The lineage is walked to find the account: no account is known yet.
	err = s.conversations.View(store.AsSystem(ctx), conversation, func(r store.Reader) error {
		ev, ok := r.Latest(protocol.TypeConversation, "")
		if !ok {
			return store.ErrNotFound
		}
		var c protocol.ConversationContent
		if err := json.Unmarshal(ev.Event.Content, &c); err != nil {
			return fmt.Errorf("read the conversation event: %w", err)
		}
		account, predecessor = c.HomeAccount, c.Predecessor
		return nil
	})
	return account, predecessor, err
}

func (s storeLineage) runRoot(ctx context.Context, account, conversation string) (string, bool, error) {
	return engine.LineageRoot(ctx, s.db, account, conversation)
}
