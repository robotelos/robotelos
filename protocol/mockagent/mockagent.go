// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mockagent is a deterministic agent for tests and demos. It has no
// model, tools or effects. It echoes the last message, except that a message
// starting with "run " (any case) makes it ask for approval before it "runs" the command.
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
	if len(text) > 5 && strings.EqualFold(text[:5], "pick ") {
		// "pick tea,coffee,water" asks the person to choose one of the options. A recognizer that heard it leaves the commas out and ends with a
		// full stop, so without a comma the words are the options, and the end punctuation is never part of one.
		rest := strings.TrimRight(strings.TrimSpace(text[5:]), ".!?")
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
		return protocol.AgentTurn{
			Parts:  []protocol.Part{protocol.TextPart("Which one do you want?")},
			Choice: &protocol.ChoiceRequest{Options: opts},
		}, nil
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: " + text)}}, nil
}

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
