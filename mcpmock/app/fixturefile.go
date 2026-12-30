// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	mock "github.com/robotelos/robotelos/mcpmock"
)

// maxFixtureFileBytes bounds the fixture file.
const maxFixtureFileBytes = 1 << 20

// builtInTools are the tools every mock serves; a declared tool may not take their names.
var builtInTools = map[string]bool{"echo": true, "add": true, "list-personas": true, "fail": true, "slow": true, "big": true}

// fixtureFile is the format of the fixture file, in JSON or YAML (docs/architecture/mcp-mock-server.md).
type fixtureFile struct {
	Tools    []fileTool    `json:"tools"    yaml:"tools"`
	Fixtures []fileFixture `json:"fixtures" yaml:"fixtures"`
	Events   []fileEvent   `json:"events"   yaml:"events"`
}

type fileTool struct {
	Name        string `json:"name"         yaml:"name"`
	Description string `json:"description"  yaml:"description"`
	InputSchema any    `json:"input_schema" yaml:"input_schema"`
}

type fileFixture struct {
	Tool       string `json:"tool"  yaml:"tool"`
	Input      any    `json:"input" yaml:"input"`
	fileAnswer `yaml:",inline"`
}

// fileAnswer is what a call is answered with: by a fixture, or by the tool an event flips.
type fileAnswer struct {
	Behavior          string `json:"behavior"           yaml:"behavior"`
	Text              string `json:"text"               yaml:"text"`
	StructuredContent any    `json:"structured_content" yaml:"structured_content"`
	IsError           bool   `json:"is_error"           yaml:"is_error"`
	Delay             string `json:"delay"              yaml:"delay"`
}

// fileEvent changes the answers of the tool flips to to, after after_calls applied calls of tool.
type fileEvent struct {
	Name       string     `json:"name"        yaml:"name"`
	Tool       string     `json:"tool"        yaml:"tool"`
	Input      any        `json:"input"       yaml:"input"`
	AfterCalls int        `json:"after_calls" yaml:"after_calls"`
	Flips      string     `json:"flips"       yaml:"flips"`
	To         fileAnswer `json:"to"          yaml:"to"`
}

// loadFixtureFile reads and checks the fixture file: .json, .yaml or .yml, at most 1 MiB, no unknown field, one
// document. Every error names the file and, where there is one, the field.
func loadFixtureFile(path string) (mock.Fixtures, []mock.ToolSpec, error) {
	table, tools, err := readFixtureFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("fixture file %q: %w", path, err)
	}
	return table, tools, nil
}

func readFixtureFile(path string) (mock.Fixtures, []mock.ToolSpec, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".json" && ext != ".yaml" && ext != ".yml" {
		return nil, nil, errors.New("the file name must end in .json, .yaml or .yml")
	}
	f, err := os.Open(path) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, nil, fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxFixtureFileBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read: %w", err)
	}
	if len(raw) > maxFixtureFileBytes {
		return nil, nil, errors.New("the file is larger than 1 MiB")
	}
	var spec fixtureFile
	if ext == ".json" {
		err = decodeJSON(raw, &spec)
	} else {
		err = decodeYAML(raw, &spec)
	}
	if err != nil {
		return nil, nil, err
	}
	return spec.build()
}

func decodeJSON(raw []byte, spec *fixtureFile) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(spec); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the file declares no tools")
		}
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("invalid JSON: data after the first JSON value")
	}
	return nil
}

func decodeYAML(raw []byte, spec *fixtureFile) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(spec); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the file declares no tools")
		}
		return fmt.Errorf("invalid YAML: %w", err)
	}
	var more any
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return errors.New("invalid YAML: the file must hold one YAML document")
	}
	return nil
}

// build checks the declarations and turns them into the table and the tool declarations of the mock.
func (s fixtureFile) build() (mock.Fixtures, []mock.ToolSpec, error) {
	if len(s.Tools) == 0 {
		return nil, nil, errors.New("the file declares no tools")
	}
	tools := make([]mock.ToolSpec, 0, len(s.Tools))
	declared := map[string]bool{}
	for i, t := range s.Tools {
		field := fmt.Sprintf("tools[%d]", i)
		switch {
		case t.Name == "":
			return nil, nil, fmt.Errorf("%s.name: empty", field)
		case builtInTools[t.Name]:
			return nil, nil, fmt.Errorf("%s.name: %q is a built-in tool", field, t.Name)
		case declared[t.Name]:
			return nil, nil, fmt.Errorf("%s.name: %q is declared twice", field, t.Name)
		case !validName(t.Name):
			return nil, nil, fmt.Errorf("%s.name: %q must be 1 to 128 letters, digits, '_', '-' or '.'", field, t.Name)
		}
		declared[t.Name] = true
		spec := mock.ToolSpec{Name: t.Name, Description: t.Description}
		if t.InputSchema != nil {
			schema, err := json.Marshal(t.InputSchema)
			if err != nil {
				return nil, nil, fmt.Errorf("%s.input_schema: not a JSON value: %w", field, err)
			}
			if m, ok := t.InputSchema.(map[string]any); !ok || m["type"] != "object" {
				return nil, nil, fmt.Errorf(`%s.input_schema: must be an object with "type": "object"`, field)
			}
			spec.InputSchema = schema
		}
		tools = append(tools, spec)
	}
	table := mock.NewMemoryFixtures()
	seen := map[string]bool{}
	for i, fx := range s.Fixtures {
		fixture, input, err := fx.fixture(declared)
		if err != nil {
			return nil, nil, fmt.Errorf("fixtures[%d].%w", i, err)
		}
		canonical, err := mock.CanonicalInput(input)
		if err != nil {
			return nil, nil, fmt.Errorf("fixtures[%d].input: %w", i, err)
		}
		key := fx.Tool + "\x00" + string(canonical)
		if seen[key] {
			return nil, nil, fmt.Errorf("fixtures[%d]: a fixture of tool %q with the same input comes earlier", i, fx.Tool)
		}
		seen[key] = true
		if err := table.Add(fx.Tool, input, fixture); err != nil {
			return nil, nil, fmt.Errorf("fixtures[%d].input: %w", i, err)
		}
	}
	if len(s.Events) == 0 {
		return table, tools, nil
	}
	events := make([]mock.Event, 0, len(s.Events))
	for i, ev := range s.Events {
		event, err := ev.event(declared)
		if err != nil {
			return nil, nil, fmt.Errorf("events[%d].%w", i, err)
		}
		events = append(events, event)
	}
	withEvents, err := mock.NewEventFixtures(table, events)
	if err != nil {
		return nil, nil, fmt.Errorf("events: %w", err)
	}
	return withEvents, tools, nil
}

// event checks one event. Its errors start with the name of the field, like those of fixture. What the events mean together is
// checked by mock.NewEventFixtures.
func (e fileEvent) event(declared map[string]bool) (mock.Event, error) {
	switch {
	case e.Name == "":
		return mock.Event{}, errors.New("name: empty")
	case !declared[e.Tool]:
		return mock.Event{}, fmt.Errorf("tool: %q is not a tool declared in this file", e.Tool)
	case !declared[e.Flips]:
		return mock.Event{}, fmt.Errorf("flips: %q is not a tool declared in this file", e.Flips)
	case e.AfterCalls < 1:
		// Zero would wait for EventFixtures.Advance, which nobody can call on a served file.
		return mock.Event{}, fmt.Errorf("after_calls: must be 1 or more, not %d", e.AfterCalls)
	}
	input, err := inputObject(e.Input)
	if err != nil {
		return mock.Event{}, err
	}
	to, err := e.To.answer()
	if err != nil {
		return mock.Event{}, fmt.Errorf("to.%w", err)
	}
	if to.Behavior == mock.LostAnswer {
		return mock.Event{}, errors.New("to.behavior: must be result or refusal, not \"lost_answer\"")
	}
	return mock.Event{Name: e.Name, Tool: e.Tool, Input: input, AfterCalls: e.AfterCalls, Flips: e.Flips, To: to}, nil
}

// fixture checks one fixture. Its errors start with the name of the field, so the caller can prefix the index.
func (f fileFixture) fixture(declared map[string]bool) (mock.Fixture, json.RawMessage, error) {
	if !declared[f.Tool] {
		return mock.Fixture{}, nil, fmt.Errorf("tool: %q is not a tool declared in this file", f.Tool)
	}
	answer, err := f.answer()
	if err != nil {
		return mock.Fixture{}, nil, err
	}
	input, err := inputObject(f.Input)
	if err != nil {
		return mock.Fixture{}, nil, err
	}
	return answer, input, nil
}

// answer checks what a call is answered with. Its errors start with the name of the field.
func (a fileAnswer) answer() (mock.Fixture, error) {
	behavior := mock.Behavior(a.Behavior)
	switch behavior {
	case mock.Result, mock.Refusal, mock.LostAnswer:
	default:
		return mock.Fixture{}, fmt.Errorf("behavior: must be result, refusal or lost_answer, not %q", a.Behavior)
	}
	out := mock.Fixture{Behavior: behavior, Text: a.Text, IsError: a.IsError}
	if a.Delay != "" {
		d, err := time.ParseDuration(a.Delay)
		if err != nil {
			return mock.Fixture{}, fmt.Errorf("delay: %q is not a duration such as 250ms or 2s", a.Delay)
		}
		if d < 0 || d > mock.MaxDelay {
			return mock.Fixture{}, fmt.Errorf("delay: %v is outside 0 to %v", d, mock.MaxDelay)
		}
		out.Delay = d
	}
	if a.StructuredContent != nil {
		if behavior == mock.Refusal {
			return mock.Fixture{}, errors.New("structured_content: a refusal answers with text only")
		}
		raw, err := object(a.StructuredContent)
		if err != nil {
			return mock.Fixture{}, fmt.Errorf("structured_content: %w", err)
		}
		out.StructuredContent = raw
	}
	return out, nil
}

// inputObject is the arguments of a call as JSON, or nil when the file names none.
func inputObject(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := object(v)
	if err != nil {
		return nil, fmt.Errorf("input: %w", err)
	}
	return raw, nil
}

func object(v any) (json.RawMessage, error) {
	if _, ok := v.(map[string]any); !ok {
		return nil, errors.New("must be an object")
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("not a JSON value: %w", err)
	}
	return raw, nil
}

// validName follows the tool name rules of the MCP SDK, which the mock enforces too.
func validName(name string) bool {
	if len(name) > 128 {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}
