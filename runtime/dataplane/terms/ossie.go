// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package terms

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The relations are an ontology of Apache Ossie (https://github.com/apache/ossie/blob/main/ontology/ontology.md). This is the part of the
// format that is used: concepts with supertypes, and relations between two concepts. Everything else, such as rules and derived relations,
// is refused, because leaving it out without a word would change what the file says.

// ossieVersion is the version of the format that is read. A new one is taken on purpose, together with the schema in testdata.
const ossieVersion = "0.3.0.dev0"

const maxSentence = 160

type ossieFile struct {
	Version  string            `yaml:"version"`
	Name     string            `yaml:"name"`
	Prefixes map[string]string `yaml:"prefixes"`
	Concepts []ossieConcept    `yaml:"concepts"`
}

type ossieConcept struct {
	Name          string          `yaml:"name"`
	Type          string          `yaml:"type"`
	Extends       []string        `yaml:"extends"`
	IRI           string          `yaml:"iri"` // for tools that read RDF
	Relationships []ossieRelation `yaml:"relationships"`
}

type ossieRelation struct {
	Name         string      `yaml:"name"`
	Roles        []ossieRole `yaml:"roles"`
	Multiplicity string      `yaml:"multiplicity"`
	Verbalizes   []string    `yaml:"verbalizes"`
}

type ossieRole struct {
	Concept string `yaml:"concept"`
}

// termName is the form of a name. It is that of taskplanner.Thing.Type, because the two are the same names.
var termName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

var placeholder = regexp.MustCompile(`\{[^{}]*\}`)

func parseOssie(raw []byte) (*ossieFile, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var f ossieFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("read the ontology, of which only a part of the format is supported: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("the ontology has more than one document")
	}
	if f.Version != ossieVersion {
		return nil, fmt.Errorf("the ontology has the version %q, not %q", f.Version, ossieVersion)
	}
	for _, c := range f.Concepts {
		if err := c.check(); err != nil {
			return nil, fmt.Errorf("the concept %q: %w", c.Name, err)
		}
	}
	return &f, nil
}

func (c ossieConcept) check() error {
	if !termName.MatchString(c.Name) {
		return errors.New("the name must be a lowercase word")
	}
	if c.Type != "EntityType" {
		return fmt.Errorf("the type %q is not supported, only EntityType is", c.Type)
	}
	for i, r := range c.Relationships {
		if err := r.check(c.Name); err != nil {
			return fmt.Errorf("the relation %q: %w", r.Name, err)
		}
		if slices.ContainsFunc(c.Relationships[:i], func(o ossieRelation) bool { return o.Name == r.Name }) {
			return fmt.Errorf("the relation %q is there twice", r.Name)
		}
	}
	return nil
}

func (r ossieRelation) check(from string) error {
	switch {
	case !termName.MatchString(r.Name):
		return errors.New("the name must be a lowercase word")
	case len(r.Roles) != 1:
		return errors.New("only a relation between two concepts is supported")
	case len(r.Verbalizes) != 1:
		return errors.New("one sentence is needed")
	case r.Multiplicity != "" && r.Multiplicity != "ManyToOne" && r.Multiplicity != "OneToOne":
		return fmt.Errorf("the multiplicity %q is not known", r.Multiplicity)
	}
	to := r.Roles[0].Concept
	if to == from { // the sentence could not say which end is which
		return errors.New("a relation of a concept with itself is not supported")
	}
	if err := checkText("the sentence", r.Verbalizes[0], maxSentence); err != nil {
		return err
	}
	used := placeholder.FindAllString(r.Verbalizes[0], -1)
	slices.Sort(used)
	want := []string{"{" + from + "}", "{" + to + "}"}
	slices.Sort(want)
	if !slices.Equal(used, want) {
		return fmt.Errorf("the sentence must name %s once each", strings.Join(want, " and "))
	}
	return nil
}
