// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package schema derives the JSON Schema of the RoboCoP version 1 wire types from
// the Go types in package protocol, using github.com/google/jsonschema-go. The
// generated document is committed as robotelos-protocol-v1.schema.json, and a test
// fails when the committed file no longer matches the Go types.
//
// The schema describes shape only: fields, types and which fields are required.
// Rules such as digest canonicalization, cursor ordering and the approval checks
// are in the specification and the conformance suite.
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/robotelos/robotelos/protocol"
)

// ID names the document. It is an identifier, not a URL that is fetched.
const ID = "https://github.com/robotelos/robotelos/protocol/schema/robotelos-protocol-v1.schema.json"

// typeSchemas tells the generator how to describe types it cannot infer.
var typeSchemas = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[json.RawMessage](): {Description: "Any JSON value."},
	reflect.TypeFor[any]():             {Description: "Any JSON value."},
	// encoding/json writes []byte as base64 text.
	reflect.TypeFor[[]byte](): {Type: "string", ContentEncoding: "base64"},
}

// Generate returns the schema document, indented and ending with a newline.
func Generate() ([]byte, error) {
	defs := map[string]any{}
	opts := &jsonschema.ForOptions{TypeSchemas: typeSchemas}

	if err := addType[protocol.Request](defs, opts, "Request"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Response](defs, opts, "Response"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Push](defs, opts, "Push"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Command](defs, opts, "Command"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Receipt](defs, opts, "Receipt"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Event](defs, opts, "Event"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Frame](defs, opts, "Frame"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Snapshot](defs, opts, "Snapshot"); err != nil {
		return nil, err
	}
	if err := addType[protocol.InitializeRequest](defs, opts, "InitializeRequest"); err != nil {
		return nil, err
	}
	if err := addType[protocol.InitializeResult](defs, opts, "InitializeResult"); err != nil {
		return nil, err
	}
	if err := addType[protocol.RefreshAuthRequest](defs, opts, "RefreshAuthRequest"); err != nil {
		return nil, err
	}
	if err := addType[protocol.RefreshAuthResult](defs, opts, "RefreshAuthResult"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SubscribeRequest](defs, opts, "SubscribeRequest"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SubscribeResult](defs, opts, "SubscribeResult"); err != nil {
		return nil, err
	}
	if err := addType[protocol.ReadAfterRequest](defs, opts, "ReadAfterRequest"); err != nil {
		return nil, err
	}
	if err := addType[protocol.ReadAfterResult](defs, opts, "ReadAfterResult"); err != nil {
		return nil, err
	}
	if err := addType[protocol.GetReceiptRequest](defs, opts, "GetReceiptRequest"); err != nil {
		return nil, err
	}
	if err := addType[protocol.UnsubscribeRequest](defs, opts, "UnsubscribeRequest"); err != nil {
		return nil, err
	}
	if err := addType[protocol.FramesPush](defs, opts, "FramesPush"); err != nil {
		return nil, err
	}
	if err := addType[protocol.ResnapshotRequired](defs, opts, "ResnapshotRequired"); err != nil {
		return nil, err
	}
	if err := addType[protocol.EphemeralFrame](defs, opts, "EphemeralFrame"); err != nil {
		return nil, err
	}
	if err := addType[protocol.Discovery](defs, opts, "Discovery"); err != nil {
		return nil, err
	}
	// Content types, referenced from the mappings below.
	if err := addType[protocol.ConversationContent](defs, opts, "ConversationContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.ParticipantContent](defs, opts, "ParticipantContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.MessageContent](defs, opts, "MessageContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.OutcomeContent](defs, opts, "OutcomeContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.ObligationContent](defs, opts, "ObligationContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.GoalContent](defs, opts, "GoalContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SurfaceContent](defs, opts, "SurfaceContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.CreateConversationContent](defs, opts, "CreateConversationContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.HeardContent](defs, opts, "HeardContent"); err != nil {
		return nil, err
	}
	// The generator cannot see a closed enum in a Go string; the server refuses any other value (ADR 0038 M14).
	if err := setEnum(defs, "HeardContent", "spoke_before_end", protocol.SpokeYes, protocol.SpokeNo, protocol.SpokeUnknown); err != nil {
		return nil, err
	}
	if err := addType[protocol.MarkHeardTarget](defs, opts, "MarkHeardTarget"); err != nil {
		return nil, err
	}
	if err := addType[protocol.MarkReadTarget](defs, opts, "MarkReadTarget"); err != nil {
		return nil, err
	}
	if err := addType[protocol.ReadContent](defs, opts, "ReadContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SubmitMessageContent](defs, opts, "SubmitMessageContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.UpdateParticipantTarget](defs, opts, "UpdateParticipantTarget"); err != nil {
		return nil, err
	}
	if err := addType[protocol.UpdateParticipantContent](defs, opts, "UpdateParticipantContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.AnswerObligationTarget](defs, opts, "AnswerObligationTarget"); err != nil {
		return nil, err
	}
	if err := addType[protocol.AnswerObligationContent](defs, opts, "AnswerObligationContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SurfaceActionTarget](defs, opts, "SurfaceActionTarget"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SurfaceActionContent](defs, opts, "SurfaceActionContent"); err != nil {
		return nil, err
	}
	if err := addType[protocol.SurfacePressContent](defs, opts, "SurfacePressContent"); err != nil {
		return nil, err
	}

	// Event and command content depend on the type field, which JSON Schema
	// cannot select on directly. These extension keywords map each type to its
	// content schema; the conformance suite checks the mapping in use.
	defs["Event"].(map[string]any)["x-robotelos-content-by-type"] = map[string]any{
		protocol.TypeConversation: ref("ConversationContent"),
		protocol.TypeParticipant:  ref("ParticipantContent"),
		protocol.TypeMessage:      ref("MessageContent"),
		protocol.TypeOutcome:      ref("OutcomeContent"),
		protocol.TypeObligation:   ref("ObligationContent"),
		protocol.TypeSurface:      ref("SurfaceContent"),
		protocol.TypeGoal:         ref("GoalContent"),
		protocol.TypeHeard:        ref("HeardContent"),
		protocol.TypeRead:         ref("ReadContent"),
		protocol.TypeSurfacePress: ref("SurfacePressContent"),
	}
	defs["Command"].(map[string]any)["x-robotelos-content-by-type"] = map[string]any{
		protocol.CmdCreateConversation: ref("CreateConversationContent"),
		protocol.CmdSubmitMessage:      ref("SubmitMessageContent"),
		protocol.CmdUpdateParticipant:  ref("UpdateParticipantContent"),
		protocol.CmdAnswerObligation:   ref("AnswerObligationContent"),
		protocol.CmdMarkHeard:          ref("HeardContent"),
		protocol.CmdSurfaceAction:      ref("SurfaceActionContent"),
	}
	defs["Command"].(map[string]any)["x-robotelos-target-by-type"] = map[string]any{
		protocol.CmdUpdateParticipant: ref("UpdateParticipantTarget"),
		protocol.CmdAnswerObligation:  ref("AnswerObligationTarget"),
		protocol.CmdMarkHeard:         ref("MarkHeardTarget"),
		protocol.CmdMarkRead:          ref("MarkReadTarget"),
		protocol.CmdSurfaceAction:     ref("SurfaceActionTarget"),
	}

	rewriteRefs(defs)

	doc := map[string]any{
		"$schema":     "https://json-schema.org/draft/2020-12/schema",
		"$id":         ID,
		"title":       "Robotelos Conversation Protocol, version 1",
		"description": "Wire types of RoboCoP version 1, generated from the Go types in protocol/. Do not edit: run `go run ./protocol/cmd/protocol-schema`.",
		"oneOf": []any{
			ref("Request"),
			ref("Response"),
			ref("Push"),
		},
		"$defs": defs,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("schema: encode: %w", err)
	}
	return buf.Bytes(), nil
}

func ref(name string) map[string]any {
	return map[string]any{"$ref": "#/$defs/" + name}
}

// rewriteRefs points every "$ref" at $defs, which is where the document keeps
// its definitions, instead of the "definitions" the library uses.
func rewriteRefs(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if s, ok := val.(string); ok && k == "$ref" {
				x[k] = strings.Replace(s, "#/definitions/", "#/$defs/", 1)
				continue
			}
			rewriteRefs(val)
		}
	case []any:
		for _, val := range x {
			rewriteRefs(val)
		}
	}
}

// addType infers the schema of T and folds it into defs under name.
func addType[T any](defs map[string]any, opts *jsonschema.ForOptions, name string) error {
	s, err := jsonschema.For[T](opts)
	if err != nil {
		return fmt.Errorf("schema: %s: %w", name, err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("schema: %s: %w", name, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("schema: %s: %w", name, err)
	}
	// The library puts nested definitions next to the root; hoist them to $defs.
	if nested, ok := m["definitions"].(map[string]any); ok {
		for k, v := range nested {
			if _, dup := defs[k]; !dup {
				defs[k] = v
			}
		}
		delete(m, "definitions")
	}
	defs[name] = m
	return nil
}

// setEnum gives the property field of the definition name the closed set of values.
func setEnum(defs map[string]any, name, field string, values ...string) error {
	def, _ := defs[name].(map[string]any)
	props, _ := def["properties"].(map[string]any)
	prop, ok := props[field].(map[string]any)
	if !ok {
		return fmt.Errorf("schema: %s has no property %s", name, field)
	}
	enum := make([]any, len(values))
	for i, v := range values {
		enum[i] = v
	}
	prop["enum"] = enum
	return nil
}
