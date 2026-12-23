// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
)

// richSchema is a schema release admission (toolschema) accepts and the planner profile (inputschema) does not:
// it has $ref, $defs and oneOf.
const richSchema = `{"type":"object","required":["when"],"properties":{"when":{"$ref":"#/$defs/when"}},
 "$defs":{"when":{"oneOf":[{"type":"string","format":"date"},{"type":"integer","minimum":0}]}}}`

func agentWithTools(tools ...react.Tool) engine.Agent {
	a := releasedAgent()
	a.React.Tools = tools
	return a
}

func richTool() react.Tool {
	return react.Tool{
		ServerID: "server-id-1", ServerVersionID: "server-version-1", Server: "calendar", Name: "add_entry",
		ToolVersionID: "tool-version-add_entry", TimeoutMS: 1000, Description: "Adds an entry.", InputSchema: json.RawMessage(richSchema),
	}
}

// offeredSchema is the parameters of the first tool of a chat request, as the provider got them.
func offeredSchema(t *testing.T, body map[string]any) any {
	t.Helper()
	tools, _ := body["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("no tool was offered: %v", body)
	}
	tool, _ := tools[0].(map[string]any)
	fn, _ := tool["function"].(map[string]any)
	return fn["parameters"]
}

// SP1: a schema with $ref, $defs and oneOf, which release admission accepts, must reach the model as it was
// published. The engine does not rewrite it and the adapter does not refuse it.
func TestASchemaWithRefDefsAndOneOfReachesTheProviderUnchanged(t *testing.T) {
	var want any
	if err := json.Unmarshal([]byte(richSchema), &want); err != nil {
		t.Fatal(err)
	}
	t.Run("ollama", func(t *testing.T) {
		server := newToolServer(t, textAnswer("Done."))
		if _, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{Agent: agentWithTools(richTool()), Text: "hi", Step: 1}); err != nil {
			t.Fatal(err)
		}
		if got := offeredSchema(t, server.lastBody(t)); !reflect.DeepEqual(got, want) {
			t.Errorf("the provider got\n%v\nwant\n%v", got, want)
		}
	})
	t.Run("azure", func(t *testing.T) {
		a := newAzure(t, "Done.")
		if _, err := openProvider(t, models.ProviderAzure, a.srv.URL).ReAct().Step(context.Background(), engine.StepRequest{Agent: agentWithTools(richTool()), Text: "hi", Step: 1}); err != nil {
			t.Fatal(err)
		}
		body, _, _ := a.last(t)
		if got := offeredSchema(t, body); !reflect.DeepEqual(got, want) {
			t.Errorf("the provider got\n%v\nwant\n%v", got, want)
		}
	})
}

// The engine settles an unknown tool (not_linked) and sends arguments that break the schema (the MCP server
// judges them): the adapter hands both on as requests and does not fail the step.
func TestAnUnknownToolAndArgumentsThatBreakTheSchemaComeBackAsRequests(t *testing.T) {
	for name, call := range map[string]map[string]any{
		"an unknown tool":                    {"name": "delete_all", "arguments": map[string]any{"x": 1}},
		"a wrong type":                       {"name": "add_entry", "arguments": map[string]any{"title": 5}},
		"a missing required field and extra": {"name": "add_entry", "arguments": map[string]any{"other": true}},
	} {
		server := newToolServer(t, toolCallAnswer("", call))
		got, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{Agent: releasedAgent(), Text: "hi", Step: 1})
		if err != nil || len(got.Requests) != 1 || got.Requests[0].Name != call["name"] {
			t.Errorf("%s: %+v, %v, want the request handed on", name, got, err)
			continue
		}
		want, _ := json.Marshal(call["arguments"])
		if string(got.Requests[0].Input) != string(want) {
			t.Errorf("%s: input %s, want %s", name, got.Requests[0].Input, want)
		}
	}
}

func TestAReactStepWithTwoToolsOfOneNameIsRefusedBeforeItIsSent(t *testing.T) {
	server := newToolServer(t, textAnswer("Done."))
	_, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{Agent: agentWithTools(richTool(), richTool()), Text: "hi", Step: 1})
	if !errors.Is(err, engine.ErrRefused) {
		t.Errorf("%v, want ErrRefused", err)
	}
	if n := server.requestCount(); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
}

func TestAToolSchemaReleaseAdmissionRefusesIsRefusedBeforeItIsSent(t *testing.T) {
	for name, schema := range map[string]string{
		"a root that is no object": `{"type":"string"}`,
		"a recursive reference":    `{"type":"object","properties":{"self":{"$ref":"#"}}}`,
		"a remote reference":       `{"type":"object","properties":{"a":{"$ref":"https://example.com/s"}}}`,
		"no schema":                ``,
	} {
		server := newToolServer(t, textAnswer("Done."))
		tool := richTool()
		tool.InputSchema = json.RawMessage(schema)
		_, err := openReAct(t, server).ReAct().Step(context.Background(), engine.StepRequest{Agent: agentWithTools(tool), Text: "hi", Step: 1})
		if !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v, want ErrRefused", name, err)
		}
		if n := server.requestCount(); n != 0 {
			t.Errorf("%s: %d requests were sent", name, n)
		}
	}
}
