// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var (
	// ErrNoCorrelation says that a reply cannot be tied to a conversation: nobody was told at that address on that channel.
	ErrNoCorrelation = errors.New("proactive: the reply belongs to no notification")
	// ErrAmbiguousReply says that the address was told about more than one conversation or account and the reply does not say which.
	ErrAmbiguousReply = errors.New("proactive: the reply could belong to more than one conversation")
)

// Correlation is the conversation that a reply on a channel answers, and the person who may speak in it.
type Correlation struct {
	Account, Principal, Conversation, Event string
}

// Correlate says which conversation a reply that arrived on a channel belongs to. replyTo is the key of the notification that the provider
// says the reply answers (a quoted message); without it the reply belongs to the conversation of the last notification that was sent to
// the address. An address that was told about more than one conversation, or of more than one account, is not guessed: the reply is
// ambiguous and the person is asked which. A destination whose consent was revoked is not a speaker.
//
// The reply itself is then a message of the person in that conversation, through the same path as one that comes from a client, so the
// goal it answers sees it as it sees any other: an approval, an answer to a question, a new request.
func (n *Notifications) Correlate(ctx context.Context, channel, address, replyTo string) (Correlation, error) {
	const cols = `n.account_id, d.principal_id, n.conversation_id, n.event_id`
	var c Correlation
	if replyTo != "" {
		err := n.DB.QueryRowContext(ctx, `
			SELECT `+cols+` FROM robotelos_notifications n JOIN robotelos_notification_destinations d USING (destination_id)
			 WHERE n.notification_id = $1 AND d.channel = $2 AND d.address = $3 AND d.revoked_at IS NULL AND n.state IN ('SENT', 'UNKNOWN')`,
			replyTo, channel, address).Scan(&c.Account, &c.Principal, &c.Conversation, &c.Event)
		switch {
		case err == nil:
			return c, nil
		case !errors.Is(err, sql.ErrNoRows):
			return Correlation{}, fmt.Errorf("proactive: correlate a reply: %w", err)
		}
		return Correlation{}, ErrNoCorrelation
	}
	rows, err := n.DB.QueryContext(ctx, `
		SELECT DISTINCT ON (n.account_id, n.conversation_id) `+cols+` FROM robotelos_notifications n
		  JOIN robotelos_notification_destinations d USING (destination_id)
		 WHERE d.channel = $1 AND d.address = $2 AND d.revoked_at IS NULL AND n.state IN ('SENT', 'UNKNOWN')
		   AND n.updated_at > now() - interval '7 days'
		 ORDER BY n.account_id, n.conversation_id, n.updated_at DESC`, channel, address)
	if err != nil {
		return Correlation{}, fmt.Errorf("proactive: correlate a reply: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found []Correlation
	for rows.Next() {
		var c Correlation
		if err := rows.Scan(&c.Account, &c.Principal, &c.Conversation, &c.Event); err != nil {
			return Correlation{}, err
		}
		found = append(found, c)
	}
	if err := rows.Err(); err != nil {
		return Correlation{}, err
	}
	switch len(found) {
	case 0:
		return Correlation{}, ErrNoCorrelation
	case 1:
		return found[0], nil
	}
	return Correlation{}, ErrAmbiguousReply
}
