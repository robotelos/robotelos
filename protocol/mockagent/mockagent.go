// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mockagent is a deterministic agent for tests and demos. It has no
// model, tools or effects. It echoes the last message, except that a message
// starting with "run " (any case) makes it ask for approval before it "runs" the command, and
// one starting with "pick " or "longpick " asks the person to choose one of the options.
package mockagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// Agent is the mock. Delay simulates thinking time; FailOn makes Reply fail
// when the last message contains the given text.
type Agent struct {
	Delay  time.Duration
	FailOn string
}

// ErrFailed is the error a failing mock agent returns.
var ErrFailed = errors.New("mockagent: induced failure")

func (a Agent) wait(ctx context.Context) error {
	if a.Delay <= 0 {
		return nil
	}
	t := time.NewTimer(a.Delay)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Reply implements the server's Agent port.
func (a Agent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	if err := a.wait(ctx); err != nil {
		return protocol.AgentTurn{}, err
	}
	text := lastText(history)
	if a.FailOn != "" && strings.Contains(text, a.FailOn) {
		return protocol.AgentTurn{}, ErrFailed
	}
	if len(text) > 4 && strings.EqualFold(text[:4], "run ") && strings.TrimSpace(text[4:]) != "" {
		cmd := strings.TrimSpace(text[4:])
		args, err := json.Marshal(map[string]string{"command": cmd})
		if err != nil {
			return protocol.AgentTurn{}, fmt.Errorf("encode approval arguments: %w", err)
		}
		return protocol.AgentTurn{
			Parts: []protocol.Part{protocol.TextPart("I need your approval to run: " + cmd)},
			Approval: &protocol.ApprovalRequest{
				CapabilityID: "run_command", ContractVersion: "1",
				Summary: "Run command: " + cmd, Arguments: args,
			},
		}, nil
	}
	if len(text) > 9 && strings.EqualFold(text[:9], "longpick ") {
		// "longpick tea,coffee" raises the same choice as "pick" with a question long enough that a person on a call can
		// answer before having heard it (ADR 0038 M8).
		return protocol.AgentTurn{
			Parts:  []protocol.Part{protocol.TextPart(LongQuestion)},
			Choice: &protocol.ChoiceRequest{Options: options(text[9:])},
		}, nil
	}
	if len(text) > 5 && strings.EqualFold(text[:5], "pick ") {
		// "pick tea,coffee,water" asks the person to choose one of the options.
		return protocol.AgentTurn{
			Parts:  []protocol.Part{protocol.TextPart("Which one do you want?")},
			Choice: &protocol.ChoiceRequest{Options: options(text[5:])},
		}, nil
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: " + text)}}, nil
}

// ChoiceOptions returns the options a message raises: those of "pick ..." or "longpick ...", none for any other message.
func ChoiceOptions(text string) []protocol.Option {
	switch {
	case len(text) > 9 && strings.EqualFold(text[:9], "longpick "):
		return options(text[9:])
	case len(text) > 5 && strings.EqualFold(text[:5], "pick "):
		return options(text[5:])
	}
	return nil
}

// options reads the options of "pick" and "longpick". A recognizer that heard them leaves the commas out and ends with a
// full stop, so without a comma the words are the options, and the end punctuation is never part of one.
func options(list string) []protocol.Option {
	rest := strings.TrimRight(strings.TrimSpace(list), ".!?")
	parts := strings.Split(rest, ",")
	if !strings.Contains(rest, ",") {
		parts = strings.Fields(rest)
	}
	var opts []protocol.Option
	for _, o := range parts {
		if o = strings.TrimSpace(o); o != "" {
			opts = append(opts, protocol.Option{ID: strings.ToLower(o), Label: o})
		}
	}
	return opts
}

// LongQuestion is the question of "longpick": about 180 words, some 22 s of the fake speech of the voice chain (120 ms a
// word), so that an answer spoken soon after it starts comes before the person has heard it.
const LongQuestion = "Before you choose, let me tell you a little about each of the options, because the choice matters more than it seems. " +
	"The first option has been on the menu for many years, and most guests who try it come back and order it again on their next visit. " +
	"It is served warm, in a large cup, with a small plate on the side, and the kitchen prepares it fresh for every single order. " +
	"The second option is newer, and the team added it after a long season of tasting and testing with regular guests from the neighbourhood. " +
	"It is a little stronger, it comes in a smaller cup, and many people like it best in the morning or right after a long lunch. " +
	"Both of them cost the same, both of them can be made without milk or sugar, and both of them can be taken away in a paper cup. " +
	"Please take your time, listen to the whole list, and then tell me which one of the options you would like me to note down for you today."

// Resume implements the server's Agent port: it reports what "happened".
func (a Agent) Resume(ctx context.Context, _ []protocol.Event, req protocol.ApprovalRequest, approved bool) (protocol.AgentTurn, error) {
	if err := a.wait(ctx); err != nil {
		return protocol.AgentTurn{}, err
	}
	var args struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(req.Arguments, &args)
	if !approved {
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Understood, I did not run it.")}}, nil
	}
	return protocol.AgentTurn{
		Parts:   []protocol.Part{protocol.TextPart("Done. Ran: " + args.Command)},
		Outcome: "succeeded",
	}, nil
}

func lastText(history []protocol.Event) string {
	if len(history) == 0 {
		return ""
	}
	var mc protocol.MessageContent
	if err := json.Unmarshal(history[len(history)-1].Content, &mc); err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range mc.Parts {
		if p.Text != nil {
			b.WriteString(*p.Text)
		}
	}
	return b.String()
}
