// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
)

// CloseConversation ends the part the agents play in an old conversation: it opens the conversation
// as the runner's principal (the owner) and removes every agent that has joined, then reads the
// participants again. The protocol has no other way to stop a conversation; unsubscribing does not.
func CloseConversation(ctx context.Context, t e2e.Target, conversationID string) error {
	cl, err := robotelos.Connect(ctx, robotelos.Options{Transport: t.Transport, URL: t.URL, Token: t.Token, ClientName: "robotelos-test-resume", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = cl.Close() }()
	conv, err := cl.Open(ctx, conversationID)
	if err != nil {
		return err
	}
	for _, p := range conv.Participants() {
		if p.Kind == "agent" && p.Membership == "join" {
			if err := conv.Remove(ctx, p.ID); err != nil {
				return fmt.Errorf("remove agent %s: %w", p.ID, err)
			}
		}
	}
	_ = conv.Close(ctx)
	again, err := cl.Open(ctx, conversationID)
	if err != nil {
		return err
	}
	for _, p := range again.Participants() {
		if p.Kind == "agent" && p.Membership == "join" {
			return fmt.Errorf("agent %s is still in conversation %s", p.ID, conversationID)
		}
	}
	return nil
}

// effectsAreAttributed reads the provider's record and is an error when an effect names no conversation.
func effectsAreAttributed(ctx context.Context, endpoint string) error {
	if endpoint == "" {
		return errors.New("the target has no effects address to read the attribution from")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/v1/effects", http.NoBody)
	if err != nil {
		return fmt.Errorf("build the request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("read the provider's record: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the provider's record answered HTTP %d", resp.StatusCode)
	}
	var effects []struct {
		ConversationID string `json:"conversation_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&effects); err != nil {
		return fmt.Errorf("decode the provider's record: %w", err)
	}
	for _, e := range effects {
		if e.ConversationID == "" {
			return errors.New("the provider's record has an effect with no conversation id: effect attribution is missing")
		}
	}
	return nil
}
