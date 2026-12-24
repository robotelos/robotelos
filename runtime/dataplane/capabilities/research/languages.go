// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/cldr"
)

// The words around days and times, from the Unicode CLDR (package cldr), ready to be looked for in all languages at once.

// language is a locale of the CLDR.
type language struct {
	cldr.Locale
	between  map[string]bool
	weekdays [7][]string
}

// wordKind says what a word stands for.
type wordKind byte

const (
	monthName  wordKind = iota
	clockWord           // 15 Uhr
	hourWord            // 3 h
	minuteWord          // 30分
	amWord
	pmWord
	atWord // um 9
)

// word is what a word means in one language.
type word struct {
	lang   int // in languages()
	kind   wordKind
	month  time.Month
	dotted bool   // a month that is written with a dot: "set." is September and "set" is not
	as     []rune // as the language writes it
}

// words is a tree of words by their letters, in lower case.
type words struct {
	next map[rune]*words
	here []word
}

func (n *words) add(letters []rune, w word) {
	for _, r := range letters {
		if n.next == nil {
			n.next = map[rune]*words{}
		}
		child := n.next[r]
		if child == nil {
			child = &words{}
			n.next[r] = child
		}
		n = child
	}
	n.here = append(n.here, w)
}

// lexicon is the words of every language. ending holds them from their last letter to their first, to find those that end at a place.
type lexicon struct {
	languages        []language
	starting, ending words
	weekday          map[string]bool // the names of the weekdays in any language, also the short ones
	at               map[string]bool // the words before a time, where the language has only one
	dotAt            map[string]bool // whether every language with this word before a time writes its minutes after a dot
}

var lexiconOf = sync.OnceValue(func() *lexicon {
	x := &lexicon{weekday: map[string]bool{}, at: map[string]bool{}, dotAt: map[string]bool{}}
	months := monthsByLanguage()
	for i, l := range cldr.Locales() {
		lang := language{Locale: l, between: map[string]bool{}}
		for _, w := range l.Between {
			lang.between[plainText(w)] = true
		}
		for d, names := range l.Weekdays {
			for _, name := range names {
				lang.weekdays[d] = append(lang.weekdays[d], plainText(name))
				x.weekday[bareName(name)] = true
			}
		}
		for _, name := range l.ShortWeekdays {
			x.weekday[bareName(name)] = true
		}
		for name, m := range monthsOf(l, months) {
			x.add([]rune(name), word{lang: i, kind: monthName, month: m.month, dotted: m.dotted})
		}
		for _, list := range []struct {
			kind  wordKind
			words []string
		}{{clockWord, l.Clock}, {hourWord, l.Hour}, {minuteWord, l.Minute}, {amWord, forms(l.AM)}, {pmWord, forms(l.PM)}, {atWord, l.At}} {
			for _, w := range list.words {
				w = evenText(w)
				x.add(lowerRunes([]rune(w)), word{lang: i, kind: list.kind, as: []rune(w)})
			}
		}
		for _, w := range l.At {
			w = plainText(w)
			all, known := x.dotAt[w]
			x.dotAt[w] = l.DotClock && (all || !known)
		}
		if len(l.At) == 1 {
			x.at[plainText(l.At[0])] = true
		}
		x.languages = append(x.languages, lang)
	}
	return x
})

func languages() []language { return lexiconOf().languages }

func (x *lexicon) add(letters []rune, w word) {
	x.starting.add(letters, w)
	back := slices.Clone(letters)
	slices.Reverse(back)
	x.ending.add(back, w)
}

// namedMonth is a name of a month; dotted says that it is only written with a dot.
type namedMonth struct {
	month  time.Month
	dotted bool
}

func bareName(name string) string {
	return string(lowerRunes([]rune(strings.TrimSuffix(evenText(name), "."))))
}

// monthNames are the names of the months of one locale, in lower case and without their dot.
func monthNames(l cldr.Locale) map[string]namedMonth {
	out := map[string]namedMonth{}
	for i, names := range l.Months {
		for _, name := range names {
			key, dotted := bareName(name), strings.HasSuffix(name, ".")
			if known, ok := out[key]; ok {
				dotted = dotted && known.dotted
			}
			out[key] = namedMonth{time.Month(i + 1), dotted}
		}
	}
	return out
}

func base(tag string) string { b, _, _ := strings.Cut(tag, "-"); return b }

// monthsByLanguage are the names of the months in all regions of a language, but for those that mean two months in two of them.
func monthsByLanguage() map[string]map[string]namedMonth {
	out := map[string]map[string]namedMonth{}
	for _, l := range cldr.Locales() {
		for name, m := range monthNames(l) {
			for _, tag := range l.Tags {
				names := out[base(tag)]
				if names == nil {
					names = map[string]namedMonth{}
					out[base(tag)] = names
				}
				if known, ok := names[name]; ok && known.month != m.month {
					m.month = 0
				} else if ok {
					m.dotted = m.dotted && known.dotted
				}
				names[name] = m
			}
		}
	}
	return out
}

// monthsOf are the names of the months in l, with those of the other regions of its language: "Sept" is read in "Sept 9" too, though
// only the regions that write "9 Sept" list it.
func monthsOf(l cldr.Locale, all map[string]map[string]namedMonth) map[string]namedMonth {
	out := monthNames(l)
	for _, tag := range l.Tags {
		for name, m := range all[base(tag)] {
			if _, ok := out[name]; !ok && m.month != 0 {
				out[name] = m
			}
		}
	}
	return out
}

// forms are the ways a half of the day is written: "am" also as "a.m." and "a. m.", "a. m." also as "a.m.". A name with one dot keeps it,
// and one letter of the Latin script is no name.
func forms(names []string) []string {
	var out []string
	for _, name := range names {
		letters := strings.NewReplacer(".", "", " ", "").Replace(name)
		if utf8.RuneCountInString(letters) == 1 {
			if r, _ := utf8.DecodeRuneInString(letters); unicode.Is(unicode.Latin, r) {
				continue
			}
		}
		out = append(out, name, strings.ReplaceAll(name, " ", ""))
		if letters == name && len(name) == 2 {
			out = append(out, name[:1]+"."+name[1:]+".", name[:1]+". "+name[1:]+".")
		}
	}
	return out
}

// lowerRunes is t in lower case, letter by letter, so that a place in one is the same place in the other.
func lowerRunes(t []rune) []rune {
	out := make([]rune, len(t))
	for i, r := range t {
		out[i] = unicode.ToLower(r)
	}
	return out
}

// found is a word at its place in a text.
type found struct {
	word
	from, to int
}

// find finds the words of the kinds that start at from (forward) or end at it, the longest of each language and kind. Whether a word may
// start (or end) at from itself is the caller's to say.
func (x *lexicon) find(t text, from int, forward bool, kinds ...wordKind) []found {
	var out []found
	n, i, months := &x.starting, from, slices.Contains(kinds, monthName)
	if !forward {
		n = &x.ending
	}
	for {
		if forward && i >= len(t.low) || !forward && i == 0 {
			return out
		}
		r := t.low[max(i-1, 0)]
		if forward {
			r = t.low[i]
		}
		if n = n.next[r]; n == nil {
			return out
		}
		if forward {
			i++
		} else {
			i--
		}
		start, end := min(from, i), max(from, i)
		if len(n.here) == 0 || forward && !t.ends(end, months) || !forward && !t.edge(start, true) {
			continue
		}
		for _, w := range n.here {
			if !slices.Contains(kinds, w.kind) {
				continue
			}
			f := found{word: w, from: start, to: end}
			if at := slices.IndexFunc(out, func(o found) bool { return o.lang == w.lang && o.kind == w.kind }); at >= 0 {
				out[at] = f
			} else {
				out = append(out, f)
			}
		}
	}
}
