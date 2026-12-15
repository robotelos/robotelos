// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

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

	mock "github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// maxFixtureFileBytes bounds the fixture file.
const maxFixtureFileBytes = 1 << 20

// builtInTools are the tools every mock serves; a declared tool may not take their names.
var builtInTools = map[string]bool{"echo": true, "add": true, "list-personas": true, "fail": true, "slow": true, "big": true}

// fixtureFile is the format of the fixture file, in JSON or YAML (docs/architecture/mcp-mock-server.md).
type fixtureFile struct {
	Tools    []fileTool    `json:"tools"    yaml:"tools"`
	Fixtures []fileFixture `json:"fixtures" yaml:"fixtures"`
}

type fileTool struct {
	Name        string `json:"name"         yaml:"name"`
	Description string `json:"description"  yaml:"description"`
	InputSchema any    `json:"input_schema" yaml:"input_schema"`
}

type fileFixture struct {
	Tool     string `json:"tool"     yaml:"tool"`
	Input    any    `json:"input"    yaml:"input"`
	Behavior string `json:"behavior" yaml:"behavior"`
	Text     string `json:"text"     yaml:"text"`
	IsError  bool   `json:"is_error" yaml:"is_error"`
	Delay    string `json:"delay"    yaml:"delay"`
}

// loadFixtureFile reads and checks the fixture file: .json, .yaml or .yml, at most 1 MiB, no unknown field, one
// document. Every error names the file and, where there is one, the field.
func loadFixtureFile(path string) (*mock.MemoryFixtures, []mock.ToolSpec, error) {
	table, tools, err := readFixtureFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("fixture file %q: %w", path, err)
	}
	return table, tools, nil
}

func readFixtureFile(path string) (*mock.MemoryFixtures, []mock.ToolSpec, error) {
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
func (s fixtureFile) build() (*mock.MemoryFixtures, []mock.ToolSpec, error) {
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
	return table, tools, nil
}

// fixture checks one fixture. Its errors start with the name of the field, so the caller can prefix the index.
func (f fileFixture) fixture(declared map[string]bool) (mock.Fixture, json.RawMessage, error) {
	if !declared[f.Tool] {
		return mock.Fixture{}, nil, fmt.Errorf("tool: %q is not a tool declared in this file", f.Tool)
	}
	var behavior mock.Behavior
	switch mock.Behavior(f.Behavior) {
	case mock.Result, mock.Refusal, mock.LostAnswer:
		behavior = mock.Behavior(f.Behavior)
	default:
		return mock.Fixture{}, nil, fmt.Errorf("behavior: must be result, refusal or lost_answer, not %q", f.Behavior)
	}
	var delay time.Duration
	if f.Delay != "" {
		d, err := time.ParseDuration(f.Delay)
		if err != nil {
			return mock.Fixture{}, nil, fmt.Errorf("delay: %q is not a duration such as 250ms or 2s", f.Delay)
		}
		if d < 0 || d > mock.MaxDelay {
			return mock.Fixture{}, nil, fmt.Errorf("delay: %v is outside 0 to %v", d, mock.MaxDelay)
		}
		delay = d
	}
	var input json.RawMessage
	if f.Input != nil {
		if _, ok := f.Input.(map[string]any); !ok {
			return mock.Fixture{}, nil, errors.New("input: must be an object of the tool's arguments")
		}
		raw, err := json.Marshal(f.Input)
		if err != nil {
			return mock.Fixture{}, nil, fmt.Errorf("input: not a JSON value: %w", err)
		}
		input = raw
	}
	return mock.Fixture{Behavior: behavior, Text: f.Text, IsError: f.IsError, Delay: delay}, input, nil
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
