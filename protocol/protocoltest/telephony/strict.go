// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

const maxDepth = 8

// readStrict decodes exactly one JSON value into target. It refuses input over
// the limit, unknown fields, trailing data and everything checkTokens refuses.
func readStrict(r io.Reader, limit int, target any) error {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if len(data) > limit {
		return fmt.Errorf("input exceeds %d bytes", limit)
	}
	if err := checkTokens(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after the JSON object")
	}
	return nil
}

// checkTokens refuses what the decoder would accept silently: an object with the
// same key twice, where the last one wins and case is ignored, and null or an
// empty string, which look like a missing field after decoding.
func checkTokens(data []byte) error {
	type container struct {
		object  bool
		inValue bool // the key is read and its value comes next
		keys    []string
	}
	var open []*container
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("decode JSON: %w", err)
		}
		if token == json.Delim('}') || token == json.Delim(']') {
			open = open[:len(open)-1]
		} else {
			if len(open) > 0 {
				parent := open[len(open)-1]
				if key, ok := token.(string); ok && parent.object && !parent.inValue {
					if slices.ContainsFunc(parent.keys, func(other string) bool { return strings.EqualFold(other, key) }) {
						return fmt.Errorf("duplicate key %q", key)
					}
					parent.keys = append(parent.keys, key)
					parent.inValue = true
					continue
				}
				parent.inValue = false
			}
			switch token {
			case nil, "":
				return errors.New("null and empty strings are not allowed")
			case json.Delim('{'), json.Delim('['):
				if len(open) == maxDepth {
					return fmt.Errorf("JSON is nested deeper than %d levels", maxDepth)
				}
				open = append(open, &container{object: token == json.Delim('{')})
			}
		}
		if len(open) == 0 {
			return nil
		}
	}
}
