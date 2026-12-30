// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package terms

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const reviewedBy = "generated: { by: agent/1, at: \"2026-01-02T00:00:00Z\" }\nverified: { by: \"human:ada\", at: \"2026-01-03\" }\n"

func okf(description, more string) string {
	return "---\ntype: Term\ndescription: " + description + "\n" + more + "---\n\nText.\n"
}

// small is a set of terms with a supertype: a cab and a table are arrangements, a note can be for an arrangement, a table is at a place.
func small() map[string]string {
	return map[string]string{
		"arrangement.md": okf("Something arranged.", reviewedBy),
		"cab.md":         okf("A way there.", reviewedBy+"x-robotelos-words: { en: [taxi, cab], de: [Taxi, taxi] }\n"),
		"table.md":       okf("A meal.", reviewedBy),
		"note.md":        okf("A message.", reviewedBy),
		"place.md":       okf("Where it is.", reviewedBy),
		"index.md":       "# no term\n",
		ontologyFile: `version: 0.3.0.dev0
name: small
concepts:
  - { name: arrangement, type: EntityType }
  - { name: cab, type: EntityType, extends: [arrangement] }
  - name: table
    type: EntityType
    extends: [arrangement]
    relationships:
      - { name: at, roles: [{ concept: place }], verbalizes: ["{table} is at {place}"] }
  - name: note
    type: EntityType
    relationships:
      - { name: for, roles: [{ concept: arrangement }], verbalizes: ["{note} can be for {arrangement}"] }
  - { name: place, type: EntityType }
`,
	}
}

func load(files map[string]string) (*Graph, error) {
	m := fstest.MapFS{}
	for name, text := range files {
		m[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return Load(m)
}

func mustLoad(t *testing.T, files map[string]string) *Graph {
	t.Helper()
	g, err := load(files)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func excerpt(t *testing.T, g *Graph, o Options, names ...string) []Entry {
	t.Helper()
	got, err := g.Excerpt(names, o)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAnExcerptHoldsTheNamedTermsOnly(t *testing.T) {
	g := mustLoad(t, small())
	want := []Entry{
		{Name: "cab", Meaning: "A way there.", Words: []string{"Taxi", "taxi", "cab"}},
		{Name: "note", Meaning: "A message."},
	}
	if got := excerpt(t, g, Options{}, "note", "cab", "note"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := g.Excerpt([]string{"voyage"}, Options{}); !errors.Is(err, ErrUnknown) {
		t.Fatalf("got %v, want ErrUnknown", err)
	}
}

func TestADescriptionNamesEveryType(t *testing.T) {
	files := small()
	files["cab.md"] = okf("A way there.", "") // nobody has confirmed it
	g := mustLoad(t, files)
	want := []Entry{{Name: "cab"}, {Name: "note", Meaning: "A message."}, {Name: "voyage"}}
	if got := g.Describe([]string{"voyage", "note", "cab", "voyage"}, Options{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := g.Describe(nil, Options{}); len(got) != 0 {
		t.Fatalf("no types give %+v", got)
	}
}

func TestARelationToASupertypeIsSaidOfTheNamedTerms(t *testing.T) {
	g := mustLoad(t, small())
	relations := func(names ...string) map[string][]string {
		out := map[string][]string{}
		for _, e := range excerpt(t, g, Options{Relations: true}, names...) {
			if e.Relations != nil {
				out[e.Name] = e.Relations
			}
		}
		return out
	}
	for _, c := range []struct {
		names []string
		want  map[string][]string
	}{
		{[]string{"note", "cab", "table"}, map[string][]string{
			"note": {"note can be for cab", "note can be for table"}, "table": {"table is at place"},
		}},
		{[]string{"note"}, map[string][]string{"note": {"note can be for arrangement"}}},
		{[]string{"cab"}, map[string][]string{}},
	} {
		if got := relations(c.names...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %v, want %v", c.names, got, c.want)
		}
	}
}

func TestARelationIsInheritedAtBothEnds(t *testing.T) {
	files := small()
	files[ontologyFile] = strings.Replace(files[ontologyFile], "- { name: arrangement, type: EntityType }",
		`- { name: arrangement, type: EntityType, relationships: [{ name: made_by, roles: [{ concept: place }], verbalizes: ["{arrangement} is made by {place}"] }] }`, 1)
	g := mustLoad(t, files)
	if got := excerpt(t, g, Options{Relations: true}, "cab")[0].Relations; !slices.Equal(got, []string{"cab is made by place"}) {
		t.Errorf("a subtype says %v", got)
	}
	for _, c := range []struct {
		from, relation, to string
		want               bool
	}{
		{"cab", "made_by", "place", true},
		{"note", "for", "cab", true},
		{"note", "for", "arrangement", true},
		{"cab", "for", "note", false}, // a relation has a direction
		{"note", "for", "place", false},
		{"note", "at", "cab", false},
		{"voyage", "for", "cab", false},
		{"note", "for", "voyage", false},
	} {
		if got := g.Relates(c.from, c.relation, c.to); got != c.want {
			t.Errorf("Relates(%s, %s, %s) = %v", c.from, c.relation, c.to, got)
		}
	}
}

func TestNeighboursFollowTheRelationsInBothDirections(t *testing.T) {
	g := mustLoad(t, small())
	for _, c := range []struct {
		name  string
		depth int
		want  []string
	}{
		{"place", 0, nil},
		{"place", 1, []string{"table"}},
		{"place", 2, []string{"table", "note"}},
		{"place", 3, []string{"table", "note", "arrangement", "cab"}},
		{"place", 99, []string{"table", "note", "arrangement", "cab"}},
		{"cab", 1, []string{"note"}},
	} {
		got, err := g.Neighbours(c.name, c.depth)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("Neighbours(%s, %d) = %v, %v, want %v", c.name, c.depth, got, err, c.want)
		}
	}
	if _, err := g.Neighbours("voyage", 1); !errors.Is(err, ErrUnknown) {
		t.Errorf("got %v, want ErrUnknown", err)
	}
}

func TestOnlyWhatAPersonConfirmedIsShown(t *testing.T) {
	const generated = "generated: { by: agent/1, at: \"2026-01-02T00:00:00Z\" }\n"
	for name, c := range map[string]struct {
		front               string
		product, evaluation bool
	}{
		"confirmed":                         {reviewedBy, true, true},
		"confirmed and marked stable":       {reviewedBy + "status: stable\n", true, true},
		"written by a person, confirmed":    {"verified: { by: \"human:ada\", at: \"2026-01-01\" }\n", true, true},
		"one of several confirmations":      {generated + "verified:\n  - { by: \"process:nightly\", at: \"2026-01-03\" }\n  - { by: \"human:ada\", at: \"2026-01-02T00:00:00Z\" }\n", true, true},
		"confirmed before the last change":  {generated + "verified: { by: \"human:ada\", at: \"2026-01-01\" }\n", false, true},
		"confirmed by a process":            {generated + "verified: { by: \"process:nightly\", at: \"2026-01-03\" }\n", false, true},
		"confirmed by nobody in particular": {generated + "verified: { by: \"human:\", at: \"2026-01-03\" }\n", false, true},
		"never confirmed":                   {generated, false, true},
		"a draft":                           {reviewedBy + "status: draft\n", false, true},
		"deprecated":                        {reviewedBy + "status: deprecated\n", false, false},
		"an unknown status":                 {reviewedBy + "status: final\n", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			files := small()
			files["cab.md"] = okf("A way there.", c.front)
			g := mustLoad(t, files)
			for _, o := range []struct {
				options Options
				want    bool
			}{{Options{Relations: true}, c.product}, {Options{Relations: true, Unreviewed: true}, c.evaluation}} {
				var named, related bool
				for _, e := range excerpt(t, g, o.options, "cab", "note") {
					named = named || e.Name == "cab"
					related = related || slices.Contains(e.Relations, "note can be for cab")
				}
				if named != o.want || related != o.want {
					t.Errorf("%+v: shown %v, in a relation %v, want %v", o.options, named, related, o.want)
				}
			}
		})
	}
}

func TestAMalformedSetIsRefused(t *testing.T) {
	ontology := func(old, now string) func(map[string]string) {
		return func(f map[string]string) {
			if !strings.Contains(f[ontologyFile], old) {
				panic("the ontology of the test has no " + old)
			}
			f[ontologyFile] = strings.Replace(f[ontologyFile], old, now, 1)
		}
	}
	file := func(name, text string) func(map[string]string) {
		return func(f map[string]string) { f[name] = text }
	}
	const cab = "- { name: cab, type: EntityType, extends: [arrangement] }"
	const sentence = `"{table} is at {place}"`
	for name, c := range map[string]struct {
		change func(map[string]string)
		want   string
	}{
		"no ontology":             {func(f map[string]string) { delete(f, ontologyFile) }, "file does not exist"},
		"no file for a concept":   {func(f map[string]string) { delete(f, "cab.md") }, `"cab" has no file`},
		"no concept for a file":   {file("van.md", okf("A car.", "")), `"van" is no concept`},
		"no frontmatter":          {file("cab.md", "A way there.\n"), "does not start with a frontmatter"},
		"an open frontmatter":     {file("cab.md", "---\ntype: Term\n"), "has no end"},
		"no YAML":                 {file("cab.md", "---\n: [\n---\n"), "read the frontmatter"},
		"another type":            {file("cab.md", "---\ntype: Metric\n---\n"), `the type is "Metric"`},
		"no meaning":              {file("cab.md", okf(`" "`, "")), "description is empty"},
		"a long meaning":          {file("cab.md", okf(strings.Repeat("é", maxMeaning+1), "")), "longer than 300"},
		"a meaning of two lines":  {file("cab.md", okf(`"one\ntwo"`, "")), "line break"},
		"a misspelt key of ours":  {file("cab.md", okf("A way.", "x-robotelos-wrods: {}\n")), `"x-robotelos-wrods" is not known`},
		"a long word":             {file("cab.md", okf("A way.", "x-robotelos-words: { en: ["+strings.Repeat("a", maxWordRunes+1)+"] }\n")), "a word is longer"},
		"too many words":          {file("cab.md", okf("A way.", "x-robotelos-words: { en: [a, b, c, d, e, f, g, h, i] }\n")), "9 words"},
		"a review without a time": {file("cab.md", okf("A way.", "verified: { by: \"human:ada\" }\n")), "verified:"},
		"a change without a time": {file("cab.md", okf("A way.", "generated: { by: \"human:ada\" }\n")), "generated:"},
		"reviews of no shape":     {file("cab.md", okf("A way.", "verified: [yes]\n")), "a list of events"},
		"another version":         {ontology("0.3.0.dev0", "0.4.0"), `version "0.4.0"`},
		"two documents":           {ontology("- { name: place, type: EntityType }", "- { name: place, type: EntityType }\n---\nname: b"), "more than one document"},
		"an unsupported part":     {ontology("name: small", "name: small\nrequires: [x]"), "field requires not found"},
		"a value type":            {ontology(cab, "- { name: cab, type: ValueType }"), `"ValueType" is not supported`},
		"an upper-case name":      {ontology("name: cab", "name: Cab"), "must be a lowercase word"},
		"a concept twice":         {ontology(cab, cab+"\n  "+cab), `"cab" is there twice`},
		"an unknown supertype":    {ontology(cab, "- { name: cab, type: EntityType, extends: [voyage] }"), `extends "voyage"`},
		"a kind of itself":        {ontology("- { name: arrangement, type: EntityType }", "- { name: arrangement, type: EntityType, extends: [cab] }"), "a supertype of itself"},
		"an unknown end":          {ontology(`{ concept: place }], verbalizes: ["{table} is at {place}"]`, `{ concept: voyage }], verbalizes: ["{table} is at {voyage}"]`), `leads to "voyage"`},
		"a relation with itself":  {ontology("{ concept: place }", "{ concept: table }"), "with itself"},
		"three ends":              {ontology("{ concept: place }", "{ concept: place }, { concept: cab }"), "between two concepts"},
		"no sentence":             {ontology("["+sentence+"]", "[]"), "one sentence"},
		"a sentence for one end":  {ontology(sentence, `"{table} is somewhere"`), "must name {place} and {table}"},
		"a sentence of others":    {ontology(sentence, `"{table} is at {cab}"`), "must name {place} and {table}"},
		"a relation twice": {
			ontology(`- { name: at, `, `- { name: at, roles: [{ concept: cab }], verbalizes: ["{table} has {cab}"] }`+"\n      - { name: at, "), `"at" is there twice`,
		},
		"an unknown multiplicity": {ontology("{ name: at, ", "{ name: at, multiplicity: Many, "), `multiplicity "Many"`},
		"an odd relation name":    {ontology("{ name: at, ", "{ name: is at, "), "must be a lowercase word"},
	} {
		t.Run(name, func(t *testing.T) {
			files := small()
			c.change(files)
			if _, err := load(files); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestLineEndsOfWindowsAreRead(t *testing.T) {
	files := small()
	for name, text := range files {
		files[name] = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if got := excerpt(t, mustLoad(t, files), Options{}, "cab"); len(got) != 1 || got[0].Meaning != "A way there." {
		t.Fatalf("got %+v", got)
	}
}

func TestEveryTermOfTheReleaseIsReviewed(t *testing.T) {
	g := Release()
	if got := excerpt(t, g, Options{}, g.Names()...); len(got) != len(g.Names()) {
		t.Errorf("%d of %d terms are confirmed as they stand: a change of a term needs a new review", len(got), len(g.Names()))
	}
}

func TestTheReleaseLoadsAndItsIndexIsComplete(t *testing.T) {
	g := Release()
	index, err := fs.ReadFile(release, "files/index.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range g.Names() {
		if line := "](./" + name + ".md) - " + g.terms[name].meaning + "\n"; !strings.Contains(string(index), line) {
			t.Errorf("index.md has no line for %s with its meaning", name)
		}
	}
	if got, want := strings.Count(string(index), "\n* ["), len(g.Names()); got != want {
		t.Errorf("index.md lists %d terms, there are %d", got, want)
	}
}

// The schema is that of Apache Ossie at commit edc3a0c. The file has to stay readable for the tools of others.
func TestTheOntologyIsValidForApacheOssie(t *testing.T) {
	schema := ossieSchema(t)
	raw, err := fs.ReadFile(release, "files/"+ontologyFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatalf("the ontology is not valid: %v", err)
	}
	bad := maps.Clone(doc)
	delete(bad, "name")
	if schema.Validate(bad) == nil {
		t.Fatal("the schema accepts an ontology without a name, so it proves nothing")
	}
}

func ossieSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("testdata/ossie-ontology.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	// The schema takes the form of ai_context from another file of Ossie. The ontology has none, so nothing is loaded from the network.
	stub := map[string]any{"$defs": map[string]any{"AIContext": false}}
	if err := c.AddResource("https://raw.githubusercontent.com/apache/ossie/main/core-spec/ossie-schema.json", stub); err != nil {
		t.Fatal(err)
	}
	if err := c.AddResource("ontology.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("ontology.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}
