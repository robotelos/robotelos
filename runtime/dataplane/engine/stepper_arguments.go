// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/internal/domain/toolschema"
)

// argumentRefusal checks the arguments of a call before anything is sent, the way release admission does
// (toolschema, owner decision 2026-12-17): the schema of the tool must be usable, and the arguments must be one
// JSON object of bounded size and depth. The engine has no JSON Schema validator: arguments that are an object
// but break the schema are sent, and the MCP server, which owns the schema, judges them. It returns the text the
// model is told when the arguments cannot be sent, and an error when the schema itself cannot be used, a missing
// one included: nothing is sent then. The text names the bound that was broken and never a value.
func argumentRefusal(schemaRaw, arguments json.RawMessage) (string, error) {
	if len(schemaRaw) == 0 {
		return "", errors.New("the tool has no input schema")
	}
	if err := toolschema.Check(schemaRaw); err != nil {
		return "", fmt.Errorf("check the input schema: %w", err)
	}
	if err := toolschema.CheckArguments(arguments); err != nil {
		return err.Error(), nil
	}
	return "", nil
}
