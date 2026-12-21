// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package toolschema_test

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/domain/toolschema"
)

func mustAccept(t *testing.T, schema string) {
	t.Helper()
	if err := toolschema.Check([]byte(schema)); err != nil {
		t.Fatalf("refused: %v", err)
	}
}

func mustRefuse(t *testing.T, schema, reason string) {
	t.Helper()
	err := toolschema.Check([]byte(schema))
	if !errors.Is(err, toolschema.ErrUnusable) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !strings.Contains(err.Error(), reason) {
		t.Errorf("refused for another reason: %v, want %q", err, reason)
	}
}

func nested(depth int) string {
	return `{"type":"object","properties":{"a":` + strings.Repeat(`[`, depth-2) + strings.Repeat(`]`, depth-2) + `}}`
}

func TestTheShapeOfASchema(t *testing.T) {
	mustAccept(t, `{"type":"object"}`)
	mustAccept(t, nested(64))
	mustRefuse(t, nested(65), "nested deeper than 64")
	mustRefuse(t, ``, "not JSON")
	mustRefuse(t, `{"type":`, "not JSON")
	mustRefuse(t, `{"type":"object"} {}`, "not JSON")
	mustRefuse(t, `[1]`, "not a JSON object")
	mustRefuse(t, `true`, "not a JSON object")
	mustRefuse(t, `{"properties":{}}`, `root "type" is not "object"`)
	mustRefuse(t, `{"type":["object","null"]}`, `root "type" is not "object"`)
	mustRefuse(t, `{"type":"string"}`, `root "type" is not "object"`)
	pad := func(n int) string {
		return `{"type":"object","description":"` + strings.Repeat("d", n-len(`{"type":"object","description":""}`)) + `"}`
	}
	mustAccept(t, pad(toolschema.MaxBytes))
	mustRefuse(t, pad(toolschema.MaxBytes+1), "more than 32768 bytes")
}

func TestUnknownKeywordsAndFormatsAreAccepted(t *testing.T) {
	mustAccept(t, `{"type":"object","vendorOnly":true,"properties":{
	 "a":{"type":"string","contentEncoding":"base64","format":"made-up"},
	 "b":{"type":"integer","format":"int64","nullable":true,"x-origin":{"k":1}},
	 "c":{"$dynamicAnchor":"n","unevaluatedProperties":false}}}`)
}

func TestLocalRefsResolve(t *testing.T) {
	for name, s := range map[string]string{
		"$defs":           `{"type":"object","$defs":{"a":{"type":"string"}},"properties":{"x":{"$ref":"#/$defs/a"}}}`,
		"definitions":     `{"type":"object","definitions":{"a":{"type":"string"}},"properties":{"x":{"$ref":"#/definitions/a"}}}`,
		"percent encoded": `{"type":"object","definitions":{"Foo<string>":{"type":"string"}},"properties":{"x":{"$ref":"#/definitions/Foo%3Cstring%3E"}}}`,
		"tilde escapes":   `{"type":"object","$defs":{"a/b":{"type":"string"},"c~d":true},"properties":{"x":{"$ref":"#/$defs/a~1b"},"y":{"$ref":"#/$defs/c~0d"},"z":{"$ref":"#/$defs/a%7E1b"}}}`,
		"boolean target":  `{"type":"object","$defs":{"any":true},"properties":{"x":{"$ref":"#/$defs/any"}}}`,
		"array index":     `{"type":"object","allOf":[{"type":"object"}],"properties":{"x":{"$ref":"#/allOf/0"}}}`,
		"unknown keyword": `{"type":"object","components":{"schemas":{"Pet":{"type":"object"}}},"properties":{"x":{"$ref":"#/components/schemas/Pet"}}}`,
		"shared twice":    `{"type":"object","$defs":{"a":{"type":"string"}},"properties":{"x":{"$ref":"#/$defs/a"},"y":{"$ref":"#/$defs/a"}}}`,
		"root $id":        `{"$id":"https://example.com/s","type":"object","$defs":{"a":true},"properties":{"x":{"$ref":"#/$defs/a"}}}`,
		"property $ref":   `{"type":"object","properties":{"$ref":{"type":"string"},"$id":{"type":"string"},"default":{"$ref":"#/$defs/a"}},"$defs":{"a":true}}`,
	} {
		t.Run(name, func(t *testing.T) { mustAccept(t, s) })
	}
}

func TestRefsThatCannotBeResolvedLocallyAreRefused(t *testing.T) {
	wrap := func(ref string) string {
		return `{"type":"object","$defs":{"a/b":{"type":"string"},"n":1},"properties":{"x":{"$ref":"` + ref + `"}}}`
	}
	for name, ref := range map[string]string{
		"remote":           "https://example.com/s",
		"relative":         "other.json#/a",
		"empty":            "",
		"anchor name":      "#foo",
		"missing":          "#/$defs/nope",
		"not object":       "#/$defs/n",
		"bad tilde":        "#/$defs/a~2b",
		"trailing tilde":   "#/$defs/a~",
		"bad percent":      "#/$defs/%zz",
		"second hash":      "#/$defs/a~1b#",
		"encoded slash":    "#/$defs/a%2Fb",
		"leading zero idx": "#/properties/x/00",
	} {
		t.Run(name, func(t *testing.T) { mustRefuse(t, wrap(ref), `"$ref"`) })
	}
	mustRefuse(t, `{"type":"object","properties":{"x":{"$ref":7}}}`, `"$ref"`)
}

func TestDynamicRefsAndNestedIDsAreRefused(t *testing.T) {
	mustRefuse(t, `{"type":"object","properties":{"x":{"$dynamicRef":"#n"}}}`, `"$dynamicRef"`)
	mustRefuse(t, `{"type":"object","properties":{"x":{"$recursiveRef":"#"}}}`, `"$recursiveRef"`)
	mustRefuse(t, `{"type":"object","$defs":{"a":{"$id":"https://example.com/a"}}}`, `"$id"`)
	mustRefuse(t, `{"type":"object","components":{"a":{"$id":"a.json"}}}`, `"$id"`)
}

func TestReferenceCyclesAreRefused(t *testing.T) {
	for name, s := range map[string]string{
		"self":               `{"type":"object","$defs":{"n":{"type":"object","properties":{"next":{"$ref":"#/$defs/n"}}}},"properties":{"a":{"$ref":"#/$defs/n"}}}`,
		"root":               `{"type":"object","properties":{"self":{"$ref":"#"}}}`,
		"two step":           `{"type":"object","$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`,
		"unreached":          `{"type":"object","$defs":{"a":{"items":{"$ref":"#/$defs/b"}},"b":{"anyOf":[{"$ref":"#/$defs/a"}]}}}`,
		"under unknown":      `{"type":"object","components":{"schemas":{"Node":{"type":"object","properties":{"child":{"$ref":"#/components/schemas/Node"}}}}}}`,
		"encoded self":       `{"type":"object","$defs":{"n":{"type":"object","properties":{"next":{"$ref":"#/$defs/%6E"}}}},"properties":{"a":{"$ref":"#/$defs/n"}}}`,
		"encoded container":  `{"type":"object","$defs":{"n":{"type":"object","properties":{"next":{"$ref":"#/%24defs/n"}}}}}`,
		"tilde self":         `{"type":"object","$defs":{"a/b":{"type":"object","properties":{"next":{"$ref":"#/$defs/a~1b"}}}},"properties":{"a":{"$ref":"#/$defs/a%7E1b"}}}`,
		"encoded root":       `{"type":"object","properties":{"self":{"$ref":"#%2F$defs%2Fr"}},"$defs":{"r":{"$ref":"#"}}}`,
		"encoded pair":       `{"type":"object","$defs":{"a":{"$ref":"#/$defs/%62"},"b":{"$ref":"#/$defs/%61"}}}`,
		"to an ancestor":     `{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"$ref":"#/properties/a"}}}}}`,
		"into an annotation": `{"type":"object","properties":{"a":{"default":{"$ref":"#/properties/a"},"$ref":"#/properties/a/default"}}}`,
	} {
		t.Run(name, func(t *testing.T) { mustRefuse(t, s, "reference cycle") })
	}
}

// A $ref inside an annotation is data, not a schema, unless a $ref points at it.
func TestAnnotationsAreNotFollowedUnlessTargeted(t *testing.T) {
	for _, kw := range []string{"example", "examples", "default", "const", "enum", "x-sample", "xml", "discriminator", "externalDocs"} {
		t.Run(kw, func(t *testing.T) {
			mustAccept(t, `{"type":"object","`+kw+`":{"$ref":"#"},"properties":{"a":{"`+kw+`":[{"$ref":"https://example.com/x"},{"$dynamicRef":"#n"}]}}}`)
		})
	}
	// Targeted by a $ref, the annotation's value is read as a schema and its own $ref is followed.
	// A property named like an annotation is a schema: its $ref is followed.
	mustRefuse(t, `{"type":"object","properties":{"a":{"$ref":"#/properties/default"},"default":{"$ref":"#/properties/a"}}}`, "reference cycle")
	mustRefuse(t, `{"type":"object","default":{"x":{"$ref":"#"}},"properties":{"a":{"$ref":"#/default/x"}}}`, "reference cycle")
}

func TestErrorsNameNoValue(t *testing.T) {
	const secret = "secret-value-77"
	for _, s := range []string{
		`{"type":"object","properties":{"x":{"$ref":"https://` + secret + `"}}}`,
		`{"type":"object","properties":{"x":{"$ref":"#/` + secret + `"}}}`,
		`{"type":"` + secret + `"}`,
		`{"type":"object","x":` + secret + `}`,
	} {
		if err := toolschema.Check([]byte(s)); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", s, err)
		}
	}
}

// The check visits each node once: a schema of the largest allowed size, full of shared references, is checked fast.
func TestALargeSchemaIsCheckedQuickly(t *testing.T) {
	var defs, props strings.Builder
	n := 0
	for {
		def := fmt.Sprintf(`"d%d":{"type":"object","properties":{"a":{"$ref":"#/$defs/d%d"},"b":{"$ref":"#/$defs/d%d"}}},`, n+1, n, n)
		prop := fmt.Sprintf(`"p%d":{"$ref":"#/$defs/d%d"},`, n, n+1)
		if defs.Len()+props.Len()+len(def)+len(prop)+100 > toolschema.MaxBytes {
			break
		}
		defs.WriteString(def)
		props.WriteString(prop)
		n++
	}
	s := `{"type":"object","$defs":{` + defs.String() + `"d0":true},"properties":{` + strings.TrimSuffix(props.String(), ",") + `}}`
	start := time.Now()
	mustAccept(t, s)
	if d := time.Since(start); d > time.Second {
		t.Errorf("checking %d bytes with %d chained definitions took %v", len(s), n, d)
	}
}

func TestArguments(t *testing.T) {
	deep := strings.Repeat(`{"a":`, 64) + `1` + strings.Repeat(`}`, 64)
	for name, tc := range map[string]struct{ args, reason string }{
		"an object":         {`{"city":"Rome","n":9007199254740993}`, ""},
		"empty":             {``, ""},
		"null":              {`null`, ""},
		"null with spaces":  {"  null\n", ""},
		"64 levels":         {deep, ""},
		"65 levels":         {`{"x":` + deep + `}`, "nested deeper than 64"},
		"an array":          {`["secret-value-77"]`, "not a JSON object"},
		"a string":          {`"secret-value-77"`, "not a JSON object"},
		"not JSON":          {`{"a":secret-value-77}`, "not a JSON object"},
		"two values":        {`{} {}`, "not a JSON object"},
		"largest":           {`{"a":"` + strings.Repeat("x", toolschema.MaxArgumentBytes-8) + `"}`, ""},
		"one byte too many": {`{"a":"` + strings.Repeat("x", toolschema.MaxArgumentBytes-7) + `"}`, "larger than 65536 bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			err := toolschema.CheckArguments([]byte(tc.args))
			switch {
			case tc.reason == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tc.reason != "" && (err == nil || !strings.Contains(err.Error(), tc.reason)):
				t.Fatalf("got %v, want %q", err, tc.reason)
			case err != nil && (strings.Contains(err.Error(), "secret") || !errors.Is(err, toolschema.ErrInvalidArguments)):
				t.Errorf("error %v leaks a value or does not match ErrInvalidArguments", err)
			}
		})
	}
}

// bytesAllocated reports the bytes Check allocates for s. Not parallel: the counter is process-wide.
func bytesAllocated(t *testing.T, s string) uint64 {
	t.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	err := toolschema.Check([]byte(s))
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	return after.TotalAlloc - before.TotalAlloc
}

// A long property name above many values or many objects must not be copied once per node: the memory a check
// needs stays near the size of the schema.
func TestALongNameAboveManyNodesNeedsLittleMemory(t *testing.T) {
	name := strings.Repeat("n", 16*1024)
	fill := func(item string) string {
		head := `{"type":"object","properties":{"` + name + `":{"enum":[],"allOf":[`
		n := (toolschema.MaxBytes - len(head) - 10) / (len(item) + 1)
		return head + strings.TrimSuffix(strings.Repeat(item+",", n), ",") + `]}}}`
	}
	cases := map[string]string{
		"numbers": strings.Replace(fill("1"), `"enum":[],"allOf"`, `"enum":[1],"items"`, 1),
		"objects": fill("{}"),
		"nested":  `{"type":"object","properties":{"` + name + `":{"not":` + strings.Repeat(`{"not":`, 58) + `{}` + strings.Repeat(`}`, 58) + `,"allOf":[` + strings.TrimSuffix(strings.Repeat(`{"not":{}},`, 1400), ",") + `]}}}`,
	}
	for label, s := range cases {
		if len(s) > toolschema.MaxBytes {
			t.Fatalf("%s: the schema is %d bytes", label, len(s))
		}
		if got := bytesAllocated(t, s); got > 5<<20 {
			t.Errorf("%s: checking %d bytes allocated %d bytes", label, len(s), got)
		}
	}
}

// An error found after a $ref jump names the position of the target, not the path that led there.
func TestAnErrorBelowAReferenceNamesTheTarget(t *testing.T) {
	mustRefuse(t, `{"type":"object","x-defs":{"a/b":{"properties":{"c":{"$id":"x"}}}},"properties":{"p":{"$ref":"#/x-defs/a~1b"}}}`,
		`the "$id" at "#/x-defs/a~1b/properties/c" is not at the root`)
}
