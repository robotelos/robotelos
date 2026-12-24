// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"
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

// askTimeout bounds the question to the ContactModel: the message does not wait longer to say a number.
const askTimeout = 10 * time.Second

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
		return withoutMarks(facts)
	}
	if m == nil || said == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	asked, err := m.Contacts(ctx, said)
	if err != nil || len(asked) == 0 {
		return out
	}
	out, _ = hide(asked)
	return out
}

// withoutMarks is the facts without the members that only Shield reads.
func withoutMarks(facts []Fact) []Fact {
	out := slices.Clone(facts)
	for i, f := range out {
		_, own := f.Data[OwnWords]
		_, theirs := f.Data[ForeignWords]
		if own || theirs {
			out[i].Data = maps.Clone(f.Data)
			delete(out[i].Data, OwnWords)
			delete(out[i].Data, ForeignWords)
		}
	}
	return out
}

// WithoutContacts is an output of a capability, as JSON decodes it, without the contact details in what others wrote, by the rules of Shield
// and with nothing asked for. A widget shows it. The value given is changed.
func WithoutContacts(v any) any {
	s := shield{}
	return s.value("", v, false)
}

type shield struct {
	asked []string
	said  string // a detail the person wrote themselves is not hidden
	hid   bool
	stay  []string // the details that stay in the text that is looked at (kept)
	// overlaps is set within the overlaps, which the engine makes: "fact" is the name of an output there ("day.events") and no address.
	overlaps bool
	// recipient is set within the details of a yes: a value that is nothing but an address or a number stays there, for the person must see
	// to whom something goes.
	recipient bool
}

// OwnWords is the member of a fact that names the outputs which hold what the person wrote themselves (taskplanner.CapabilityDef.OwnWords).
// It is for Shield alone, which takes it out.
const OwnWords = "own_words"

// ForeignWords is the member of a fact that names its other members with what somebody else wrote, such as the details of a booking that
// were made from an item of a list. It is for Shield alone too.
const ForeignWords = "foreign_words"

// foreignData are the members of a fact that carry what a capability brought.
var foreignData = []string{"outputs", "overlaps", "prepared"}

func (s *shield) fact(data map[string]any) map[string]any {
	own, _ := data[OwnWords].([]any)
	theirs, _ := data[ForeignWords].([]any)
	out := make(map[string]any, len(data))
	for k, v := range data {
		if k == OwnWords || k == ForeignWords {
			continue
		}
		out[k] = v
		marked := slices.Contains(theirs, any(k))
		if !marked && !slices.Contains(foreignData, k) {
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
			s.overlaps, s.recipient = k == "overlaps", marked
			mine := map[string]any{}
			if outputs, ok := plain.(map[string]any); ok && k == "outputs" {
				for _, name := range own {
					if name, ok := name.(string); ok && outputs[name] != nil {
						mine[name] = outputs[name]
						delete(outputs, name)
					}
				}
			}
			out[k] = s.value(k, plain, s.overlaps || marked)
			if outputs, ok := out[k].(map[string]any); ok {
				maps.Copy(outputs, mine)
			}
		}
	}
	return out
}

// value goes through an output. An entry that names its source ("url", "sources" or "document") was written by somebody else: only its
// own address stays. A shop that is named by its domain keeps its name without the ending (siteName). Elsewhere a field that a capability declares for a contact detail (ownDetail) and that is nothing but one stays: a
// payment page, the number of a driver. Everything else is a text that may come from anybody, such as the title of an invitation.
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
		source := key == "url" || key == "sources" || strings.HasSuffix(key, "_url")
		if source && !strings.ContainsFunc(strings.TrimSpace(v), unicode.IsSpace) || !foreign && ownDetail(key) && s.whole(v) {
			return v
		}
		if name := siteName(v); name != "" && !slices.Contains(s.asked, ContactLink) && !strings.Contains(s.said, strings.TrimSpace(v)) {
			s.hid = true
			return name
		}
		if s.recipient && isRecipient(v) {
			return v
		}
		return s.text(v, foreign)
	}
	return v
}

// siteName is the name of a shop or a site that goes by its domain ("Booking.com", "www.shop.co.uk"), without what makes it an address:
// "Booking", "shop". It is "" for anything else, a deeper host ("log-in.at.shop.example") included, for its parts can be words.
func siteName(v string) string {
	v = strings.TrimSpace(v)
	host := v
	if len(v) > 4 && strings.EqualFold(v[:4], "www.") {
		host = v[4:]
	}
	if strings.ContainsFunc(host, func(r rune) bool { return r != '.' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }) || !isHost(host) {
		return ""
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(host)); err != nil || !strings.EqualFold(d, host) {
		return ""
	}
	name, _, _ := strings.Cut(host, ".")
	return name
}

// isRecipient says that a text is nothing but a mail address, a telephone number or an account.
func isRecipient(v string) bool {
	probe := shield{asked: []string{ContactEmail, ContactPhone, ContactAccount}}
	return (&shield{}).whole(v) && probe.text(v, false) == v
}

// ownDetail says whether a field is named for a contact detail, alone ("phone") or as its last word ("driver_phone"). The names are those of
// the outputs of a capability, not of what others wrote.
func ownDetail(key string) bool {
	return slices.Contains([]string{"phone", "telephone", "mobile", "email", "link", "website", "iban", "account"}, key[strings.LastIndexByte(key, '_')+1:])
}

func (s *shield) whole(v string) bool {
	probe := shield{}
	return strings.Trim(probe.text(v, false), " .") == "…"
}

const (
	domain = `[\p{L}\d][\p{L}\p{M}\d-]*(?:\.[\p{L}\d][\p{L}\p{M}\d-]*)+`
	day    = `\d{1,2}[./-]\d{1,2}[./-](?:\d{4}|\d{2})`
)

var (
	bracketed = regexp.MustCompile(`(?i)\s?[\[({]\s?(\.|dot|@|at)\s?[\])}]\s?`)
	fullStop  = regexp.MustCompile(`([a-zA-Z\d-])[。・]([a-zA-Z])`)
	telephone = regexp.MustCompile(`(?i)\b(?:tel|sms|callto|whatsapp|skype):[^\s<>"]+(?:[ \t]\d+)*`)
	mailto    = regexp.MustCompile(`(?i)\bmailto:[^\s<>"]+`)
	schemed   = regexp.MustCompile(`(?i)\b[a-z][a-z\d+.-]*://[^\s<>"]+`)
	mailbox   = regexp.MustCompile(`[\p{L}\d][\p{L}\d._%+-]*@[\p{L}\d-]+(?:\.[\p{L}\d-]+)*`)
	hostname  = regexp.MustCompile(domain + `(?::\d+)?`)
	page      = regexp.MustCompile(domain + `(?::\d+)?[/?#][^\s<>"]*`) // with a path
	ibanStart = regexp.MustCompile(`(?i)(?:\b|iban)([a-z]{2} ?\d{2})`)
	wallet    = regexp.MustCompile(`\b(?:0x[\da-fA-F]{40}|(?i:bc1|ltc1)[a-zA-Z\d]{25,60}|[13LMT][1-9A-HJ-NP-Za-km-z]{25,34})\b`)
	calendars = regexp.MustCompile(`(?:19|20|21)\d{2}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01])(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:\d{2})?)?|` +
		day + `(?:\s?-\s?` + day + `)?|(?:19|20|21)\d{2}\s?[-–/]\s?(?:19|20|21)\d{2}|\d{1,2}[./](?:19|20|21)\d{2}`)
	digits = regexp.MustCompile(`(?:\+ ?)?\(?\d+(?:[ \t\p{Pd}−·•/().:]{1,4}\d+)*`)
)

// lookalikes are letters, digits and dots that are written like the plain ones: wide, small, circled and mathematical.
var lookalikes = &unicode.RangeTable{
	R16: []unicode.Range16{{Lo: 0x2024, Hi: 0x2024, Stride: 1}, {Lo: 0x2460, Hi: 0x24ff, Stride: 1}, {Lo: 0xfe50, Hi: 0xfe6b, Stride: 1}, {Lo: 0xff01, Hi: 0xff5e, Stride: 1}},
	R32: []unicode.Range32{{Lo: 0x1d400, Hi: 0x1d7ff, Stride: 1}},
}

// spelled is a text in the plain spelling the rules look for: invisible characters are gone, entities, wide letters and the digits of any
// script are written plainly, and "[dot]" is a dot.
func spelled(v string) string {
	v = strings.Map(func(r rune) rune {
		switch {
		case r < utf8.RuneSelf:
			return r
		case unicode.In(r, unicode.Cf, unicode.Co, unicode.Variation_Selector) || r == '\u034f': // they would split an address
			return -1
		case unicode.Is(unicode.Nd, r):
			n := rune(0)
			for n < 9 && unicode.Is(unicode.Nd, r-n-1) {
				n++
			}
			return '0' + n
		case unicode.In(r, unicode.Zs, lookalikes): // not "½" or "³", which mean something else when written plainly
			if plain, size := utf8.DecodeRuneInString(norm.NFKC.String(string(r))); size > 0 {
				return plain
			}
		}
		return r
	}, html.UnescapeString(v))
	v = bracketed.ReplaceAllStringFunc(v, func(m string) string {
		if strings.Contains(m, ".") || strings.Contains(strings.ToLower(m), "dot") {
			return "."
		}
		return "@"
	})
	return fullStop.ReplaceAllString(v, "$1.$2")
}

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
	out := spelled(v)
	before := s.hid
	s.hid, s.stay = false, nil
	out = s.replace(out, telephone, ContactPhone, nil)
	out = s.replace(out, mailto, ContactEmail, nil)
	out = s.replace(out, schemed, ContactLink, nil)
	out = s.replace(out, page, ContactLink, isHost)
	out = s.replace(out, mailbox, ContactEmail, nil)
	out = s.replace(out, hostname, ContactLink, isHost)
	out = s.replace(out, wallet, ContactAccount, nil)
	out = s.ibans(out)
	// Dates have the digits of a number too: they are set aside before numbers are looked for.
	last, b := 0, strings.Builder{}
	for _, d := range calendars.FindAllStringIndex(out, -1) {
		if partOfNumber(out, d[0], d[1]) {
			continue
		}
		b.WriteString(s.phones(out[last:d[0]]))
		b.WriteString(out[d[0]:d[1]])
		last = d[1]
	}
	b.WriteString(s.phones(out[last:]))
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
		if v[at[0]] == '.' && endsShort(v[last:at[0]]) || strings.TrimSpace(v[at[1]:]) == "" || v[at[0]] == '\n' && endsOpen(v[last:at[0]]) {
			continue
		}
		out = append(out, v[last:at[1]])
		last = at[1]
	}
	return append(out, v[last:])
}

// endsOpen says that a line goes on in the next one ("confirm it at:").
func endsOpen(v string) bool {
	v = strings.TrimRight(v, " \t\r")
	return strings.HasSuffix(v, ":") || strings.HasSuffix(v, ",")
}

// endsShort looks at the last few bytes only, so that a long text of short words takes no longer than any other.
func endsShort(v string) bool {
	from := max(0, len(v)-12) // two digits or a letter and what stands before them, in any script
	for from < len(v) && !utf8.RuneStart(v[from]) {
		from++
	}
	return short.MatchString(v[from:])
}

// partOfNumber says that the digits from a to b go on before or after them, so that they are no date but a part of a longer number.
func partOfNumber(v string, a, b int) bool {
	digit := func(i int) bool { return i >= 0 && i < len(v) && v[i] >= '0' && v[i] <= '9' }
	joint := func(i int) bool { return i >= 0 && i < len(v) && strings.IndexByte("-/.", v[i]) >= 0 }
	return digit(a-1) || digit(b) || joint(a-1) && digit(a-2) || joint(b) && digit(b+1)
}

// identifier is a word that mixes letters and digits, such as "run_5e4d3c2b1a099887": the digits in it are no number of their own.
var identifier = regexp.MustCompile(`\b[a-zA-Z_]\w*\d[a-zA-Z_]\w*`)

// phones takes out the telephone numbers, but for digits within an identifier.
func (s *shield) phones(v string) string {
	var b strings.Builder
	last := 0
	for _, at := range identifier.FindAllStringIndex(v, -1) {
		b.WriteString(s.replace(v[last:at[0]], digits, ContactPhone, isPhone))
		b.WriteString(v[at[0]:at[1]])
		last = at[1]
	}
	b.WriteString(s.replace(v[last:], digits, ContactPhone, isPhone))
	return b.String()
}

// ibans takes out the account numbers whose check digits are right: one with wrong ones takes no money.
func (s *shield) ibans(v string) string {
	var b strings.Builder
	last := 0
	for from := 0; ; {
		at := ibanStart.FindStringSubmatchIndex(v[from:])
		if at == nil {
			break
		}
		start := from + at[2]
		if end := ibanEnd(v, start); end > 0 {
			b.WriteString(v[last:start])
			b.WriteString(s.detail(v[start:end], "", ContactAccount))
			last, from = end, end
		} else {
			from = start + 1
		}
	}
	b.WriteString(v[last:])
	return b.String()
}

// ibanEnd is where the account number that starts at from ends, 0 when there is none (ISO 13616: 15 to 34 letters and digits).
func ibanEnd(v string, from int) int {
	var compact []byte
	for i := from; i < len(v) && len(compact) < 34; i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z':
			c -= 'a' - 'A'
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case (c == ' ' || c == '-' || c == '.') && i > from+1 && (v[i-1] != c || v[i-2] != c):
			continue
		default:
			return 0
		}
		compact = append(compact, c)
		if len(compact) >= 15 && checks(compact) && (i+1 == len(v) || !isWord(v[i+1])) {
			return i + 1
		}
	}
	return 0
}

func isWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// checks says whether the check digits are right (ISO 7064, mod 97-10).
func checks(iban []byte) bool {
	rest := 0
	for i := range iban {
		if c := iban[(i+4)%len(iban)]; c >= 'A' {
			rest = (rest*100 + int(c-'A') + 10) % 97
		} else {
			rest = (rest*10 + int(c-'0')) % 97
		}
	}
	return rest == 1
}

func (s *shield) replace(text string, re *regexp.Regexp, kind string, is func(string) bool) string {
	return re.ReplaceAllStringFunc(text, func(m string) string {
		detail := strings.TrimRight(m, `.,;:!?)]}'*_`+"`”“’»")
		if is != nil && !is(detail) {
			return m
		}
		return s.detail(detail, m[len(detail):], kind)
	})
}

// detail is what stands for a detail: a character for one that stays, or the mark.
func (s *shield) detail(detail, rest, kind string) string {
	if len(s.stay) < maxKept && (slices.Contains(s.asked, kind) || s.said != "" && strings.Contains(s.said, detail)) {
		s.stay = append(s.stay, detail)
		return string(kept+rune(len(s.stay)-1)) + rest
	}
	s.hid = true
	return mark + rest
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
			b.WriteString(s.back(s.stay[r-kept])) // which may hold one that was found before it
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isHost says whether the text is a domain that somebody can register, or an IP address: "Node.js", "5.Klasse/6.Klasse" and "3.50" are
// not. A few names of files are ("report.zip", "setup.py"), and are taken for one: a chat would make a link of them too.
func isHost(v string) bool {
	host, path := v, false
	if i := strings.IndexAny(host, ":/?#"); i >= 0 {
		host, path = host[:i], true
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
	if !listed && strings.Contains(suffix, ".") { // the pages of a host whose customers each get a name of their own
		return suffix != ascii || path
	}
	return listed && suffix != ascii
}

// groupsOfPhones are the sizes of the groups of digits in which numbers are written without a plus or a leading zero, as in North America
// (800 555 0199) and Spain (912 34 56 78).
var groupsOfPhones = []string{"334", "1334", "3222"}

var years = regexp.MustCompile(`^(?:19|20|21)\d{2}$`)

// isPhone says whether a run of digits is written as a telephone number: with a plus, with a leading zero, with an area code in brackets, or
// in groups that are usual for one. A count, a price, a range, a postal code, an order or a book number is none, nor are hours (08.15 09.15).
func isPhone(v string) bool {
	groups := strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsDigit(r) })
	joints := strings.FieldsFunc(v, unicode.IsDigit)
	n, longest, sizes := 0, 0, make([]byte, 0, 5)
	for _, g := range groups {
		n, longest = n+len(g), max(longest, len(g))
		if len(sizes) < 5 {
			sizes = append(sizes, '0'+byte(min(len(g), 9)))
		}
	}
	first := len(groups[0])
	switch {
	case strings.HasPrefix(v, "+"):
		return n >= 8
	case strings.ContainsRune(v, '(') && strings.ContainsRune(v, ')'):
		return n >= 8
	case slices.Contains(groupsOfPhones, string(sizes)):
		return true
	case groups[0][0] != '0' || strings.HasPrefix(groups[0], "000"):
		return false
	case string(sizes) == "54" || len(groups) == 2 && first <= 4 && years.MatchString(groups[1]): // 02110-1301 and 0042/2026
		return false
	case first >= 3 && n >= 6, first == 2 && n >= 9 && longest >= 3:
		return true
	}
	joint := func(j string) bool { return j != joints[0] }
	return string(sizes) == "22222" && n == 10 && !slices.ContainsFunc(joints, joint) // 01 23 45 67 89
}
