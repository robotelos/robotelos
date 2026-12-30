// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// publishRetry is how long an owner whose goals could not be told is left alone, unless their goals change.
const publishRetry = 10 * time.Second

// GoalPublisher tells an owner's clients how their goals stand (ADR 0064): one robotelos.goal state event per goal, in the conversations
// in which the owner is the only person, appended when what a client sees changed. It writes no words and makes no model call.
type GoalPublisher struct {
	DB            *sql.DB // connects as robotelos_engine
	Conversations store.Store
	Environment   string
}

var _ engine.GoalPublisher = GoalPublisher{}

// PublishGoals implements engine.GoalPublisher.
func (p GoalPublisher) PublishGoals(ctx context.Context) (bool, error) {
	mark, err := engine.DueGoalMark(ctx, p.DB, p.Environment)
	if err != nil || mark == nil {
		return false, err
	}
	if err := p.publish(ctx, *mark); err != nil {
		return false, errors.Join(fmt.Errorf("goalagent: publish the goals of account %s: %w", mark.Account, err), mark.Delay(ctx, p.DB, publishRetry))
	}
	return true, mark.Published(ctx, p.DB)
}

func (p GoalPublisher) publish(ctx context.Context, mark engine.GoalMark) error {
	conversations, err := mark.Conversations(ctx, p.DB)
	if err != nil {
		return err
	}
	alone := Alone(p.Conversations)
	var failed error
	for _, conversation := range conversations {
		only, err := alone(ctx, mark.Account, conversation, mark.Owner.Principal)
		if err == nil && only {
			err = p.publishInto(ctx, mark, conversation)
		}
		if err != nil { // one conversation that cannot be written does not keep the others from being told
			failed = errors.Join(failed, fmt.Errorf("conversation %s: %w", conversation, err))
		}
	}
	return failed
}

func (p GoalPublisher) publishInto(ctx context.Context, mark engine.GoalMark, conversation string) error {
	views, err := mark.Views(ctx, p.DB, conversation)
	if err != nil {
		return err
	}
	contents, err := p.contents(ctx, mark, views)
	if err != nil || len(contents) == 0 {
		return err
	}
	return p.Conversations.Update(store.WithAccount(ctx, mark.Account), conversation, func(tx store.Tx) error {
		sender, others := "", false
		for id, m := range tx.Members() {
			switch {
			case m.Membership != "join":
			case m.Kind == "agent" && m.AgentID == mark.Owner.Agent:
				sender = id
			case m.Kind == "member" && id != mark.Owner.Principal:
				others = true
			}
		}
		if sender == "" || others { // somebody else came in since it was looked at
			return nil
		}
		var events []protocol.Event
		for _, c := range contents {
			previous := ""
			if latest, ok := tx.Latest(protocol.TypeGoal, c.handle); ok {
				var was protocol.GoalContent
				if err := json.Unmarshal(latest.Event.Content, &was); err != nil {
					return fmt.Errorf("read the goal as it was told: %w", err)
				}
				now := c.content
				now.Revision = was.Revision
				if was.Revision >= c.content.Revision || reflect.DeepEqual(was, now) {
					continue // another publisher was further, or nothing a client sees changed
				}
				previous = latest.Event.EventID
			}
			raw, err := json.Marshal(c.content)
			if err != nil {
				return fmt.Errorf("encode a goal: %w", err)
			}
			digest := sha256.Sum256([]byte(c.handle + "\x00" + previous + "\x00" + string(raw)))
			key := c.handle
			events = append(events, protocol.Event{
				EventID: "evt_" + hex.EncodeToString(digest[:16]), ConversationID: conversation, Type: protocol.TypeGoal, StateKey: &key,
				Sender: sender, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: raw,
			})
		}
		if len(events) == 0 {
			return nil
		}
		_, err := tx.Append("", "", events)
		return err
	})
}

type goalContent struct {
	handle  string
	content protocol.GoalContent
}

// contents turns the views into what clients are told, under their handles. Goals that another person asked for are not the owner's.
func (p GoalPublisher) contents(ctx context.Context, mark engine.GoalMark, views []engine.GoalView) ([]goalContent, error) {
	keys := map[string][]string{}
	var waits []string
	for _, v := range views {
		if v.Others {
			continue
		}
		keys[goalKind(v)] = append(keys[goalKind(v)], v.Key)
		waits = append(waits, v.Waits...)
		if v.Round != nil {
			waits = append(waits, v.Round.Waits...)
		}
	}
	questions, err := mark.QuestionHandles(ctx, p.DB, waits)
	if err != nil {
		return nil, err
	}
	handles := map[string]map[string]string{}
	for kind, k := range keys {
		if handles[kind], err = mark.Handles(ctx, p.DB, kind, k); err != nil {
			return nil, err
		}
	}
	asked := func(ids []string) []string {
		var out []string
		for _, id := range ids {
			out = append(out, questions[id])
		}
		return out
	}
	var out []goalContent
	for _, v := range views {
		if v.Others {
			continue
		}
		c := protocol.GoalContent{
			Revision: mark.Version, Kind: goalKind(v), State: string(v.State), Reason: v.Reason, Name: v.Objective,
			Done: len(v.Done), Left: len(v.Left), Uncertain: len(v.Uncertain), Questions: asked(v.Waits),
			Next: stamp(v.Next), Until: stamp(v.Until),
		}
		if v.Schedule == nil {
			c.Next = "" // when a watch looks again moves with every look: telling it would append an event for each
		}
		if r := v.Round; r != nil {
			c.Round = &protocol.GoalRound{State: string(r.State), Reason: r.Reason, Questions: asked(r.Waits)}
		}
		out = append(out, goalContent{handle: handles[c.Kind][v.Key], content: c})
	}
	return out, nil
}

func goalKind(v engine.GoalView) string {
	if v.Schedule != nil {
		return protocol.GoalKindStanding
	}
	return protocol.GoalKindWork
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
