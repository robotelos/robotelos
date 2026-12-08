// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package promptcontract checks a prompt's output contract when the prompt is saved, the way the
// runtime will hold answers to it. It is a port of the check of the earlier version
// (packages/application/src/prompt/output-contract-check.ts) and keeps its rules and messages.
//
// A broken contract used to be found by the first call: every call then failed, and the model took the
// blame. Three things are checked: each keyword holds what JSON Schema says it may and each $ref
// resolves; no node contradicts itself (a bounded list, not a satisfiability solver); and the runtime
// can build the schema. A contradiction inside one alternative only kills that alternative, so it is a
// warning. An advisory (not strict) contract whose parts cannot be built is saved with a warning.
//
// Differences from the prototype, which compiled the schema with a TypeScript converter: "the runtime
// can build it" is answered here by compiling it with github.com/santhosh-tekuri/jsonschema, and a
// "pattern" is read as a Go (RE2) regular expression.
package promptcontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Problem is one thing wrong with a contract: where (a JSON pointer, "" for the root) and what.
type Problem struct {
	Pointer string
	Message string
}

// Result holds what a check found. An error makes every call fail, so the contract is refused. A
// warning is saved anyway, but the author should know.
type Result struct {
	Errors   []Problem
	Warnings []Problem
}

// Previous is the stored version's contract, on an update. A contract unchanged from it is not refused
// for a keyword read as malformed in an advisory contract: the prompt is in use as it is. What makes
// every call fail is refused either way.
type Previous struct {
	Mode   string
	Schema any
	Strict *bool
}

// Input is a contract to check. Schema is decoded JSON (maps, slices, float64, string, bool, nil).
type Input struct {
	Mode       string // text, object, array or enum; empty is text
	Schema     any
	EnumValues []string
	Strict     *bool // nil is strict
	Previous   *Previous
}

func (i Input) mode() string {
	if i.Mode == "" {
		return "text"
	}
	return i.Mode
}

func isStrict(b *bool) bool { return b == nil || *b }

// Describe renders problems as "<pointer>: <reason>", one per line unless a separator is given.
func Describe(problems []Problem, separator string) string {
	if separator == "" {
		separator = "\n"
	}
	parts := make([]string, 0, len(problems))
	for _, p := range problems {
		pointer := p.Pointer
		if pointer == "" {
			pointer = "(root)"
		}
		parts = append(parts, pointer+": "+p.Message)
	}
	return strings.Join(parts, separator)
}

// Check checks a prompt's output contract.
func Check(in Input) Result {
	res := Result{Errors: []Problem{}, Warnings: []Problem{}}
	mode := in.mode()
	if mode == "enum" {
		if len(in.EnumValues) == 0 {
			res.Errors = append(res.Errors, Problem{Message: `output mode "enum" needs at least one enum value`})
		}
		return res
	}
	if mode != "object" && mode != "array" {
		return res
	}
	schema, ok := in.Schema.(map[string]any)
	if !ok {
		res.Errors = append(res.Errors, Problem{Message: fmt.Sprintf(`output mode %q needs a JSON Schema object`, mode)})
		return res
	}
	st := &walkState{root: schema, malformedIsError: !sameContract(in), followed: map[string]bool{}}
	st.walk(schema, "", placeMandatory)
	res.Errors, res.Warnings = st.errors, dropWarningsWhereRefused(st.errors, st.warnings)
	if mode == "array" && !rootMayBeArray(schema) {
		res.Errors = append(res.Errors, Problem{Message: `output mode "array" needs a schema whose root is an array ("type": "array")`})
	}
	// Building is the runtime's own verdict; asked only of a contract that is otherwise sound, so the
	// author sees the precise reason above rather than the compiler's.
	if len(res.Errors) == 0 {
		if reason := buildFailure(schema); reason != "" {
			if isStrict(in.Strict) {
				res.Errors = append(res.Errors, Problem{Message: "the runtime cannot build this contract: " + reason})
			} else {
				res.Warnings = append(res.Warnings, Problem{Message: "parts of this advisory contract cannot be checked and accept any value: " + reason})
			}
		}
	}
	return res
}

type place int

const (
	// placeMandatory: every answer has a value here, so a contradiction that rules out every type the
	// node allows makes every call fail.
	placeMandatory place = iota
	// placeOptional: an answer may leave it out; a contradiction is warned about.
	placeOptional
	// placeAlternative: one branch of anyOf/oneOf, or under not/if/then/else; warned about.
	placeAlternative
)

func below(p place) place {
	if p == placeAlternative {
		return placeAlternative
	}
	return placeOptional
}

type walkState struct {
	root             map[string]any
	errors           []Problem
	warnings         []Problem
	malformedIsError bool
	followed         map[string]bool
}

var (
	typeNames        = []string{"string", "number", "integer", "boolean", "object", "array", "null"}
	countKeywords    = []string{"minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties", "minContains", "maxContains"}
	numberKeywords   = []string{"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf"}
	singleSubschemas = []string{"additionalProperties", "unevaluatedProperties", "propertyNames", "contains", "additionalItems", "unevaluatedItems"}
	mappedSubschemas = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"}
)

func (st *walkState) walk(node any, pointer string, at place) {
	if _, isBool := node.(bool); isBool {
		return
	}
	obj, ok := node.(map[string]any)
	if !ok {
		st.errors = append(st.errors, Problem{Pointer: pointer, Message: "a schema must be an object or a boolean"})
		return
	}
	malformed := malformedKeywords(obj)
	for _, message := range malformed {
		p := Problem{Pointer: pointer, Message: message}
		if st.malformedIsError {
			st.errors = append(st.errors, p)
		} else {
			st.warnings = append(st.warnings, p)
		}
	}
	if len(malformed) == 0 {
		for _, c := range contradictionsOf(obj) {
			if at == placeMandatory && c.rulesOutEveryType {
				st.errors = append(st.errors, Problem{Pointer: pointer, Message: c.message})
				continue
			}
			message := "no value can match here: " + c.message
			switch {
			case at == placeAlternative:
				message = "this alternative can never match: " + c.message
			case !c.rulesOutEveryType:
				message = c.message + ", so only values of another type can match here"
			}
			st.warnings = append(st.warnings, Problem{Pointer: pointer, Message: message})
		}
	}
	if ref, isString := obj["$ref"].(string); isString && strings.HasPrefix(ref, "#") {
		target, targetPointer, found := resolve(st.root, ref)
		switch {
		case !found:
			st.errors = append(st.errors, Problem{Pointer: pointer, Message: fmt.Sprintf(`$ref %q points at nothing in this schema`, ref)})
		case at == placeMandatory && targetPointer != "" && !st.followed[targetPointer]:
			// A required place's definition is required too; reported where it is defined.
			st.followed[targetPointer] = true
			st.walk(target, targetPointer, placeMandatory)
		}
	}
	required := map[string]bool{}
	if list, isList := obj["required"].([]any); isList {
		for _, name := range list {
			if s, isString := name.(string); isString {
				required[s] = true
			}
		}
	}
	for _, key := range mappedSubschemas {
		m, isMap := obj[key].(map[string]any)
		if !isMap {
			continue
		}
		for _, name := range sortedKeys(m) {
			childAt := below(at)
			if key == "properties" && at == placeMandatory && required[name] {
				childAt = placeMandatory
			}
			st.walk(m[name], pointer+"/"+key+"/"+escape(name), childAt)
		}
	}
	for _, key := range singleSubschemas {
		if child, present := obj[key]; present && child != nil {
			st.walk(child, pointer+"/"+key, below(at))
		}
	}
	// A list position below minItems is in every answer; past it, an answer may stop short.
	minItems := 0.0
	if n, isNumber := obj["minItems"].(float64); isNumber {
		minItems = n
	}
	atPosition := func(i int) place {
		if float64(i) < minItems {
			return at
		}
		return below(at)
	}
	switch items := obj["items"].(type) {
	case []any:
		for i, child := range items {
			st.walk(child, fmt.Sprintf("%s/items/%d", pointer, i), atPosition(i))
		}
	case nil:
	default:
		childAt := below(at)
		if minItems >= 1 {
			childAt = at
		}
		st.walk(items, pointer+"/items", childAt)
	}
	if prefix, isList := obj["prefixItems"].([]any); isList {
		for i, child := range prefix {
			st.walk(child, fmt.Sprintf("%s/prefixItems/%d", pointer, i), atPosition(i))
		}
	}
	if all, isList := obj["allOf"].([]any); isList {
		for i, child := range all {
			st.walk(child, fmt.Sprintf("%s/allOf/%d", pointer, i), at)
		}
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		if list, isList := obj[key].([]any); isList {
			for i, child := range list {
				st.walk(child, fmt.Sprintf("%s/%s/%d", pointer, key, i), placeAlternative)
			}
		}
	}
	for _, key := range []string{"not", "if", "then", "else"} {
		if child, present := obj[key]; present && child != nil {
			st.walk(child, pointer+"/"+key, placeAlternative)
		}
	}
}

// dropWarningsWhereRefused leaves out a warning for a node that is refused, and repeated warnings.
func dropWarningsWhereRefused(errors, warnings []Problem) []Problem {
	refused := map[string]bool{}
	for _, e := range errors {
		refused[e.Pointer] = true
	}
	kept := []Problem{}
	for _, w := range warnings {
		if !refused[w.Pointer] && !slices.Contains(kept, w) {
			kept = append(kept, w)
		}
	}
	return kept
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func malformedKeywords(node map[string]any) []string {
	var problems []string
	if raw, present := node["type"]; present {
		types, isList := raw.([]any)
		if !isList {
			types = []any{raw}
		}
		for _, t := range types {
			if s, isString := t.(string); !isString || !slices.Contains(typeNames, s) {
				problems = append(problems, fmt.Sprintf(`"type" %s is not a JSON Schema type (string, number, integer, boolean, object, array, null)`, jsonText(t)))
			}
		}
		seen := map[string]bool{}
		reported := map[string]bool{}
		for _, t := range types {
			if s, isString := t.(string); isString {
				if seen[s] && !reported[s] {
					problems = append(problems, fmt.Sprintf(`"type" lists %s more than once`, jsonText(s)))
					reported[s] = true
				}
				seen[s] = true
			}
		}
	}
	for _, key := range countKeywords {
		if v, present := node[key]; present {
			if n, isNumber := v.(float64); !isNumber || n != math.Trunc(n) || n < 0 {
				problems = append(problems, fmt.Sprintf(`%q must be a whole number of 0 or more, not %s`, key, jsonText(v)))
			}
		}
	}
	for _, key := range numberKeywords {
		v, present := node[key]
		if !present {
			continue
		}
		// Draft-04 wrote the exclusive bounds as booleans beside minimum/maximum: well formed for this
		// check. Whether the runtime can build them is the build step's verdict.
		_, isBool := v.(bool)
		draft04 := (key == "exclusiveMinimum" || key == "exclusiveMaximum") && isBool
		if _, isNumber := v.(float64); !draft04 && !isNumber {
			problems = append(problems, fmt.Sprintf(`%q must be a number, not %s`, key, jsonText(v)))
		}
	}
	if n, isNumber := node["multipleOf"].(float64); isNumber && n <= 0 {
		problems = append(problems, `"multipleOf" must be greater than 0, not `+jsonText(n))
	}
	if v, present := node["required"]; present {
		list, isList := v.([]any)
		allNames := isList
		for _, name := range list {
			if _, isString := name.(string); !isString {
				allNames = false
			}
		}
		if !allNames {
			problems = append(problems, `"required" must be a list of property names`)
		}
	}
	for _, key := range mappedSubschemas {
		if v, present := node[key]; present {
			if _, isMap := v.(map[string]any); !isMap {
				problems = append(problems, fmt.Sprintf(`%q must be an object mapping names to schemas`, key))
			}
		}
	}
	for _, key := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		if v, present := node[key]; present {
			if list, isList := v.([]any); !isList || len(list) == 0 {
				problems = append(problems, fmt.Sprintf(`%q must be a non-empty list of schemas`, key))
			}
		}
	}
	if v, present := node["enum"]; present {
		if _, isList := v.([]any); !isList {
			problems = append(problems, `"enum" must be a list of values`)
		}
	}
	if v, present := node["pattern"]; present {
		if s, isString := v.(string); !isString {
			problems = append(problems, `"pattern" must be a regular expression string`)
		} else if _, err := regexp.Compile(s); err != nil {
			problems = append(problems, fmt.Sprintf(`"pattern" is not a valid regular expression: %s`, err))
		}
	}
	if v, present := node["$ref"]; present {
		if _, isString := v.(string); !isString {
			problems = append(problems, `"$ref" must be a string`)
		}
	}
	return problems
}

type contradiction struct {
	message string
	// rulesOutEveryType is false when the node allows another type the contradiction does not touch.
	rulesOutEveryType bool
}

var allTypes = []string{"string", "number", "boolean", "object", "array", "null"}

// allowedTypes are the types a node allows (integer read as number); every type when it names none.
func allowedTypes(node map[string]any) map[string]bool {
	declared := []any{}
	switch t := node["type"].(type) {
	case []any:
		declared = t
	case nil:
		for _, name := range allTypes {
			declared = append(declared, name)
		}
	default:
		declared = []any{t}
	}
	out := map[string]bool{}
	for _, t := range declared {
		name := fmt.Sprint(t)
		if name == "integer" {
			name = "number"
		}
		out[name] = true
	}
	return out
}

func number(node map[string]any, key string) (float64, bool) {
	n, ok := node[key].(float64)
	return n, ok
}

// contradictionsOf finds what no value of the kind a keyword applies to can satisfy, by the node's own keywords.
func contradictionsOf(node map[string]any) []contradiction {
	var problems []contradiction
	allowed := allowedTypes(node)
	onKind := func(kind, message string) {
		if allowed[kind] {
			problems = append(problems, contradiction{message: message, rulesOutEveryType: len(allowed) == 1})
		}
	}
	bound := func(kind, low, high string, strictly bool) {
		lo, hasLow := number(node, low)
		hi, hasHigh := number(node, high)
		if hasLow && hasHigh && ((strictly && lo >= hi) || (!strictly && lo > hi)) {
			relation := "greater than"
			if strictly {
				relation = "not below"
			}
			onKind(kind, fmt.Sprintf("%s %s is %s %s %s", low, jsonText(lo), relation, high, jsonText(hi)))
		}
	}
	boundsBefore := len(problems)
	bound("number", "minimum", "maximum", false)
	// Draft-04 makes minimum/maximum themselves exclusive with a boolean: equal bounds, one of them
	// exclusive, leave no number (greater ones are reported just above).
	lo, hasLo := number(node, "minimum")
	hi, hasHi := number(node, "maximum")
	if hasLo && hasHi && lo == hi && (isTrue(node["exclusiveMinimum"]) || isTrue(node["exclusiveMaximum"])) {
		onKind("number", fmt.Sprintf("minimum %s is not below maximum %s, and one of them is exclusive", jsonText(lo), jsonText(hi)))
	}
	bound("number", "exclusiveMinimum", "exclusiveMaximum", true)
	bound("number", "exclusiveMinimum", "maximum", true)
	bound("number", "minimum", "exclusiveMaximum", true)
	// An integer-only node needs an integer in range, not just a non-empty range (0.5..0.5 has none).
	// Reported only when the bounds are not contradictory already.
	if len(problems) == boundsBefore && integerOnly(node) {
		if gap := emptyIntegerRange(node); gap != "" {
			onKind("number", gap)
		}
	}
	bound("string", "minLength", "maxLength", false)
	bound("array", "minItems", "maxItems", false)
	bound("object", "minProperties", "maxProperties", false)
	bound("array", "minContains", "maxContains", false)

	if list, isList := node["type"].([]any); isList && len(list) == 0 {
		problems = append(problems, contradiction{message: `"type" lists no type, so nothing can match it`, rulesOutEveryType: true})
	}
	if list, isList := node["enum"].([]any); isList && len(list) == 0 {
		problems = append(problems, contradiction{message: `"enum" lists no value, so nothing can match it`, rulesOutEveryType: true})
	}
	// Properties can also come from composition (allOf, anyOf, a sibling $ref ...), which this does not
	// follow: a closed object beside composition accepts such a name. Only a closed object without
	// composition is read here. patternProperties is no such exemption: a name is covered by a
	// pattern that matches it.
	composed := false
	for _, key := range []string{"allOf", "anyOf", "oneOf", "$ref", "dependentSchemas", "if"} {
		composed = composed || node[key] != nil
	}
	if isFalse(node["additionalProperties"]) && !composed {
		if required, isList := node["required"].([]any); isList {
			properties, _ := node["properties"].(map[string]any)
			patterns := []string{}
			if pp, isMap := node["patternProperties"].(map[string]any); isMap {
				patterns = sortedKeys(pp)
			}
			for _, raw := range required {
				name, isString := raw.(string)
				if !isString {
					continue
				}
				if _, listed := properties[name]; listed {
					continue
				}
				if slices.ContainsFunc(patterns, func(pattern string) bool { return mayMatch(pattern, name) }) {
					continue
				}
				onKind("object", fmt.Sprintf(`%q is required, but additionalProperties is false and %q is not in properties`, name, name))
			}
		}
	}
	return problems
}

func integerOnly(node map[string]any) bool {
	declared := []any{node["type"]}
	if list, isList := node["type"].([]any); isList {
		declared = list
	}
	return slices.Contains(declared, any("integer")) && !slices.Contains(declared, any("number"))
}

// emptyIntegerRange says why an integer node's bounds hold no integer, or "" when they hold one (or are open).
func emptyIntegerRange(node map[string]any) string {
	type edge struct {
		keyword string
		value   float64
		integer float64
	}
	var lows, highs []edge
	if v, ok := number(node, "minimum"); ok {
		n := math.Ceil(v)
		if isTrue(node["exclusiveMinimum"]) {
			n = math.Floor(v) + 1
		}
		lows = append(lows, edge{"minimum", v, n})
	}
	if v, ok := number(node, "exclusiveMinimum"); ok {
		lows = append(lows, edge{"exclusiveMinimum", v, math.Floor(v) + 1})
	}
	if v, ok := number(node, "maximum"); ok {
		n := math.Floor(v)
		if isTrue(node["exclusiveMaximum"]) {
			n = math.Ceil(v) - 1
		}
		highs = append(highs, edge{"maximum", v, n})
	}
	if v, ok := number(node, "exclusiveMaximum"); ok {
		highs = append(highs, edge{"exclusiveMaximum", v, math.Ceil(v) - 1})
	}
	if len(lows) == 0 || len(highs) == 0 {
		return ""
	}
	low, high := lows[0], highs[0]
	for _, e := range lows[1:] {
		if e.integer > low.integer {
			low = e
		}
	}
	for _, e := range highs[1:] {
		if e.integer < high.integer {
			high = e
		}
	}
	if low.integer > high.integer {
		return fmt.Sprintf("no integer lies between %s %s and %s %s", low.keyword, jsonText(low.value), high.keyword, jsonText(high.value))
	}
	return ""
}

// mayMatch says whether a patternProperties pattern matches name. A pattern that does not compile counts
// as matching: its own malformedness is reported where keywords are checked, and an unread pattern must
// not turn into a refusal here.
func mayMatch(pattern, name string) bool {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return true
	}
	return re.MatchString(name)
}

// buildFailure is the compiler's reason, or "" when the runtime can build the contract.
func buildFailure(schema map[string]any) string {
	raw, err := json.Marshal(schema)
	if err != nil {
		return err.Error()
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err.Error()
	}
	compiler := jsonschema.NewCompiler()
	// Nothing is fetched: a contract that refers to another document cannot be built.
	compiler.UseLoader(noLoader{})
	if err := compiler.AddResource("contract.json", doc); err != nil {
		return err.Error()
	}
	if _, err := compiler.Compile("contract.json"); err != nil {
		return strings.TrimSpace(err.Error())
	}
	return ""
}

type noLoader struct{}

func (noLoader) Load(location string) (any, error) {
	return nil, fmt.Errorf("the schema refers to %s, which is not loaded", location)
}

// rootMayBeArray: the runtime wraps whatever the schema is as {items: <schema>}, so only a root that
// names a type and leaves array out is a contract nobody meant.
func rootMayBeArray(schema map[string]any) bool {
	switch t := schema["type"].(type) {
	case nil:
		return true
	case []any:
		return slices.Contains(t, any("array"))
	default:
		return t == "array"
	}
}

// resolve finds the node a local $ref ("#", "#/a/b") names, with its pointer.
func resolve(root map[string]any, ref string) (node any, pointer string, found bool) {
	if ref == "#" {
		return root, "", true
	}
	if !strings.HasPrefix(ref, "#/") {
		// An anchor ("#name"): not resolved here; the build step decides.
		return root, "", true
	}
	var current any = root
	var keys []string
	for rawPart := range strings.SplitSeq(ref[2:], "/") {
		decoded, err := url.PathUnescape(rawPart)
		if err != nil {
			return nil, "", false
		}
		key := strings.ReplaceAll(strings.ReplaceAll(decoded, "~1", "/"), "~0", "~")
		switch c := current.(type) {
		case []any:
			var index int
			if _, scanErr := fmt.Sscanf(key, "%d", &index); scanErr != nil || index < 0 || index >= len(c) {
				return nil, "", false
			}
			current = c[index]
		case map[string]any:
			next, present := c[key]
			if !present {
				return nil, "", false
			}
			current = next
		default:
			return nil, "", false
		}
		keys = append(keys, key)
	}
	var b strings.Builder
	for _, k := range keys {
		b.WriteString("/" + escape(k))
	}
	return current, b.String(), true
}

func sameContract(in Input) bool {
	if in.Previous == nil {
		return false
	}
	previousMode := in.Previous.Mode
	if previousMode == "" {
		previousMode = "text"
	}
	return in.mode() == previousMode && isStrict(in.Strict) == isStrict(in.Previous.Strict) &&
		canonical(in.Schema) == canonical(in.Previous.Schema)
}

// canonical is JSON with object keys sorted, so key order does not count as a change.
func canonical(v any) string {
	b, err := json.Marshal(v) // encoding/json sorts map keys
	if err != nil {
		return ""
	}
	return string(b)
}

func escape(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
}

// jsonText renders a value the way JSON.stringify would.
func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func isTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func isFalse(v any) bool {
	b, ok := v.(bool)
	return ok && !b
}
