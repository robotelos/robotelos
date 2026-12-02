// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package page is the one way every list of the Control API is paged and ordered (Google AIP-158 and AIP-132). A
// request carries page_size, page_token and order_by; the response carries next_page_token and, for the lists of
// authored resources, total_size. A list service reads the rows after the position the token names, in the order
// the request names, and the adapter hands back a token only when another page follows.
//
// A token names a position, not an offset: it holds the sort values of the last row of the page, so a row that is
// created or deleted while a client pages never makes a row appear twice or disappear, whatever the order. It is
// opaque (sealed with AES-256-GCM, so a client cannot read it or build one), URL safe, expires after three days and
// is bound to the request it came from: the resource, the account, the caller, the filters and the order. A token
// that does not fit is an invalid argument, never a server error. The sealing keys are a list: the first one seals,
// all of them open, so a key can be rotated while the tokens of the last three days stay good.
package page

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

const (
	// DefaultSize is the page size of a request that names none.
	DefaultSize = 50
	// MaxSize is the largest page; a larger request is served with this many.
	MaxSize = 100
	// TokenLifetime is how long a page token is good for.
	TokenLifetime = 72 * time.Hour

	maxTerms      = 4
	maxTokenChars = 1024
	maxValueBytes = 512
	version       = 1
)

// Size is the page size a request asks for: none (0) is the default, more than MaxSize is MaxSize, and less than
// none is an invalid argument (AIP-158).
func Size(requested int32) (int, error) {
	switch {
	case requested < 0:
		return 0, core.Errorf(core.ErrInvalid, "page_size must not be negative, got %d", requested)
	case requested == 0:
		return DefaultSize, nil
	case requested > MaxSize:
		return MaxSize, nil
	}
	return int(requested), nil
}

// Pattern is the ILIKE pattern of a search text: it matches the text anywhere in a value, and the characters of
// LIKE that the user typed mean themselves. The empty text matches everything.
func Pattern(query string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(query)) + "%"
}

// Kind is how the database compares a sort column.
type Kind int

const (
	Text Kind = iota
	Time
	Int
)

func (k Kind) cast() string {
	switch k {
	case Time:
		return "::text::timestamptz"
	case Int:
		return "::text::bigint"
	}
	return "::text"
}

func (k Kind) valid(v string) bool {
	switch k {
	case Time:
		_, err := time.Parse(time.RFC3339Nano, v)
		return err == nil
	case Int:
		_, err := strconv.ParseInt(v, 10, 64)
		return err == nil
	}
	return utf8.ValidString(v) && !strings.ContainsRune(v, 0) && len(v) <= maxValueBytes
}

// TimeValue and IntValue are the forms in which a row's sort values enter a token.
func TimeValue(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func IntValue(n int) string        { return strconv.Itoa(n) }
func Int64Value(n int64) string    { return strconv.FormatInt(n, 10) }

// Field is a column a list can be ordered by. Name is what order_by calls it, Column the SQL expression (never
// NULL: wrap a nullable column in COALESCE), Value the sort value of a row, in the form of its Kind.
type Field[T any] struct {
	Name   string
	Column string
	Kind   Kind
	Value  func(T) string
}

// Spec describes the order of one list: the fields order_by may name, the order of a request that names none (an
// order_by string), and the unique column that ends every order, so that two rows never tie.
type Spec[T any] struct {
	Fields  []Field[T]
	Default string
	ID      Field[T]
}

type term struct {
	field int
	desc  bool
}

func (s Spec[T]) names() string {
	names := make([]string, len(s.Fields))
	for i, f := range s.Fields {
		names[i] = f.Name
	}
	return strings.Join(names, ", ")
}

// parse reads an order_by string: comma separated terms, each a field name with an optional asc or desc, spaces and
// case of the direction insignificant. Only the names of the spec are accepted, so nothing a client writes reaches SQL.
func (s Spec[T]) parse(orderBy string) ([]term, error) {
	if strings.TrimSpace(orderBy) == "" {
		orderBy = s.Default
	}
	parts := strings.Split(orderBy, ",")
	if len(parts) > maxTerms {
		return nil, core.Errorf(core.ErrInvalid, "order_by names at most %d fields", maxTerms)
	}
	var terms []term
	seen := map[string]bool{}
	for _, part := range parts {
		words := strings.Fields(part)
		if len(words) == 0 {
			return nil, core.Errorf(core.ErrInvalid, "order_by has an empty term: write field names separated by commas")
		}
		if len(words) > 2 {
			return nil, core.Errorf(core.ErrInvalid, "order_by term %q: write a field name, then asc or desc", strings.TrimSpace(part))
		}
		idx := -1
		for i, f := range s.Fields {
			if f.Name == words[0] {
				idx = i
			}
		}
		if idx < 0 {
			return nil, core.Errorf(core.ErrInvalid, "order_by field %q is unknown: order by one of %s", words[0], s.names())
		}
		desc := false
		if len(words) == 2 {
			switch strings.ToLower(words[1]) {
			case "asc":
			case "desc":
				desc = true
			default:
				return nil, core.Errorf(core.ErrInvalid, "order_by term %q: the direction is asc or desc", strings.TrimSpace(part))
			}
		}
		if seen[words[0]] {
			return nil, core.Errorf(core.ErrInvalid, "order_by names %q twice", words[0])
		}
		seen[words[0]] = true
		terms = append(terms, term{idx, desc})
	}
	return terms, nil
}

// Request is what a list call states: the list it is, who asks, the filters (as "name=value" strings, always in the
// same order) and the paging and ordering parameters as they arrived.
type Request struct {
	Resource  string
	Account   string
	Principal string
	Filters   []string
	OrderBy   string
	PageSize  int32
	PageToken string
}

// Query is a validated request: how many rows to read, in which order, after which row.
type Query[T any] struct {
	// Limit is the size of the page; read Fetch() rows and give them to Next.
	Limit int

	spec  Spec[T]
	terms []term
	after []string // the sort values of the last row of the previous page and its id; nil on the first page
	fp    [16]byte // the fingerprint of the request
	codec *Codec
}

// Begin checks the paging parameters of a request and returns the query. A bad size, an unknown or malformed
// order_by and a token that is damaged, expired, from another key or for another request are invalid arguments.
func Begin[T any](c *Codec, spec Spec[T], r Request) (Query[T], error) {
	limit, err := Size(r.PageSize)
	if err != nil {
		return Query[T]{}, err
	}
	terms, err := spec.parse(r.OrderBy)
	if err != nil {
		return Query[T]{}, err
	}
	q := Query[T]{Limit: limit, spec: spec, terms: terms, codec: c}
	q.fp = fingerprint(r, q.Canonical())
	if r.PageToken == "" {
		return q, nil
	}
	values, err := c.open(r.PageToken, q.fp)
	if err != nil {
		return Query[T]{}, err
	}
	if len(values) != len(terms)+1 {
		return Query[T]{}, errBadToken
	}
	for i, t := range terms {
		if !spec.Fields[t.field].Kind.valid(values[i]) {
			return Query[T]{}, errBadToken
		}
	}
	if !spec.ID.Kind.valid(values[len(terms)]) {
		return Query[T]{}, errBadToken
	}
	q.after = values
	return q, nil
}

func fingerprint(r Request, canonical string) [16]byte {
	h := sha256.New()
	for _, part := range append([]string{r.Resource, r.Account, r.Principal, canonical}, r.Filters...) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(part)))
		h.Write(n[:])
		h.Write([]byte(part))
	}
	var out [16]byte
	copy(out[:], h.Sum(nil))
	return out
}

// Canonical is the order of the query written one way: "name asc,updated_at desc".
func (q Query[T]) Canonical() string {
	parts := make([]string, len(q.terms))
	for i, t := range q.terms {
		dir := "asc"
		if t.desc {
			dir = "desc"
		}
		parts[i] = q.spec.Fields[t.field].Name + " " + dir
	}
	return strings.Join(parts, ",")
}

// First is the query of the first page of a list read by a caller inside the process, with the default order and no
// token: it hands back no token, since there is no codec to seal one.
func First[T any](spec Spec[T], limit int) Query[T] {
	terms, _ := spec.parse("")
	return Query[T]{Limit: min(max(limit, 1), MaxSize), spec: spec, terms: terms}
}

// IsZero says whether the query was never made by Begin or First: a service that is called inside the process
// without one reads the first page in the default order.
func (q Query[T]) IsZero() bool { return q.spec.ID.Column == "" }

// Fetch is the number of rows to read: one more than a page, to know whether another page follows.
func (q Query[T]) Fetch() int { return q.Limit + 1 }

// OrderBy is the ORDER BY list of the query, without the keyword; it ends with the unique column.
func (q Query[T]) OrderBy() string {
	parts := make([]string, 0, len(q.terms)+1)
	for _, t := range q.terms {
		dir := "ASC"
		if t.desc {
			dir = "DESC"
		}
		parts = append(parts, q.spec.Fields[t.field].Column+" "+dir)
	}
	return strings.Join(append(parts, q.spec.ID.Column+" ASC"), ", ")
}

// After is the WHERE condition that keeps the rows after the position of the token, built from placeholders
// numbered from first on, with their arguments; "TRUE" and no arguments on the first page.
func (q Query[T]) After(first int) (string, []any) {
	if q.after == nil {
		return "TRUE", nil
	}
	type column struct {
		sql, cast string
		desc      bool
	}
	cols := make([]column, 0, len(q.terms)+1)
	for _, t := range q.terms {
		f := q.spec.Fields[t.field]
		cols = append(cols, column{f.Column, f.Kind.cast(), t.desc})
	}
	cols = append(cols, column{q.spec.ID.Column, q.spec.ID.Kind.cast(), false})
	args := make([]any, len(cols))
	holder := make([]string, len(cols))
	for i := range cols {
		args[i] = q.after[i]
		holder[i] = "$" + strconv.Itoa(first+i) + cols[i].cast
	}
	alternatives := make([]string, len(cols))
	for i, c := range cols {
		op := ">"
		if c.desc {
			op = "<"
		}
		parts := make([]string, 0, i+1)
		for j := range i {
			parts = append(parts, cols[j].sql+" = "+holder[j])
		}
		alternatives[i] = "(" + strings.Join(append(parts, c.sql+" "+op+" "+holder[i]), " AND ") + ")"
	}
	return "(" + strings.Join(alternatives, " OR ") + ")", args
}

// Next cuts the rows that were read (Fetch of them at most) down to a page and returns the token of the next one,
// which is empty only when no row follows the page.
func (q Query[T]) Next(rows []T) ([]T, string) {
	if len(rows) <= q.Limit || q.codec == nil {
		return rows[:min(len(rows), q.Limit)], ""
	}
	rows = rows[:q.Limit]
	last := rows[len(rows)-1]
	values := make([]string, 0, len(q.terms)+1)
	for _, t := range q.terms {
		values = append(values, q.spec.Fields[t.field].Value(last))
	}
	values = append(values, q.spec.ID.Value(last))
	return rows, q.codec.seal(values, q.fp)
}

// Codec seals and opens page tokens.
type Codec struct {
	aeads []cipher.AEAD
	now   func() time.Time
}

var errBadToken = core.Errorf(core.ErrInvalid, "page_token is not valid: it may be damaged or from an older server, start again without it")

// NewCodec makes a codec from sealing keys of at least 32 bytes. The first key seals new tokens; every key opens.
func NewCodec(keys ...[]byte) (*Codec, error) {
	if len(keys) == 0 {
		return nil, errors.New("page tokens need at least one key")
	}
	c := &Codec{now: time.Now}
	for i, key := range keys {
		if len(key) < 32 {
			return nil, fmt.Errorf("page token key %d is %d bytes, want at least 32", i+1, len(key))
		}
		sum := sha256.Sum256(key)
		block, err := aes.NewCipher(sum[:])
		if err != nil {
			return nil, fmt.Errorf("page token key %d: %w", i+1, err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("page token key %d: %w", i+1, err)
		}
		c.aeads = append(c.aeads, aead)
	}
	return c, nil
}

// RandomCodec makes a codec with a key of its own that no other process knows: the tokens of a development server,
// good until it restarts. A server with more than one replica states its keys instead.
func RandomCodec() *Codec {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("page: no randomness: " + err.Error())
	}
	c, err := NewCodec(key)
	if err != nil {
		panic("page: " + err.Error())
	}
	return c
}

// WithClock returns a codec that reads the time from now: for tests of the expiry.
func (c *Codec) WithClock(now func() time.Time) *Codec {
	return &Codec{aeads: c.aeads, now: now}
}

func (c *Codec) seal(values []string, fp [16]byte) string {
	plain := binary.BigEndian.AppendUint64(nil, uint64(c.now().Add(TokenLifetime).Unix()))
	plain = append(plain, fp[:]...)
	plain = append(plain, byte(len(values)))
	for _, v := range values {
		plain = binary.AppendUvarint(plain, uint64(len(v)))
		plain = append(plain, v...)
	}
	aead := c.aeads[0]
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic("page: no randomness: " + err.Error())
	}
	out := append([]byte{version}, nonce...)
	out = aead.Seal(out, nonce, plain, []byte{version})
	return base64.RawURLEncoding.EncodeToString(out)
}

func (c *Codec) open(token string, fp [16]byte) ([]string, error) {
	if len(token) > maxTokenChars {
		return nil, errBadToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) < 1 || raw[0] != version {
		return nil, errBadToken
	}
	var plain []byte
	for _, aead := range c.aeads {
		if len(raw) < 1+aead.NonceSize() {
			continue
		}
		nonce, sealed := raw[1:1+aead.NonceSize()], raw[1+aead.NonceSize():]
		if p, err := aead.Open(nil, nonce, sealed, []byte{version}); err == nil {
			plain = p
			break
		}
	}
	if len(plain) < 8+16+1 {
		return nil, errBadToken
	}
	if expires := int64(binary.BigEndian.Uint64(plain[:8])); c.now().Unix() > expires {
		return nil, core.Errorf(core.ErrInvalid, "page_token has expired: start again without it")
	}
	if subtle.ConstantTimeCompare(plain[8:24], fp[:]) != 1 {
		return nil, core.Errorf(core.ErrInvalid, "page_token is not valid for this request: the account, the filters or order_by changed since it was issued, start again without it")
	}
	count := int(plain[24])
	rest := plain[25:]
	values := make([]string, 0, count)
	for range count {
		n, w := binary.Uvarint(rest)
		if w <= 0 || n > uint64(len(rest)-w) {
			return nil, errBadToken
		}
		values = append(values, string(rest[w:w+int(n)]))
		rest = rest[w+int(n):]
	}
	if len(rest) != 0 {
		return nil, errBadToken
	}
	return values, nil
}
