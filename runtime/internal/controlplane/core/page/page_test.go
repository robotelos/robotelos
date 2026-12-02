// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package page_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
)

type item struct {
	ID      string
	Name    string
	Updated time.Time
	Version int
}

func spec() page.Spec[item] {
	return page.Spec[item]{
		Fields: []page.Field[item]{
			{Name: "name", Column: "p.name", Kind: page.Text, Value: func(i item) string { return i.Name }},
			{Name: "updated_at", Column: "p.updated_at", Kind: page.Time, Value: func(i item) string { return page.TimeValue(i.Updated) }},
			{Name: "version", Column: "p.version", Kind: page.Int, Value: func(i item) string { return page.IntValue(i.Version) }},
		},
		Default: "name",
		ID:      page.Field[item]{Name: "id", Column: "p.id::text", Kind: page.Text, Value: func(i item) string { return i.ID }},
	}
}

func codec(t *testing.T, keys ...[]byte) *page.Codec {
	t.Helper()
	if len(keys) == 0 {
		keys = [][]byte{[]byte(strings.Repeat("k", 32))}
	}
	c, err := page.NewCodec(keys...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func request() page.Request {
	return page.Request{Resource: "prompts", Account: "acct-1", Principal: "user-1", Filters: []string{"query=", "scope="}}
}

func invalid(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("error = %v, want an invalid argument", err)
	}
	if want != "" && !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to mention %q", err, want)
	}
}

func TestSizeFollowsAIP158(t *testing.T) {
	for _, tc := range []struct {
		in   int32
		want int
	}{{0, 50}, {1, 1}, {49, 49}, {50, 50}, {99, 99}, {100, 100}, {101, 100}, {5000, 100}, {1 << 30, 100}} {
		got, err := page.Size(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("Size(%d) = %d, %v, want %d", tc.in, got, err, tc.want)
		}
	}
	for _, in := range []int32{-1, -100, -1 << 30} {
		_, err := page.Size(in)
		invalid(t, err, "page_size")
	}
}

func TestOrderByAcceptsTheFieldsOfTheListAndNothingElse(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "name asc"},
		{"name", "name asc"},
		{"  name   DESC ", "name desc"},
		{"updated_at desc, name", "updated_at desc,name asc"},
		{"version ASC,updated_at DESC,name", "version asc,updated_at desc,name asc"},
	} {
		q, err := page.Begin(codec(t), spec(), withOrder(tc.in))
		if err != nil {
			t.Errorf("order_by %q: %v", tc.in, err)
			continue
		}
		if q.Canonical() != tc.want {
			t.Errorf("order_by %q is %q, want %q", tc.in, q.Canonical(), tc.want)
		}
	}
	for in, want := range map[string]string{
		"password":                     "name, updated_at, version",
		"name; DROP TABLE prompts":     "name",
		"name sideways":                "asc or desc",
		"name desc desc":               "name",
		"name,name":                    "twice",
		",name":                        "empty",
		"name,":                        "empty",
		"name desc,":                   "empty",
		"p.name":                       "name",
		"id":                           "name",
		"name,updated_at,version,name": "twice",
		strings.Repeat("name,", 40):    "at most",
	} {
		_, err := page.Begin(codec(t), spec(), withOrder(in))
		invalid(t, err, want)
	}
}

func withOrder(order string) page.Request {
	r := request()
	r.OrderBy = order
	return r
}

func TestTheQueryOrdersByTheRequestAndEndsWithTheID(t *testing.T) {
	q, err := page.Begin(codec(t), spec(), withOrder("updated_at desc, name"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := q.OrderBy(), "p.updated_at DESC, p.name ASC, p.id::text ASC"; got != want {
		t.Errorf("OrderBy = %q, want %q", got, want)
	}
	if q.Limit != 50 || q.Fetch() != 51 {
		t.Errorf("Limit = %d, Fetch = %d, want 50 and 51", q.Limit, q.Fetch())
	}
	cond, args := q.After(3)
	if cond != "TRUE" || len(args) != 0 {
		t.Errorf("the first page has no condition: %q %v", cond, args)
	}
}

func TestNextGivesATokenOnlyWhenAnotherPageFollows(t *testing.T) {
	c := codec(t)
	r := request()
	r.PageSize = 2
	q, err := page.Begin(c, spec(), r)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 10, 0, 0, 123456000, time.UTC)
	rows := []item{{"id-1", "a", now, 1}, {"id-2", "b", now, 2}, {"id-3", "c", now, 3}}

	got, token := q.Next(rows)
	if len(got) != 2 || got[1].Name != "b" || token == "" {
		t.Fatalf("Next(3 rows of 2) = %v, %q: want 2 rows and a token", got, token)
	}
	got, token = q.Next(rows[:2])
	if len(got) != 2 || token != "" {
		t.Fatalf("Next(2 rows of 2) = %v, %q: want 2 rows and no token: the end is the only empty token", got, token)
	}
	got, token = q.Next(nil)
	if len(got) != 0 || token != "" {
		t.Fatalf("Next(no rows) = %v, %q", got, token)
	}

	// The token continues after the last row of the page: the condition compares with its values.
	_, token = q.Next(rows)
	r.PageToken = token
	q2, err := page.Begin(c, spec(), r)
	if err != nil {
		t.Fatalf("the token of the previous page: %v", err)
	}
	cond, args := q2.After(4)
	want := "((p.name > $4::text) OR (p.name = $4::text AND p.id::text > $5::text))"
	if cond != want {
		t.Errorf("After = %q, want %q", cond, want)
	}
	if len(args) != 2 || args[0] != "b" || args[1] != "id-2" {
		t.Errorf("args = %v, want [b id-2]", args)
	}
}

func TestTheConditionHandlesEveryKindAndDirection(t *testing.T) {
	c := codec(t)
	r := withOrder("updated_at desc, version, name")
	r.PageSize = 1
	q, err := page.Begin(c, spec(), r)
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 11, 19, 10, 0, 0, 123456000, time.UTC)
	_, token := q.Next([]item{{"id-1", "a", when, 7}, {"id-2", "b", when, 8}})
	r.PageToken = token
	q2, err := page.Begin(c, spec(), r)
	if err != nil {
		t.Fatal(err)
	}
	cond, args := q2.After(1)
	want := "((p.updated_at < $1::text::timestamptz) OR (p.updated_at = $1::text::timestamptz AND p.version > $2::text::bigint)" +
		" OR (p.updated_at = $1::text::timestamptz AND p.version = $2::text::bigint AND p.name > $3::text)" +
		" OR (p.updated_at = $1::text::timestamptz AND p.version = $2::text::bigint AND p.name = $3::text AND p.id::text > $4::text))"
	if cond != want {
		t.Errorf("After =\n%s\nwant\n%s", cond, want)
	}
	if len(args) != 4 || args[0] != "2026-11-19T10:00:00.123456Z" || args[1] != "7" || args[2] != "a" || args[3] != "id-1" {
		t.Errorf("args = %v", args)
	}
}

func TestATokenIsBoundToTheRequestItWasIssuedFor(t *testing.T) {
	c := codec(t)
	r := request()
	r.PageSize = 1
	q, _ := page.Begin(c, spec(), r)
	_, token := q.Next([]item{{"id-1", "a", time.Now(), 1}, {"id-2", "b", time.Now(), 2}})
	if token == "" {
		t.Fatal("no token")
	}
	for _, change := range map[string]func(*page.Request){
		"another account":   func(r *page.Request) { r.Account = "acct-2" },
		"another principal": func(r *page.Request) { r.Principal = "user-2" },
		"another resource":  func(r *page.Request) { r.Resource = "skills" },
		"another filter":    func(r *page.Request) { r.Filters = []string{"query=x", "scope="} },
		"fewer filters":     func(r *page.Request) { r.Filters = []string{"query="} },
		"another order":     func(r *page.Request) { r.OrderBy = "updated_at" },
	} {
		again := r
		again.PageToken = token
		change(&again)
		_, err := page.Begin(c, spec(), again)
		invalid(t, err, "page_token")
	}
	// The same request with a different page size continues where the token says.
	again := r
	again.PageToken = token
	again.PageSize = 20
	if q, err := page.Begin(c, spec(), again); err != nil || q.Limit != 20 {
		t.Fatalf("a token with another page size: %v, %+v", err, q)
	}
}

func TestATokenIsOpaqueTamperProofAndExpires(t *testing.T) {
	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	c := codec(t).WithClock(func() time.Time { return now })
	r := request()
	r.PageSize = 1
	q, _ := page.Begin(c, spec(), r)
	_, token := q.Next([]item{{"id-1", "a-secret-name", now, 1}, {"id-2", "b", now, 2}})

	if strings.ContainsAny(token, "+/=") {
		t.Errorf("the token %q is not URL safe", token)
	}
	if strings.Contains(token, "a-secret-name") || strings.Contains(token, "YS1zZWNyZXQ") {
		t.Errorf("the token %q shows the value it carries", token)
	}
	// Every single changed character is refused, never accepted and never a panic.
	for i := range token {
		bad := []byte(token)
		bad[i] ^= 1
		again := r
		again.PageToken = string(bad)
		if _, err := page.Begin(c, spec(), again); err == nil {
			t.Fatalf("a token changed at %d was accepted: %q", i, bad)
		}
	}
	for _, bad := range []string{"x", "!!", strings.Repeat("A", 5000), token[:len(token)-1], token + "A", "\x00", "ééé"} {
		again := r
		again.PageToken = bad
		_, err := page.Begin(c, spec(), again)
		invalid(t, err, "page_token")
	}
	// Three days later it is gone, a minute before it is not.
	r.PageToken = token
	if _, err := page.Begin(c.WithClock(func() time.Time { return now.Add(72*time.Hour - time.Minute) }), spec(), r); err != nil {
		t.Errorf("a token of two days and 23 hours: %v", err)
	}
	_, err := page.Begin(c.WithClock(func() time.Time { return now.Add(72*time.Hour + time.Minute) }), spec(), r)
	invalid(t, err, "expired")
}

func TestAKeyCanBeRotatedWithoutBreakingTheTokensInFlight(t *testing.T) {
	oldKey, newKey := []byte(strings.Repeat("o", 32)), []byte(strings.Repeat("n", 32))
	r := request()
	r.PageSize = 1
	issue := func(c *page.Codec) string {
		q, _ := page.Begin(c, spec(), r)
		_, token := q.Next([]item{{"id-1", "a", time.Now(), 1}, {"id-2", "b", time.Now(), 2}})
		return token
	}
	oldToken := issue(codec(t, oldKey))
	rotated := codec(t, newKey, oldKey) // the first key issues, all of them verify
	r.PageToken = oldToken
	if _, err := page.Begin(rotated, spec(), r); err != nil {
		t.Fatalf("a token of the old key after the rotation: %v", err)
	}
	r.PageToken = issue(rotated)
	if _, err := page.Begin(codec(t, oldKey), spec(), r); err == nil {
		t.Fatal("a token of the new key was accepted by the old key alone")
	}
	// A key that was dropped makes its tokens an invalid argument: the caller starts again, the server answers no 500.
	r.PageToken = oldToken
	_, err := page.Begin(codec(t, newKey), spec(), r)
	invalid(t, err, "page_token")
}

func TestACodecNeedsStrongKeys(t *testing.T) {
	for name, keys := range map[string][][]byte{
		"no key":    nil,
		"short key": {[]byte("short")},
		"one short": {[]byte(strings.Repeat("k", 32)), []byte("short")},
	} {
		if _, err := page.NewCodec(keys...); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if c := page.RandomCodec(); c == nil {
		t.Fatal("no random codec")
	}
}

func TestValuesThatCannotBeComparedAreRefusedBeforeTheyReachTheDatabase(t *testing.T) {
	c := codec(t)
	r := withOrder("updated_at, version")
	r.PageSize = 1
	q, _ := page.Begin(c, spec(), r)
	for name, rows := range map[string][]item{
		"a NUL in the id":   {{"id\x00", "a", time.Now(), 1}, {"id-2", "b", time.Now(), 2}},
		"invalid UTF-8":     {{"id-\xff", "a", time.Now(), 1}, {"id-2", "b", time.Now(), 2}},
		"a very long value": {{strings.Repeat("x", 3000), "a", time.Now(), 1}, {"id-2", "b", time.Now(), 2}},
	} {
		_, token := q.Next(rows)
		if token == "" {
			continue // not issued at all is as good as refused
		}
		again := r
		again.PageToken = token
		if _, err := page.Begin(c, spec(), again); err == nil {
			t.Errorf("%s: a token with a value the database would refuse was accepted", name)
		}
	}
}

func FuzzBeginNeverPanicsAndRefusesWithAnInvalidArgument(f *testing.F) {
	c, _ := page.NewCodec([]byte(strings.Repeat("k", 32)))
	r := request()
	r.PageSize = 1
	q, _ := page.Begin(c, spec(), r)
	_, token := q.Next([]item{{"id-1", "a", time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC), 1}, {"id-2", "b", time.Now(), 2}})
	for _, seed := range []string{token, "", "x", "name desc", "updated_at,,", "name\x00", "AAAA", strings.Repeat("A", 4000)} {
		f.Add(seed, seed, int32(1))
	}
	f.Fuzz(func(t *testing.T, tokenIn, order string, size int32) {
		req := request()
		req.PageToken, req.OrderBy, req.PageSize = tokenIn, order, size
		q, err := page.Begin(c, spec(), req)
		if err != nil {
			if !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("Begin(%q, %q, %d) = %v, want an invalid argument", tokenIn, order, size, err)
			}
			return
		}
		if q.Limit < 1 || q.Limit > page.MaxSize {
			t.Fatalf("limit %d is outside 1 to %d", q.Limit, page.MaxSize)
		}
		cond, args := q.After(1)
		if cond == "" || strings.ContainsAny(cond, "'\";") {
			t.Fatalf("condition %q is not built from placeholders only", cond)
		}
		if strings.Contains(q.OrderBy(), ";") {
			t.Fatalf("order %q", q.OrderBy())
		}
		for _, a := range args {
			if s, ok := a.(string); ok && strings.ContainsRune(s, 0) {
				t.Fatalf("argument %q holds a NUL", s)
			}
		}
	})
}
