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
	"maps"
	"reflect"
	"slices"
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
	told := map[string]bool{}
	for _, first := range conversations {
		conversation, err := p.latestSegment(ctx, mark.Account, first)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("conversation %s: %w", first, err))
			continue
		}
		if told[conversation] {
			continue
		}
		told[conversation] = true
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

// maxSegments bounds the walk along a chain of segments.
const maxSegments = 1000

// latestSegment is the segment that goes on from the conversation (ADR 0004), or the conversation itself. A successor that is gone or
// not linked yet ends the walk: the link marks the goals again.
func (p GoalPublisher) latestSegment(ctx context.Context, account, conversation string) (string, error) {
	for range maxSegments {
		var next protocol.ConversationContent
		err := p.Conversations.View(store.WithAccount(ctx, account), conversation, func(r store.Reader) error {
			e, ok := r.Latest(protocol.TypeConversation, "")
			if !ok {
				return nil
			}
			return json.Unmarshal(e.Event.Content, &next)
		})
		switch {
		case errors.Is(err, store.ErrNotFound):
			return conversation, nil
		case err != nil:
			return "", fmt.Errorf("read the segment: %w", err)
		case next.Successor == "":
			return conversation, nil
		}
		conversation = next.Successor
	}
	return "", errors.New("the chain of segments has no end")
}

func (p GoalPublisher) publishInto(ctx context.Context, mark engine.GoalMark, conversation string) error {
	views, err := mark.Views(ctx, p.DB, conversation)
	if err != nil {
		return err
	}
	contents, err := p.contents(ctx, mark, views)
	if err != nil {
		return err
	}
	return p.Conversations.Update(store.WithAccount(ctx, mark.Account), conversation, func(tx store.Tx) error {
		sender, others := "", false
		for id, m := range tx.Members() {
			switch {
			case m.Membership != "join" && m.Membership != "invite":
			case m.Kind == "agent" && m.AgentID == mark.Owner.Agent:
				sender = id
			case m.Kind == "member" && id != mark.Owner.Principal:
				others = true
			}
		}
		// Never into a group, also not one that only the owner is in now, and never where somebody else is or is asked in.
		if sender == "" || others || !direct(tx) {
			return nil
		}
		var events []protocol.Event
		add := func(handle, previous string, content protocol.GoalContent) error {
			raw, err := json.Marshal(content)
			if err != nil {
				return fmt.Errorf("encode a goal: %w", err)
			}
			digest := sha256.Sum256([]byte(handle + "\x00" + previous + "\x00" + string(raw)))
			events = append(events, protocol.Event{
				EventID: "evt_" + hex.EncodeToString(digest[:16]), ConversationID: conversation, Type: protocol.TypeGoal, StateKey: &handle,
				Sender: sender, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: raw,
			})
			return nil
		}
		told, err := toldGoals(tx)
		if err != nil {
			return err
		}
		for _, c := range contents {
			previous := ""
			if t, ok := told[c.handle]; ok {
				delete(told, c.handle)
				now := c.content
				now.Revision = t.content.Revision
				if t.content.Revision >= c.content.Revision || reading(t.content, now) {
					continue // another publisher was further, or nothing a client sees changed
				}
				previous = t.event
			}
			if err := add(c.handle, previous, c.content); err != nil {
				return err
			}
		}
		// A goal that was told as open and is not listed anymore: the client takes it away.
		for _, handle := range slices.Sorted(maps.Keys(told)) {
			t := told[handle]
			if t.content.State == protocol.GoalStateGone || !engine.GoalState(t.content.State).Open() || t.content.Revision >= mark.Version {
				continue
			}
			gone := protocol.GoalContent{Revision: mark.Version, Kind: t.content.Kind, Name: t.content.Name, State: protocol.GoalStateGone}
			if err := add(handle, t.event, gone); err != nil {
				return err
			}
		}
		if len(events) == 0 {
			return nil
		}
		_, err = tx.Append("", "", events)
		return err
	})
}

// direct says whether the conversation is one of a person with an agent.
func direct(tx store.Tx) bool {
	e, ok := tx.Latest(protocol.TypeConversation, "")
	var c protocol.ConversationContent
	return ok && json.Unmarshal(e.Event.Content, &c) == nil && c.Kind == "direct"
}

type toldGoal struct {
	event   string
	content protocol.GoalContent
}

// toldGoals is what the conversation was told of each goal last.
func toldGoals(tx store.Tx) (map[string]toldGoal, error) {
	out := map[string]toldGoal{}
	for _, se := range tx.State() {
		if se.Event.Type != protocol.TypeGoal || se.Event.StateKey == nil {
			continue
		}
		t := toldGoal{event: se.Event.EventID}
		if err := json.Unmarshal(se.Event.Content, &t.content); err != nil {
			return nil, fmt.Errorf("read a goal as it was told: %w", err)
		}
		out[*se.Event.StateKey] = t
	}
	return out, nil
}

// reading says that the only change is that a watch, the goal's or that of its latest round, takes a reading: it is watched all the
// same, and telling both the reading and the wait after it would append an event with every look. now has the revision of was.
func reading(was, now protocol.GoalContent) bool {
	watched := func(before, after string) bool {
		return before == string(engine.GoalWatching) && after == string(engine.GoalWorking)
	}
	if watched(was.State, now.State) {
		now.State, now.Until = was.State, was.Until
	}
	if was.Round != nil && now.Round != nil && watched(was.Round.State, now.Round.State) {
		round := *now.Round
		round.State, now.Round = was.Round.State, &round
	}
	return reflect.DeepEqual(was, now)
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
