// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import "testing"

func TestPgArrayEscapesBackslashAndQuote(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{`a`, `b`}, `{"a","b"}`},
		{[]string{`say "hi"`}, `{"say \"hi\""}`},
		{[]string{`back\slash`}, `{"back\\slash"}`},
		{[]string{`ends\`}, `{"ends\\"}`},
		{[]string{`{"k":"a\nb"}`}, `{"{\"k\":\"a\\nb\"}"}`},
		{nil, `{}`},
	}
	for _, c := range cases {
		if got := pgArray(c.in); got != c.want {
			t.Errorf("%q: got %s, want %s", c.in, got, c.want)
		}
	}
}
