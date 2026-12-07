// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

const (
	// maxArgumentIssues is how many faults the text names; the rest is counted.
	maxArgumentIssues = 5
	// maxIssuePathRunes cuts a path: an unknown field is a key the model chose.
	maxIssuePathRunes = 64
)

// argumentRefusal checks the arguments of a call against the input schema of its tool, before
// anything is sent. It returns the text the model is told when they are not valid, and an error when
// the schema itself cannot be used. An empty schema skips the check: the release does not carry
// schemas yet, while the real adapter requires one. The text holds paths and codes only, never a
// value, and is bounded: at most maxArgumentIssues paths, each cut and quoted.
func argumentRefusal(schemaRaw, arguments json.RawMessage) (string, error) {
	if len(schemaRaw) == 0 {
		return "", nil
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaRaw, &schema); err != nil {
		return "", fmt.Errorf("decode the input schema: %w", err)
	}
	if schema == nil {
		return "", errors.New("the input schema is not an object")
	}
	if err := inputschema.Check(schema); err != nil {
		return "", fmt.Errorf("the input schema is outside the profile: %w", err)
	}
	issues := inputschema.Validate(schema, arguments)
	if len(issues) == 0 {
		return "", nil
	}
	var named []string
	for i, is := range issues {
		if i == maxArgumentIssues {
			break
		}
		path := is.Path
		if r := []rune(path); len(r) > maxIssuePathRunes {
			path = string(r[:maxIssuePathRunes])
		}
		named = append(named, strconv.Quote(path)+" "+is.Code)
	}
	text := "the arguments are not valid: " + strings.Join(named, ", ")
	if more := len(issues) - len(named); more > 0 {
		text += fmt.Sprintf(", and %d more", more)
	}
	return text, nil
}
