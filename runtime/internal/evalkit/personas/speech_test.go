// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personas

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The marks make an inserted string recognisable, so a test can take it out again.
const (
	filler     = "\x01f g\x01"
	correction = "\x01c\x01"
)

func speech() *controlplanev1.PersonaSpeech {
	return &controlplanev1.PersonaSpeech{Fillers: []string{filler}, SelfCorrections: []string{correction}}
}

const long = "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega"

// strip takes the insertions out and says at which offset of the original each one was.
func strip(out string) (orig string, fillers, corrections []int) {
	var b strings.Builder
	for out != "" {
		switch {
		case strings.HasPrefix(out, " "+filler):
			fillers = append(fillers, b.Len())
			out = out[len(filler)+1:]
		case strings.HasPrefix(out, " "+correction):
			corrections = append(corrections, b.Len())
			out = out[len(correction)+1:]
		default:
			b.WriteByte(out[0])
			out = out[1:]
		}
	}
	return b.String(), fillers, corrections
}

// check asserts that only insertions were made, each followed by white space or the end of the text, so that none splits or
// glues a token, none inside a protected run and no correction directly after a protected word.
func check(t *testing.T, text string, entities []string, seed int64) {
	t.Helper()
	out := Apply(text, entities, speech(), seed)
	orig, fillers, corrections := strip(out)
	if orig != text {
		t.Fatalf("seed %d: %q is not %q with insertions", seed, out, text)
	}
	// An insertion brings its own space before it; what follows it is what followed at that offset of the text.
	for _, at := range slices.Concat(fillers, corrections) {
		if next, _ := utf8.DecodeRuneInString(text[at:]); at < len(text) && !unicode.IsSpace(next) {
			t.Fatalf("seed %d: an insertion runs into the token at byte %d: %q", seed, at, out)
		}
	}
	trim := func(w string) string {
		return strings.ToLower(strings.TrimFunc(w, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }))
	}
	held := map[string]bool{}
	for _, e := range entities {
		for w := range strings.FieldsSeq(e) {
			if w = trim(w); w != "" {
				held[w] = true
			}
		}
	}
	offset, prevEnd, prevHeld := 0, 0, false
	for w := range strings.FieldsSeq(text) {
		start := offset + strings.Index(text[offset:], w)
		offset = start + len(w)
		digit := strings.IndexFunc(w, unicode.IsDigit) >= 0
		if trim(w) == "" && !digit {
			continue
		}
		isHeld := digit || held[trim(w)]
		for _, at := range fillers {
			if prevHeld && isHeld && at >= prevEnd && at <= start {
				t.Fatalf("seed %d: filler splits a protected run: %q", seed, out)
			}
		}
		for _, at := range corrections {
			if prevHeld && at >= prevEnd && at <= start {
				t.Fatalf("seed %d: correction after a protected word: %q", seed, out)
			}
		}
		prevEnd, prevHeld = offset, isHeld
	}
}

func TestApplyProtectsValues(t *testing.T) {
	for name, c := range map[string]struct {
		text     string
		entities []string
		whole    string
	}{
		"digits":            {"we are 4 5 people at 19:00 today please", nil, "4 5"},
		"spaced time":       {"come at 19 : 00 if you can manage it", nil, "19 : 00"},
		"punctuation chain": {"call 030 - / - 1234 when you are ready", nil, "030 - / - 1234"},
		"multi word name":   {"the table is for Anna Schmidt and her guests", []string{"Anna Schmidt"}, "Anna Schmidt"},
		"case and commas":   {"hello there, ANNA, schmidt. how are you", []string{"anna Schmidt!"}, "ANNA, schmidt."},
		"two entities":      {"go from New York to Berlin Mitte now", []string{"New York", "Berlin Mitte"}, "Berlin Mitte"},
	} {
		t.Run(name, func(t *testing.T) {
			for seed := range int64(200) {
				check(t, c.text, c.entities, seed)
				if out := Apply(c.text, c.entities, speech(), seed); !strings.Contains(out, c.whole) {
					t.Fatalf("seed %d: %q lost %q", seed, out, c.whole)
				}
			}
		})
	}
}

func TestApplyDensity(t *testing.T) {
	words := strings.Fields(long) // 24 words
	for n, want := range map[int]struct{ fillers, corrections int }{
		1: {0, 0}, 2: {0, 1}, 3: {1, 1}, 8: {1, 1}, 9: {2, 1}, 20: {3, 1}, 21: {3, 2}, 24: {3, 2},
	} {
		_, f, c := strip(Apply(strings.Join(words[:n], " "), nil, speech(), 7))
		if len(f) != want.fillers || len(c) != want.corrections {
			t.Errorf("%d words: %d fillers and %d corrections, want %+v", n, len(f), len(c), want)
		}
	}
	// Only one of the two lists is set.
	_, f, c := strip(Apply(long, nil, &controlplanev1.PersonaSpeech{Fillers: []string{filler}}, 1))
	if len(f) != 3 || len(c) != 0 {
		t.Errorf("fillers only: %d, %d", len(f), len(c))
	}
	_, f, c = strip(Apply(long, nil, &controlplanev1.PersonaSpeech{SelfCorrections: []string{correction}}, 1))
	if len(f) != 0 || len(c) != 2 {
		t.Errorf("corrections only: %d, %d", len(f), len(c))
	}
}

func TestApplySeeds(t *testing.T) {
	s := &controlplanev1.PersonaSpeech{Fillers: []string{"a1", "a2", "a3"}, SelfCorrections: []string{"b1", "b2"}}
	seen := map[string]bool{}
	for seed := range int64(20) {
		out := Apply(long, nil, s, seed)
		if again := Apply(long, nil, s, seed); again != out {
			t.Fatalf("seed %d is not deterministic: %q, %q", seed, out, again)
		}
		seen[out] = true
	}
	if len(seen) < 15 {
		t.Fatalf("20 seeds gave only %d texts", len(seen))
	}
}

func TestApplyKeepsWhitespace(t *testing.T) {
	text := "  one two\n\nthree\tfour   five six\r\nseven eight nine ten  \n"
	for seed := range int64(50) {
		check(t, text, nil, seed)
		if Apply(text, nil, speech(), seed) == text {
			t.Fatalf("seed %d inserted nothing", seed)
		}
	}
}

func TestApplyWithoutWordsToInsert(t *testing.T) {
	text := "  " + long + "\n"
	for name, s := range map[string]*controlplanev1.PersonaSpeech{
		"nil":   nil,
		"empty": {},
		"other": {Style: "hesitant", PauseMs: 300, Rate: 1},
		"blank": {Fillers: []string{"", " "}, SelfCorrections: []string{""}},
	} {
		if got := Apply(text, nil, s, 3); got != text {
			t.Errorf("%s: %q", name, got)
		}
	}
	// style, pause_ms and rate change nothing about the insertions either.
	with := speech()
	with.Style, with.PauseMs, with.Rate = "x", 100, 0.9
	if Apply(long, nil, with, 3) != Apply(long, nil, speech(), 3) {
		t.Error("style, pause_ms or rate changed the text")
	}
	if !slices.Equal(with.Fillers, []string{filler}) {
		t.Error("the speech was changed")
	}
}

func FuzzApply(f *testing.F) {
	f.Add("come at 19 : 00 for Anna Schmidt , please", "Anna Schmidt", int64(1))
	f.Add(" a\n1 - 2\tb  ", "b", int64(2))
	f.Add(long, "beta gamma", int64(3))
	f.Fuzz(func(t *testing.T, text, entity string, seed int64) {
		if strings.Contains(text, "\x01") {
			t.Skip()
		}
		check(t, text, []string{entity}, seed)
	})
}
