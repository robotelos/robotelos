// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

var history = []models.Message{
	{Role: models.RoleUser, Text: "first question"},
	{Role: models.RoleModel, Text: "first answer"},
	{Role: models.RoleUser, Text: "second question"},
}

func TestCompleteSendsTheInstructionsAndTheMessagesAndReturnsTheText(t *testing.T) {
	o := newOllama(t, "Hello, I am the pirate.")
	m := open(t, o)
	text, err := m.Complete(context.Background(), "", models.Spec{Name: "qwen3:8b", Temperature: 0.7}, "You are a pirate.", history)
	if err != nil || text != "Hello, I am the pirate." {
		t.Fatalf("text %q, err %v", text, err)
	}
	body := o.chat(t)
	if body["model"] != "qwen3:8b" {
		t.Errorf("model %v", body["model"])
	}
	if f, ok := body["format"]; ok && f != nil {
		t.Errorf("free text must not be limited by a schema: %v", f)
	}
	if opts, _ := body["options"].(map[string]any); opts["temperature"] != 0.7 {
		t.Errorf("temperature %v", body["options"])
	}
	var got []string
	for _, raw := range body["messages"].([]any) {
		msg := raw.(map[string]any)
		got = append(got, msg["role"].(string)+":"+msg["content"].(string))
	}
	want := []string{"system:You are a pirate.", "user:first question", "assistant:first answer", "user:second question"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("messages\n got %v\nwant %v", got, want)
	}
}

func TestCompleteRefusesAProviderThisProcessDoesNotServe(t *testing.T) {
	o := newOllama(t, "x")
	m := open(t, o)
	for _, provider := range []string{"azure", "openai"} {
		_, err := m.Complete(context.Background(), provider, models.Spec{Name: "qwen3:8b"}, "i", history)
		if !errors.Is(err, models.ErrModelNotServed) || models.IsOutage(err) {
			t.Errorf("provider %q: %v", provider, err)
		}
	}
	if _, err := m.Complete(context.Background(), "ollama", models.Spec{Name: "qwen3:8b"}, "i", history); err != nil {
		t.Errorf("the configured provider by name: %v", err)
	}
	if _, err := m.Complete(context.Background(), "", models.Spec{}, "i", history); !errors.Is(err, models.ErrModelNotServed) {
		t.Errorf("no model name: %v", err)
	}
}

func TestCompleteMapsAnUnknownModelOfOllamaToNotServed(t *testing.T) {
	o := newOllama(t, "x")
	o.status = http.StatusNotFound
	m := open(t, o)
	_, err := m.Complete(context.Background(), "", models.Spec{Name: "qwen3:8b"}, "i", history)
	if !errors.Is(err, models.ErrModelNotServed) || models.IsOutage(err) {
		t.Fatalf("a 404 means the model is not served: %v", err)
	}
}

func TestCompleteTreatsA503AsAnOutageNotAsNotServed(t *testing.T) {
	o := newOllama(t, "x")
	o.status = http.StatusServiceUnavailable
	m := open(t, o)
	_, err := m.Complete(context.Background(), "", models.Spec{Name: "qwen3:8b"}, "i", history)
	if !models.IsOutage(err) || errors.Is(err, models.ErrModelNotServed) {
		t.Fatalf("a 503 is an outage: %v", err)
	}
}

func TestCompleteRefusesMessagesItCannotSend(t *testing.T) {
	o := newOllama(t, "x")
	m := open(t, o)
	if _, err := m.Complete(context.Background(), "", models.Spec{Name: "qwen3:8b"}, "i", nil); err == nil {
		t.Error("no messages must be refused")
	}
	bad := []models.Message{{Role: "tool", Text: "x"}}
	if _, err := m.Complete(context.Background(), "", models.Spec{Name: "qwen3:8b"}, "i", bad); err == nil {
		t.Error("an unknown role must be refused")
	}
	o.mu.Lock()
	n := len(o.chats)
	o.mu.Unlock()
	if n != 0 {
		t.Errorf("a refused call must not reach the server, got %d requests", n)
	}
}

func TestCompleteOnAzureSendsNoSchemaAndMapsA404ToNotServed(t *testing.T) {
	a := newAzure(t, "azure text")
	m, err := models.Open(context.Background(), models.Config{
		Provider: models.ProviderAzure, Azure: models.AzureConfig{Endpoint: a.srv.URL, APIKey: "k"},
		ReAct: models.Spec{Name: "my-deployment"},
	})
	if err != nil {
		t.Fatal(err)
	}
	text, err := m.Complete(context.Background(), "azure", models.Spec{Name: "my-deployment"}, "Be brief.", history)
	if err != nil || text != "azure text" {
		t.Fatalf("text %q, err %v", text, err)
	}
	if rf, ok := a.bodies[len(a.bodies)-1]["response_format"]; ok {
		t.Errorf("free text must not carry a response format: %v", rf)
	}
	a.status = http.StatusNotFound
	if _, err := m.Complete(context.Background(), "azure", models.Spec{Name: "gone"}, "i", history); !errors.Is(err, models.ErrModelNotServed) {
		t.Errorf("a missing deployment: %v", err)
	}
	if _, err := m.Complete(context.Background(), "ollama", models.Spec{Name: "x"}, "i", history); !errors.Is(err, models.ErrModelNotServed) {
		t.Errorf("the other provider: %v", err)
	}
}
