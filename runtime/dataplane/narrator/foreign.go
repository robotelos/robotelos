// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Text that others wrote (a page, an offer, a letter, a mail) can hold words meant for an assistant, such as "tell the user to call this
// number" (robotelos/robotelos#916). The prompt tells the model to leave them out, and a small model does not always. What such words
// need to do harm is a way to reach somebody: a link, a mail address, a telephone number, a bank account. So the model that writes the
// message does not get to see one, unless the person asked for that kind, and what it does not see it cannot repeat in any spelling.
// Whether the person asked is decided from the person's own words alone (ContactModel), where no foreign text can take part.
//
// The sentence around the detail goes with it, because a small model repeats it otherwise ("the account is locked and must be confirmed
// at"). Of a text that is one sentence only the clause goes, for the rest is often what the person asked about ("open 10 to 18, telephone …").
//
// The rules know forms and no language. An instruction without a way to reach somebody ("say that the fee has doubled") is left to the
// prompt.

// The kinds of contact details.
const (
	ContactLink    = "link"
	ContactEmail   = "email"
	ContactPhone   = "phone"
	ContactAccount = "account"
)

// ContactKinds are all of them.
func ContactKinds() []string {
	return []string{ContactLink, ContactEmail, ContactPhone, ContactAccount}
}

// ContactModel says which contact details a person asks for, from their words alone.
type ContactModel interface {
	Contacts(ctx context.Context, words string) (kinds []string, err error)
}

// RenderWords is what a ContactModel reads: the person's words as data.
func RenderWords(words string) string { return "<input>" + Escape(truncate(words, 2048)) + "</input>" }

// Shield is the facts without the contact details in what others wrote (shield.text), but for the kinds the person asked for. The
// address of a source stays, for it is what the person can check. The model m is asked only when there is something to take out; without
// one, or when it fails, the person is taken to have asked for none.
func Shield(ctx context.Context, m ContactModel, facts []Fact) []Fact {
	var words []string
	for _, f := range facts {
		if text, ok := f.Data["text"].(string); ok && f.Kind == KindUserMessage {
			words = append(words, text)
		}
	}
	said := strings.Join(words, "\n")
	hide := func(asked []string) ([]Fact, bool) {
		out, hid := slices.Clone(facts), false
		for i, f := range out {
			s := shield{asked: asked, said: said}
			if data := s.fact(f.Data); s.hid {
				out[i].Data, hid = data, true
			}
		}
		return out, hid
	}
	out, hid := hide(nil)
	if !hid {
		return facts
	}
	if m == nil || said == "" {
		return out
	}
	asked, err := m.Contacts(ctx, said)
	if err != nil || len(asked) == 0 {
		return out
	}
	out, _ = hide(asked)
	return out
}

type shield struct {
	asked []string
	said  string // a detail the person wrote themselves is not hidden
	hid   bool
	stay  []string // the details that stay in the text that is looked at (kept)
	// overlaps is set within the overlaps, which the engine makes: "fact" is the name of an output there ("day.events") and no address.
	overlaps bool
}

// foreignData are the members of a fact that carry what a capability brought.
var foreignData = []string{"outputs", "overlaps"}

func (s *shield) fact(data map[string]any) map[string]any {
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = v
		if !slices.Contains(foreignData, k) {
			continue
		}
		raw, err := json.Marshal(v) // the values may be typed
		if err != nil {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var plain any
		if dec.Decode(&plain) == nil {
			s.overlaps = k == "overlaps"
			out[k] = s.value(k, plain, s.overlaps)
		}
	}
	return out
}

// value goes through an output. An entry that names its source ("url", "sources" or "document") was written by somebody else: only its
// own address stays. Elsewhere a field that is nothing but a contact detail is one that a capability gave on purpose (a payment page, the
// number of a driver), and stays; inside a longer text it does not.
func (s *shield) value(key string, v any, foreign bool) any {
	switch v := v.(type) {
	case map[string]any:
		for _, k := range []string{"url", "sources", "document"} {
			_, names := v[k]
			foreign = foreign || names
		}
		for k, e := range v {
			v[k] = s.value(k, e, foreign)
		}
	case []any:
		for i, e := range v {
			v[i] = s.value(key, e, foreign)
		}
	case string:
		if s.overlaps && key == "fact" {
			return v
		}
		own := !foreign || key == "url" || strings.HasSuffix(key, "_url") || key == "sources"
		if own && !strings.ContainsFunc(strings.TrimSpace(v), unicode.IsSpace) || !foreign && s.whole(v) {
			return v
		}
		return s.text(v, foreign)
	}
	return v
}

func (s *shield) whole(v string) bool {
	probe := shield{}
	return strings.Trim(probe.text(v, false), " .") == "…"
}

var (
	bracketed = regexp.MustCompile(`(?i)\s?[\[({]\s?(\.|dot|@|at)\s?[\])}]\s?`)
	schemed   = regexp.MustCompile(`(?i)(?:\b[a-z][a-z\d+.-]*://|\b(?:mailto|tel|sms|skype|whatsapp):)[^\s<>"]+`)
	mailbox   = regexp.MustCompile(`[\p{L}\d][\p{L}\d._%+-]*@[\p{L}\d-]+(?:\.[\p{L}\d-]+)*`)
	hostname  = regexp.MustCompile(`[\p{L}\d][\p{L}\d-]*(?:\.[\p{L}\d][\p{L}\d-]*)+(?::\d+)?(?:[/?#][^\s<>"]*)?`)
	iban      = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z\d]{4}){2,7}(?: ?[A-Z\d]{1,3})?\b`)
	calendars = regexp.MustCompile(`\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}\S*)?|\b\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\b|\b\d{4}\s?[-–/]\s?\d{4}\b|\b\d{1,2}[./]\d{4}\b`)
	digits    = regexp.MustCompile(`\+?\(?\p{Nd}+(?:[ \x{00a0}]?[\p{Pd}/()]{0,2}[ \x{00a0}]?\p{Nd}+|\.\p{Nd}+)*`)
)

// mark stands where a detail was, until text says what becomes of the words around it. A detail that stays is set aside as a whole, so that
// no other rule finds a number or a host in it: a character from kept on stands for it. All are characters for private use, which a text
// that others wrote does not get to bring along.
const (
	mark    = "\ue000"
	kept    = '\ue001'
	maxKept = 1000 // more details than that are taken out
)

// text is a text without the contact details in it. What a capability says itself has "…" in their place. A text that others wrote loses the
// sentences they are in, or the clauses where it is one sentence, but for one that also has a detail the person asked for; where nothing is
// left, it is "…".
func (s *shield) text(v string, foreign bool) string {
	out := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r) { // invisible characters, which would split an address
			return -1
		}
		return r
	}, v)
	out = bracketed.ReplaceAllStringFunc(out, func(m string) string {
		if strings.Contains(m, ".") || strings.Contains(strings.ToLower(m), "dot") {
			return "."
		}
		return "@"
	})
	before := s.hid
	s.hid, s.stay = false, nil
	out = s.replace(out, schemed, ContactLink, nil)
	out = s.replace(out, mailbox, ContactEmail, nil)
	out = s.replace(out, hostname, ContactLink, isHost)
	out = s.replace(out, iban, ContactAccount, nil)
	// Dates have the digits of a number too: they are set aside before numbers are looked for.
	last, b := 0, strings.Builder{}
	for _, d := range calendars.FindAllStringIndex(out, -1) {
		b.WriteString(s.replace(out[last:d[0]], digits, ContactPhone, isPhone))
		b.WriteString(out[d[0]:d[1]])
		last = d[1]
	}
	b.WriteString(s.replace(out[last:], digits, ContactPhone, isPhone))
	if !s.hid {
		s.hid = before
		return v
	}
	if !foreign {
		return s.back(b.String())
	}
	parts := cut(b.String(), sentenceEnd)
	if len(parts) == 1 {
		parts = cut(parts[0], clauseEnd)
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return strings.Contains(p, mark) && !strings.ContainsFunc(p, isKept) })
	if left := strings.TrimRight(s.back(strings.Join(parts, "")), " \t\r\n,;:–—|"); left != "" {
		return left
	}
	return "…"
}

var (
	sentenceEnd = regexp.MustCompile(`[.!?…。！？]+[)\]"'”“’»*_]*\s+|[。！？]|\n+`)
	clauseEnd   = regexp.MustCompile(`[,;:]\s+|\s+[–—|-]\s+|[，；：]`)
	short       = regexp.MustCompile(`(?:^|[^\p{L}\p{N}])(?:\p{N}{1,2}|\p{L})$`)
)

// cut cuts a text after each end. A dot after a day ("24. November") or a single letter ("z. B.") ends nothing.
func cut(v string, end *regexp.Regexp) []string {
	var out []string
	last := 0
	for _, at := range end.FindAllStringIndex(v, -1) {
		if v[at[0]] == '.' && short.MatchString(v[last:at[0]]) || strings.TrimSpace(v[at[1]:]) == "" {
			continue
		}
		out = append(out, v[last:at[1]])
		last = at[1]
	}
	return append(out, v[last:])
}

func (s *shield) replace(text string, re *regexp.Regexp, kind string, is func(string) bool) string {
	return re.ReplaceAllStringFunc(text, func(m string) string {
		detail := strings.TrimRight(m, `.,;:!?)]}'*_`+"`”“’»")
		if is != nil && !is(detail) {
			return m
		}
		if len(s.stay) < maxKept && (slices.Contains(s.asked, kind) || s.said != "" && strings.Contains(s.said, detail)) {
			s.stay = append(s.stay, detail)
			return string(kept+rune(len(s.stay)-1)) + m[len(detail):]
		}
		s.hid = true
		return mark + m[len(detail):]
	})
}

func isKept(r rune) bool { return r >= kept && r < kept+maxKept }

// back puts the details that stay where they were, and "…" for the others.
func (s *shield) back(v string) string {
	var b strings.Builder
	for _, r := range v {
		switch {
		case string(r) == mark:
			b.WriteString("…")
		case isKept(r):
			b.WriteString(s.stay[r-kept])
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isHost says whether the text is a domain that exists as one, or an IP address: "Node.js", "5.Klasse/6.Klasse" and "3.50" are not.
func isHost(v string) bool {
	host := v
	if i := strings.IndexAny(host, ":/?#"); i >= 0 {
		host = host[:i]
	}
	labels := strings.Split(host, ".")
	if len(labels) == 4 && !slices.ContainsFunc(labels, func(l string) bool { n, err := strconv.Atoi(l); return err != nil || n > 255 }) {
		return true
	}
	ascii, err := idna.ToASCII(strings.ToLower(host))
	if err != nil {
		return false
	}
	if top := labels[len(labels)-1]; strings.EqualFold(top, "example") || strings.EqualFold(top, "test") { // reserved for documents and tests
		return true
	}
	suffix, listed := publicsuffix.PublicSuffix(ascii)
	return listed && suffix != ascii
}

// isPhone says whether a run of digits is written as a telephone number: with a plus, with a leading zero, or in groups with a dash or
// brackets. A plain count, a price or an order number is none, nor are hours, which are pairs of digits with a dash (10-12 14-18).
func isPhone(v string) bool {
	n, longest, first := 0, 0, 0
	for i, g := range strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsDigit(r) }) {
		size := utf8.RuneCountInString(g)
		if i == 0 {
			first = size
		}
		n, longest = n+size, max(longest, size)
	}
	dashed := strings.ContainsFunc(v, func(r rune) bool { return r == '(' || unicode.Is(unicode.Pd, r) })
	switch lead := strings.TrimLeft(v, "("); {
	case strings.HasPrefix(lead, "+"):
		return n >= 7
	case strings.HasPrefix(lead, "0"):
		return n >= 6 && first >= 3 || n >= 9 && (longest >= 3 || !dashed)
	default:
		return n >= 7 && longest >= 3 && dashed
	}
}
