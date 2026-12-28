// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package terms holds what the types of things mean that the assistant works with, which words people use for them, and how the types
// relate (ADR 0062). Code picks the terms that a question needs, and the model reads only those.
//
// The terms are files: one for each term for its meaning and its words, and one ontology for the relations. A Graph is read from them
// once and does not change. The words are data for a model. Code never compares them with what a person wrote.
package terms

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
)

//go:embed files
var release embed.FS

// ontologyFile is the file with the relations, beside the files of the terms.
const ontologyFile = "robotelos.ontology.yaml"

// state says how far a term may go.
type state int

const (
	stateRetired    state = iota // never shown
	stateUnreviewed              // shown only where Options.Unreviewed asks for it
	stateReviewed
)

type term struct {
	name    string
	meaning string
	words   []string
	state   state
	// kinds are the term itself, then its supertypes, the nearest first.
	kinds     []string
	relations []relation // its own, in the order of the file
	near      []string   // the terms one relation away in either direction, sorted
}

type relation struct {
	name, from, to, sentence string
}

// Graph is a checked set of terms with their relations. It is immutable and safe for concurrent use.
type Graph struct{ terms map[string]*term }

// Release returns the terms that are built in. The files are part of the binary, so a malformed one is a build-time defect, covered by a
// test.
func Release() *Graph { return releaseGraph() }

var releaseGraph = sync.OnceValue(func() *Graph {
	files, err := fs.Sub(release, "files")
	if err != nil {
		panic(err)
	}
	g, err := Load(files)
	if err != nil {
		panic(err)
	}
	return g
})

// Load reads the terms from the root of files and checks them: each concept of the ontology has a file and each file a concept, every name
// that is used exists, and no term is a kind of itself.
func Load(files fs.FS) (*Graph, error) {
	raw, err := fs.ReadFile(files, ontologyFile)
	if err != nil {
		return nil, fmt.Errorf("terms: %w", err)
	}
	ontology, err := parseOssie(raw)
	if err != nil {
		return nil, fmt.Errorf("terms: %s: %w", ontologyFile, err)
	}
	g := &Graph{terms: map[string]*term{}}
	names, err := fs.Glob(files, "*.md")
	if err != nil {
		return nil, fmt.Errorf("terms: %w", err)
	}
	for _, file := range names {
		if file == "index.md" || file == "log.md" { // reserved by the format
			continue
		}
		raw, err := fs.ReadFile(files, file)
		if err != nil {
			return nil, fmt.Errorf("terms: %w", err)
		}
		t, err := parseOKF(raw)
		if err != nil {
			return nil, fmt.Errorf("terms: %s: %w", file, err)
		}
		t.name = strings.TrimSuffix(path.Base(file), ".md")
		g.terms[t.name] = t
	}
	if err := g.relate(ontology); err != nil {
		return nil, fmt.Errorf("terms: %s: %w", ontologyFile, err)
	}
	return g, nil
}

// relate puts the supertypes and the relations of the ontology into the terms.
func (g *Graph) relate(o *ossieFile) error {
	parents := map[string][]string{}
	for _, c := range o.Concepts {
		t, ok := g.terms[c.Name]
		if !ok {
			return fmt.Errorf("the concept %q has no file %s.md", c.Name, c.Name)
		}
		if _, dup := parents[c.Name]; dup {
			return fmt.Errorf("the concept %q is there twice", c.Name)
		}
		parents[c.Name] = c.Extends
		for _, p := range c.Extends {
			if _, ok := g.terms[p]; !ok {
				return fmt.Errorf("the concept %q extends %q, which is no term", c.Name, p)
			}
		}
		for _, r := range c.Relationships {
			to := r.Roles[0].Concept
			if _, ok := g.terms[to]; !ok {
				return fmt.Errorf("the relation %s.%s leads to %q, which is no term", c.Name, r.Name, to)
			}
			t.relations = append(t.relations, relation{name: r.Name, from: c.Name, to: to, sentence: r.Verbalizes[0]})
		}
	}
	for _, name := range g.Names() {
		if _, ok := parents[name]; !ok {
			return fmt.Errorf("the term %q is no concept of the ontology", name)
		}
		kinds, err := kindsOf(name, parents)
		if err != nil {
			return err
		}
		g.terms[name].kinds = kinds
	}
	g.connect()
	return nil
}

// kindsOf is a term and its supertypes, the nearest first.
func kindsOf(name string, parents map[string][]string) ([]string, error) {
	kinds := []string{name}
	for i := 0; i < len(kinds); i++ {
		for _, p := range parents[kinds[i]] {
			if p == name {
				return nil, fmt.Errorf("the concept %q is a supertype of itself", name)
			}
			if !slices.Contains(kinds, p) {
				kinds = append(kinds, p)
			}
		}
	}
	return kinds, nil
}

// connect notes for each term which others are one relation away. A relation holds for the subtypes of both of its ends.
func (g *Graph) connect() {
	for _, a := range g.Names() {
		for _, r := range g.relationsOf(a) {
			for _, b := range g.Names() {
				if a != b && slices.Contains(g.terms[b].kinds, r.to) {
					g.terms[a].near = append(g.terms[a].near, b)
					g.terms[b].near = append(g.terms[b].near, a)
				}
			}
		}
	}
	for _, t := range g.terms {
		slices.Sort(t.near)
		t.near = slices.Compact(t.near)
	}
}

// Names returns the names of all terms, sorted.
func (g *Graph) Names() []string { return slices.Sorted(maps.Keys(g.terms)) }

// relationsOf are the relations that lead from a term, those of its supertypes included.
func (g *Graph) relationsOf(name string) []relation {
	var out []relation
	for _, kind := range g.terms[name].kinds {
		out = append(out, g.terms[kind].relations...)
	}
	return out
}

// Has says whether there is a term with the name.
func (g *Graph) Has(name string) bool { return g.terms[name] != nil }

// Relates says whether the ontology lets a thing of the type from have the relation to a thing of the type to.
func (g *Graph) Relates(from, relation, to string) bool {
	if !g.Has(from) || !g.Has(to) {
		return false
	}
	for _, r := range g.relationsOf(from) {
		if r.name == relation && slices.Contains(g.terms[to].kinds, r.to) {
			return true
		}
	}
	return false
}

// Options say what an excerpt holds.
type Options struct {
	// Relations adds the sentences about the relations of the terms.
	Relations bool
	// Unreviewed adds terms that no person has confirmed as they stand. It is for evaluations: a product shows reviewed terms only.
	Unreviewed bool
}

// Entry is one term as a prompt can show it. One with a name only stands for a type that nothing more is said of. Its texts are data and have to be escaped like any other.
type Entry struct {
	Name      string   `json:"name"`
	Meaning   string   `json:"meaning,omitempty"`
	Words     []string `json:"words,omitempty"`
	Relations []string `json:"relations,omitempty"`
}

// ErrUnknown is the error for a name that is no term.
var ErrUnknown = errors.New("terms: no such term")

// Excerpt returns the entries of the named terms, sorted by name and each once, so that the same names give the same text. A term that may
// not be shown is left out.
func (g *Graph) Excerpt(names []string, o Options) ([]Entry, error) {
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	var out []Entry
	for _, name := range names {
		t, ok := g.terms[name]
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknown, name)
		}
		if !t.shown(o) {
			continue
		}
		e := Entry{Name: name, Meaning: t.meaning, Words: slices.Clone(t.words)}
		if o.Relations {
			for _, r := range g.relationsOf(name) {
				e.Relations = append(e.Relations, g.sentences(r, name, names, o)...)
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Describe returns an entry for each of the types, sorted and each once: the one of Excerpt, and the name alone for a type that has no term
// or none that may be shown. A question then never lacks a type without a word.
func (g *Graph) Describe(types []string, o Options) []Entry {
	types = slices.Compact(slices.Sorted(slices.Values(types)))
	known := slices.DeleteFunc(slices.Clone(types), func(t string) bool { return !g.Has(t) })
	shown, err := g.Excerpt(known, o)
	if err != nil {
		panic(err) // every name was looked up above
	}
	out := make([]Entry, len(types))
	for i, t := range types {
		out[i] = Entry{Name: t}
		if j := slices.IndexFunc(shown, func(e Entry) bool { return e.Name == t }); j >= 0 {
			out[i] = shown[j]
		}
	}
	return out
}

func (t *term) shown(o Options) bool {
	return t.state == stateReviewed || t.state == stateUnreviewed && o.Unreviewed
}

// sentences says a relation of the term from. When it leads to a supertype, it is said of those named terms that are of that kind: a model
// that reads "ride" need not know what a booking is.
func (g *Graph) sentences(r relation, from string, names []string, o Options) []string {
	var ends []string
	for _, n := range names {
		if n != from && slices.Contains(g.terms[n].kinds, r.to) && g.terms[n].shown(o) {
			ends = append(ends, n)
		}
	}
	if len(ends) == 0 {
		if !g.terms[r.to].shown(o) {
			return nil
		}
		ends = []string{r.to}
	}
	out := make([]string, len(ends))
	for i, to := range ends {
		out[i] = strings.NewReplacer("{"+r.from+"}", from, "{"+r.to+"}", to).Replace(r.sentence)
	}
	return out
}

// Neighbours returns the names of the terms that at most depth relations lead to from the named one, in either direction, the nearest first
// and without the term itself.
func (g *Graph) Neighbours(name string, depth int) ([]string, error) {
	if !g.Has(name) {
		return nil, fmt.Errorf("%w: %q", ErrUnknown, name)
	}
	found, ring := []string{name}, []string{name}
	for ; depth > 0 && len(ring) > 0; depth-- {
		var next []string
		for _, n := range ring {
			for _, m := range g.terms[n].near {
				if !slices.Contains(found, m) && !slices.Contains(next, m) {
					next = append(next, m)
				}
			}
		}
		slices.Sort(next)
		found, ring = append(found, next...), next
	}
	return found[1:], nil
}
