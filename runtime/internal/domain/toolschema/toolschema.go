// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package toolschema decides whether the input schema of a ReAct tool may be published and offered to a model, and
// whether a model's arguments may be sent. It does not validate arguments against the schema: like Google ADK, the
// engine leaves that to the MCP server, which owns its schema (owner decision 2026-12-17, PRD invariant 5 narrowed).
//
// A schema is accepted when it is a JSON object of at most MaxBytes, nested at most MaxDepth levels, whose root has
// "type": "object", and whose references are local and free of cycles. Unknown keywords and formats are accepted.
// The control plane runs Check when a release is published; the data plane takes it over in a later slice (#470), so
// both can then judge alike.
// Errors name paths and keywords, never a value.
package toolschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const (
	// MaxBytes bounds the serialized schema.
	MaxBytes = 32 * 1024
	// MaxArgumentBytes bounds the serialized arguments of one call.
	MaxArgumentBytes = 64 * 1024
	// MaxDepth bounds the nesting of objects and arrays, in a schema and in arguments.
	MaxDepth = 64
)

var (
	// ErrUnusable matches every error of Check.
	ErrUnusable = errors.New("the input schema cannot be used")
	// ErrInvalidArguments matches every error of CheckArguments.
	ErrInvalidArguments = errors.New("the arguments are not valid")
)

// nameMaps are the keywords whose value maps names to schemas: a key under them is a name, never a keyword.
var nameMaps = map[string]bool{
	"properties": true, "patternProperties": true, "$defs": true, "definitions": true,
	"dependentSchemas": true, "dependencies": true,
}

// annotations hold data, not schemas: a $ref inside one is not followed unless a $ref targets it. Every "x-..." too.
var annotations = map[string]bool{
	"example": true, "examples": true, "default": true, "const": true, "enum": true,
	"xml": true, "discriminator": true, "externalDocs": true,
}

// Check reports whether raw may be published and offered as the input schema of a react tool. Every error matches
// ErrUnusable.
func Check(raw []byte) error {
	if len(raw) > MaxBytes {
		return unusable("it is %d bytes, more than %d bytes", len(raw), MaxBytes)
	}
	doc, err := decode(raw)
	switch {
	case errors.Is(err, errDepth):
		return unusable("it is nested deeper than %d levels", MaxDepth)
	case err != nil:
		return unusable("it is not JSON")
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return unusable("it is not a JSON object")
	}
	if t, _ := root["type"].(string); t != "object" {
		return unusable(`its root "type" is not "object"`)
	}
	w := walker{doc: doc, colour: map[uintptr]colour{}}
	return w.schema(nil, doc)
}

// CheckArguments reports whether raw may be sent as the arguments of a tool call: a JSON object of at most
// MaxArgumentBytes, nested at most MaxDepth levels. Empty arguments and null count as the empty object. Every error
// matches ErrInvalidArguments and holds no value.
func CheckArguments(raw []byte) error {
	if len(raw) > MaxArgumentBytes {
		return fmt.Errorf("%w: they are larger than %d bytes", ErrInvalidArguments, MaxArgumentBytes)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("%w: they are not a JSON object", ErrInvalidArguments)
	}
	_, err := decode(trimmed)
	switch {
	case errors.Is(err, errDepth):
		return fmt.Errorf("%w: they are nested deeper than %d levels", ErrInvalidArguments, MaxDepth)
	case err != nil:
		return fmt.Errorf("%w: they are not a JSON object", ErrInvalidArguments)
	}
	return nil
}

func unusable(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnusable, fmt.Sprintf(format, args...))
}

var errDepth = errors.New("nested too deeply")

// decode reads exactly one JSON value, numbers as json.Number. It measures the nesting first, so nothing deeper than
// MaxDepth is built. The error never quotes the input.
func decode(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("not JSON")
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
			if depth > MaxDepth {
				return nil, errDepth
			}
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, errors.New("not JSON")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("more than one value")
	}
	return v, nil
}

type colour uint8

const (
	white colour = iota
	grey         // on the current path: reaching it again is a cycle
	black        // done
)

// walker is one depth-first search over the schema. Only objects are coloured, keyed by their identity: an object is
// visited once, whether it is reached by structure or by a $ref, so the search is linear. An array is reached only
// through its parent and a plain value has nothing to visit. A position is a chain of tokens, written out as a JSON
// pointer only for an error, so a long name above many nodes is never copied per node.
type walker struct {
	doc    any
	colour map[uintptr]colour
}

// path is a position in the document: the tokens from the root, unescaped. nil is the root.
type path struct {
	up    *path
	token string
}

func (p *path) child(token string) *path { return &path{up: p, token: token} }

// String writes the position as a URI fragment JSON pointer, "#" for the root.
func (p *path) String() string {
	var tokens []string
	for q := p; q != nil; q = q.up {
		tokens = append(tokens, q.token)
	}
	var b strings.Builder
	b.WriteString("#")
	for _, token := range slices.Backward(tokens) {
		b.WriteString("/" + escape(token))
	}
	return b.String()
}

// schema visits the schema (or list of schemas) v at p.
func (w *walker) schema(p *path, v any) error {
	switch n := v.(type) {
	case map[string]any:
		id := reflect.ValueOf(n).Pointer() // the document holds every object, so the address stays unique
		switch w.colour[id] {
		case grey:
			return unusable("it has a reference cycle through %q", p)
		case black:
			return nil
		}
		w.colour[id] = grey
		for k, val := range n {
			if err := w.keyword(p, k, val); err != nil {
				return err
			}
		}
		w.colour[id] = black
	case []any:
		for i, el := range n {
			switch el.(type) {
			case map[string]any, []any:
				if err := w.schema(p.child(strconv.Itoa(i)), el); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (w *walker) keyword(p *path, k string, val any) error {
	switch {
	case k == "$ref":
		ref, ok := val.(string)
		if !ok {
			return unusable(`the "$ref" at %q is not a string`, p)
		}
		target, node, err := w.resolve(ref)
		if err != nil {
			return unusable(`the "$ref" at %q %s`, p, err)
		}
		return w.schema(target, node)
	case k == "$id" && p != nil:
		return unusable(`the "$id" at %q is not at the root`, p)
	case k == "$dynamicRef" || k == "$recursiveRef": // their target depends on the evaluation path
		return unusable("the %q at %q is not supported", k, p)
	case nameMaps[k]:
		if m, ok := val.(map[string]any); ok {
			at := p.child(k)
			for name, s := range m {
				if err := w.schema(at.child(name), s); err != nil {
					return err
				}
			}
		}
		return nil
	case annotations[k] || strings.HasPrefix(k, "x-"):
		return nil
	default:
		switch val.(type) {
		case map[string]any, []any:
			return w.schema(p.child(k), val)
		}
		return nil
	}
}

// resolve finds the target of a local JSON-pointer reference: "#" or "#/...", percent-decoded, then "~1" and "~0"
// unescaped per token. The target must be an object or a boolean. It returns the position of the target.
// The error holds no part of the reference.
func (w *walker) resolve(ref string) (*path, any, error) {
	if !strings.HasPrefix(ref, "#") {
		return nil, nil, errors.New("does not point into this schema")
	}
	frag, err := url.PathUnescape(ref[1:])
	if err != nil {
		return nil, nil, errors.New("is not a valid JSON pointer")
	}
	if frag != "" && frag[0] != '/' {
		return nil, nil, errors.New("names an anchor, which is not supported")
	}
	node := w.doc
	var at *path
	if frag != "" {
		for raw := range strings.SplitSeq(frag[1:], "/") {
			token, ok := unescape(raw)
			if !ok {
				return nil, nil, errors.New("is not a valid JSON pointer")
			}
			switch n := node.(type) {
			case map[string]any:
				node, ok = n[token]
			case []any:
				var i int
				i, ok = index(token)
				if ok = ok && i < len(n); ok {
					node = n[i]
				}
			default:
				ok = false
			}
			if !ok {
				return nil, nil, errors.New("points at nothing in this schema")
			}
			at = at.child(token)
		}
	}
	switch node.(type) {
	case map[string]any, bool:
		return at, node, nil
	}
	return nil, nil, errors.New("points at a value that is not a schema")
}

func escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

// unescape reverses escape; a "~" not followed by "0" or "1" is invalid.
func unescape(token string) (string, bool) {
	for i := range len(token) {
		if token[i] == '~' && (i+1 == len(token) || (token[i+1] != '0' && token[i+1] != '1')) {
			return "", false
		}
	}
	return strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~"), true
}

// index reads an array index: decimal digits without a leading zero.
func index(token string) (int, bool) {
	if token == "" || (len(token) > 1 && token[0] == '0') {
		return 0, false
	}
	for _, c := range token {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	i, err := strconv.Atoi(token)
	return i, err == nil
}
