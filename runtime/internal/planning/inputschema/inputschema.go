// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package inputschema is the small subset of JSON Schema in which a capability describes
// its input, and the validator for exactly that subset.
//
// The subset is the part that three consumers share: the model's answer schema (a grammar
// that the decoder of a local model enforces, which handles little more than this), the
// validator that checks a step's input and reports every fault with its path for a repair
// prompt, and the prompt that tells the model what each field means. A schema outside the
// subset is refused when the capability is registered, not found by a model at run time.
//
// The profile: an object with named properties; each property is a string, number, integer
// or boolean, or an array of such with a bound. Allowed limits: enum, minimum, maximum,
// minLength, maxLength, and the formats date, date-time (RFC 3339, with a zone),
// local-date-time (no zone: the model writes the local time and the system adds the zone) and
// local-time (HH:MM on the 24-hour clock, with no date and no zone).
// Not allowed: references, anyOf, oneOf, allOf, not, if, pattern properties, nested objects,
// nested arrays and open additional properties.
package inputschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Issue codes. They name what is wrong, not how the runtime works inside.
const (
	Type         = "TYPE"
	Required     = "REQUIRED"
	UnknownField = "UNKNOWN_FIELD"
	Enum         = "ENUM"
	Range        = "RANGE"
	Length       = "LENGTH"
	Format       = "FORMAT"
)

// Issue is one fault of a value. Path is a JSON pointer ("" is the whole value).
type Issue struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

var (
	propertyKeywords = map[string]bool{
		"type": true, "description": true, "enum": true, "minimum": true, "maximum": true,
		"minLength": true, "maxLength": true, "format": true, "items": true, "minItems": true, "maxItems": true,
	}
	rootKeywords = map[string]bool{
		"type": true, "description": true, "properties": true, "required": true, "additionalProperties": true,
	}
	primitives = map[string]bool{"string": true, "number": true, "integer": true, "boolean": true}
	formats    = map[string]bool{"date": true, "date-time": true, "local-date-time": true, "local-time": true}
)

// Check says whether a schema is inside the profile. The error names the keyword or the
// property that is not, so that the author of a capability can fix it.
func Check(schema map[string]any) error {
	for k := range schema {
		if !rootKeywords[k] {
			return fmt.Errorf("inputschema: the keyword %q is outside the profile", k)
		}
	}
	if schema["type"] != "object" {
		return errors.New("inputschema: the schema must describe an object")
	}
	if ap, ok := schema["additionalProperties"]; ok && ap != any(false) {
		return errors.New("inputschema: additionalProperties must be false")
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return errors.New("inputschema: the schema needs a properties object (it may be empty)")
	}
	names := sortedKeys(props)
	for _, name := range names {
		p, ok := props[name].(map[string]any)
		if !ok {
			return fmt.Errorf("inputschema: property %q is not a schema", name)
		}
		if err := checkProperty(name, p, true); err != nil {
			return err
		}
	}
	if req, ok := schema["required"]; ok {
		list, ok := req.([]any)
		if !ok {
			return errors.New("inputschema: required must be a list")
		}
		for _, r := range list {
			if s, _ := r.(string); props[s] == nil {
				return fmt.Errorf("inputschema: required names %v, which is not a property", r)
			}
		}
	}
	return nil
}

func checkProperty(name string, p map[string]any, allowArray bool) error {
	for k := range p {
		if !propertyKeywords[k] {
			return fmt.Errorf("inputschema: property %q uses %q, which is outside the profile", name, k)
		}
	}
	typ, _ := p["type"].(string)
	switch {
	case primitives[typ]:
	case typ == "array" && allowArray:
		items, ok := p["items"].(map[string]any)
		if !ok {
			return fmt.Errorf("inputschema: array %q needs items", name)
		}
		if _, ok := p["maxItems"]; !ok {
			return fmt.Errorf("inputschema: array %q needs maxItems: an unbounded list has no limit for the decoder", name)
		}
		if err := checkProperty(name+"[]", items, false); err != nil {
			return err
		}
	default:
		return fmt.Errorf("inputschema: property %q has the type %q, outside the profile", name, typ)
	}
	if f, ok := p["format"]; ok {
		if s, _ := f.(string); !formats[s] || typ != "string" {
			return fmt.Errorf("inputschema: property %q has the format %v, outside the profile", name, f)
		}
	}
	for _, k := range []string{"minimum", "maximum"} {
		if _, ok := p[k]; ok && typ != "number" && typ != "integer" {
			return fmt.Errorf("inputschema: property %q: %s applies to numbers only", name, k)
		}
	}
	for _, k := range []string{"minLength", "maxLength"} {
		if _, ok := p[k]; ok && typ != "string" {
			return fmt.Errorf("inputschema: property %q: %s applies to strings only", name, k)
		}
	}
	if e, ok := p["enum"]; ok {
		list, ok := e.([]any)
		if !ok || len(list) == 0 {
			return fmt.Errorf("inputschema: property %q: enum must be a non-empty list", name)
		}
		for _, v := range list {
			if !typeMatches(typ, v) {
				return fmt.Errorf("inputschema: property %q: enum value %v is not of type %s", name, v, typ)
			}
		}
	}
	return nil
}

// typeMatches reports whether a decoded JSON value (numbers as float64 or json.Number) has the type.
func typeMatches(typ string, v any) bool {
	switch typ {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := number(v)
		return ok
	case "integer":
		f, ok := number(v)
		return ok && f == math.Trunc(f)
	}
	return false
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// Validate checks a value against a schema inside the profile and returns every issue,
// sorted by path, so that a repair prompt can show them all at once. An empty list means the
// value is valid.
func Validate(schema map[string]any, value json.RawMessage) []Issue {
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return []Issue{{Path: "", Code: Type}}
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return []Issue{{Path: "", Code: Type}}
	}
	var out []Issue
	add := func(path, code string) { out = append(out, Issue{Path: path, Code: code}) }
	props, _ := schema["properties"].(map[string]any)
	if req, ok := schema["required"].([]any); ok {
		for _, r := range req {
			name, _ := r.(string)
			if _, present := obj[name]; !present {
				add("/"+name, Required)
			}
		}
	}
	for name, val := range obj {
		p, ok := props[name].(map[string]any)
		if !ok {
			add("/"+name, UnknownField)
			continue
		}
		checkValue("/"+name, p, val, add)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Code < out[j].Code
	})
	return out
}

func checkValue(path string, p map[string]any, v any, add func(path, code string)) {
	typ, _ := p["type"].(string)
	if typ == "array" {
		list, ok := v.([]any)
		if !ok {
			add(path, Type)
			return
		}
		if mx, ok := number(p["maxItems"]); ok && float64(len(list)) > mx {
			add(path, Length)
		}
		if mn, ok := number(p["minItems"]); ok && float64(len(list)) < mn {
			add(path, Length)
		}
		items, _ := p["items"].(map[string]any)
		for i, it := range list {
			checkValue(path+"/"+strconv.Itoa(i), items, it, add)
		}
		return
	}
	if !typeMatches(typ, v) {
		add(path, Type)
		return
	}
	if e, ok := p["enum"].([]any); ok && !inEnum(e, v) {
		add(path, Enum)
	}
	switch typ {
	case "number", "integer":
		f, _ := number(v)
		if mn, ok := number(p["minimum"]); ok && f < mn {
			add(path, Range)
		}
		if mx, ok := number(p["maximum"]); ok && f > mx {
			add(path, Range)
		}
	case "string":
		s, _ := v.(string)
		n := utf8.RuneCountInString(s)
		if mn, ok := number(p["minLength"]); ok && float64(n) < mn {
			add(path, Length)
		}
		if mx, ok := number(p["maxLength"]); ok && float64(n) > mx {
			add(path, Length)
		}
		if f, ok := p["format"].(string); ok && !validFormat(f, s) {
			add(path, Format)
		}
	}
}

func inEnum(list []any, v any) bool {
	for _, e := range list {
		if fe, ok := number(e); ok {
			if fv, ok := number(v); ok && fe == fv {
				return true
			}
			continue
		}
		if e == v {
			return true
		}
	}
	return false
}

func validFormat(format, s string) bool {
	var err error
	switch format {
	case "date":
		_, err = time.Parse(time.DateOnly, s)
	case "date-time":
		_, err = time.Parse(time.RFC3339, s)
	case "local-date-time":
		_, err = time.Parse("2006-01-02T15:04:05", s)
	case "local-time":
		if len(s) != 5 {
			return false // 7:30 is not HH:MM
		}
		_, err = time.Parse("15:04", s)
	}
	return err == nil
}

// Example builds the smallest value that satisfies a schema inside the profile: every
// required field with a fixed valid value. It is for tests and for documentation of a
// capability, not for production decisions.
func Example(schema map[string]any) json.RawMessage {
	props, _ := schema["properties"].(map[string]any)
	out := map[string]any{}
	if req, ok := schema["required"].([]any); ok {
		for _, r := range req {
			name, _ := r.(string)
			if p, ok := props[name].(map[string]any); ok {
				out[name] = exampleValue(p)
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

func exampleValue(p map[string]any) any {
	if e, ok := p["enum"].([]any); ok && len(e) > 0 {
		return e[0]
	}
	switch p["type"] {
	case "string":
		switch p["format"] {
		case "date":
			return "2026-01-02"
		case "date-time":
			return "2026-01-02T03:04:05Z"
		case "local-date-time":
			return "2026-01-02T03:04:05"
		case "local-time":
			return "03:04"
		}
		s := "x"
		if mn, ok := number(p["minLength"]); ok && mn > 1 {
			s = strings.Repeat("x", int(mn))
		}
		return s
	case "integer", "number":
		if mn, ok := number(p["minimum"]); ok {
			return mn
		}
		return 0
	case "boolean":
		return false
	case "array":
		return []any{}
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Describe states each field of a schema in one short line, sorted by name, for a prompt.
// The decoder enforces the structure; the line only has to say what the field means.
func Describe(schema map[string]any) []string {
	props, _ := schema["properties"].(map[string]any)
	req := map[string]bool{}
	if list, ok := schema["required"].([]any); ok {
		for _, r := range list {
			if s, ok := r.(string); ok {
				req[s] = true
			}
		}
	}
	var out []string
	for _, name := range sortedKeys(props) {
		p, _ := props[name].(map[string]any)
		line := name + ": " + describeProperty(p)
		if req[name] {
			line += ", required"
		}
		out = append(out, line)
	}
	return out
}

func describeProperty(p map[string]any) string {
	if e, ok := p["enum"].([]any); ok {
		vals := make([]string, len(e))
		for i, v := range e {
			vals[i] = fmt.Sprint(v)
		}
		return "one of " + strings.Join(vals, ", ")
	}
	switch p["type"] {
	case "string":
		switch p["format"] {
		case "date":
			return "date (YYYY-MM-DD)"
		case "date-time":
			return "date and time with a time zone (RFC 3339)"
		case "local-date-time":
			return "local date and time (YYYY-MM-DDTHH:MM:SS, no time zone)"
		}
		return "text" + lengthRange(p, "characters")
	case "integer":
		return "integer" + numberRange(p)
	case "number":
		return "number" + numberRange(p)
	case "boolean":
		return "true or false"
	case "array":
		items, _ := p["items"].(map[string]any)
		inner := describeProperty(items)
		if mx, ok := number(items["maxLength"]); ok && items["type"] == "string" && items["format"] == nil && items["enum"] == nil {
			inner = fmt.Sprintf("texts of at most %d characters", int(mx))
		}
		mx, _ := number(p["maxItems"])
		return fmt.Sprintf("list of at most %d %s", int(mx), inner)
	}
	return ""
}

func lengthRange(p map[string]any, unit string) string {
	mn, hasMin := number(p["minLength"])
	mx, hasMax := number(p["maxLength"])
	switch {
	case hasMin && hasMax:
		return fmt.Sprintf(" of %d to %d %s", int(mn), int(mx), unit)
	case hasMax:
		return fmt.Sprintf(" of at most %d %s", int(mx), unit)
	case hasMin:
		return fmt.Sprintf(" of at least %d %s", int(mn), unit)
	}
	return ""
}

func numberRange(p map[string]any) string {
	mn, hasMin := number(p["minimum"])
	mx, hasMax := number(p["maximum"])
	switch {
	case hasMin && hasMax:
		return fmt.Sprintf(" from %s to %s", trim(mn), trim(mx))
	case hasMax:
		return ", at most " + trim(mx)
	case hasMin:
		return ", at least " + trim(mn)
	}
	return ""
}

func trim(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
