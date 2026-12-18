// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package selector_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/selector"
)

func TestSelectorsBecomeParameterisedSQL(t *testing.T) {
	cases := []struct {
		in       string
		wantSQL  string
		wantArgs []any
	}{
		{"", "TRUE", nil},
		{"team=support", `((labels @> $1::jsonb))`, []any{`{"team":"support"}`}},
		{"team==support", `((labels @> $1::jsonb))`, []any{`{"team":"support"}`}},
		{"team!=support", `((NOT labels @> $1::jsonb))`, []any{`{"team":"support"}`}},
		{"team in (a,b)", `((labels ->> $1 = ANY($2::text[])))`, []any{"team", []string{"a", "b"}}},
		{"team notin (a,b)", `((NOT COALESCE(labels ->> $1 = ANY($2::text[]), FALSE)))`, []any{"team", []string{"a", "b"}}},
		{"team", `((jsonb_exists(labels, $1)))`, []any{"team"}},
		{"!team", `((NOT jsonb_exists(labels, $1)))`, []any{"team"}},
		{"team=", `((labels @> $1::jsonb))`, []any{`{"team":""}`}},                       // an empty value is a value, as in Kubernetes
		{"team in ()", `((labels ->> $1 = ANY($2::text[])))`, []any{"team", []string{}}}, // an empty set matches nothing
		{"a=b,c", `((labels @> $1::jsonb) AND (jsonb_exists(labels, $2)))`, []any{`{"a":"b"}`, "c"}},
	}
	for _, c := range cases {
		sel, err := selector.Parse(c.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.in, err)
		}
		sql, args, err := sel.SQL("labels", 1)
		if err != nil {
			t.Fatalf("SQL(%q): %v", c.in, err)
		}
		if sql != c.wantSQL {
			t.Errorf("%q: SQL = %s, want %s", c.in, sql, c.wantSQL)
		}
		if len(args) != len(c.wantArgs) {
			t.Errorf("%q: args = %#v, want %#v", c.in, args, c.wantArgs)
			continue
		}
		for i := range args {
			if got, want := toString(args[i]), toString(c.wantArgs[i]); got != want {
				t.Errorf("%q: arg %d = %s, want %s", c.in, i+1, got, want)
			}
		}
	}
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []string:
		return strings.Join(x, ",")
	}
	return "?"
}

func TestPlaceholdersStartWhereTheCallerSays(t *testing.T) {
	sel, err := selector.Parse("a=b,c in (d)")
	if err != nil {
		t.Fatal(err)
	}
	sql, args, err := sel.SQL("l.labels", 4)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "$4") || !strings.Contains(sql, "$5") || !strings.Contains(sql, "$6") || strings.Contains(sql, "$1") || len(args) != 3 {
		t.Fatalf("SQL = %s, args = %d; want placeholders $4 to $6", sql, len(args))
	}
	if !strings.Contains(sql, "l.labels") {
		t.Fatalf("the column was not used: %s", sql)
	}
}

func TestSelectorsThatAreWrongOrNotSupportedAreRefused(t *testing.T) {
	for in, want := range map[string]string{
		"=x":                           "",
		"a b":                          "",
		"count>3":                      "numeric",
		"count<3":                      "numeric",
		strings.Repeat("a", 64) + "=x": "",
		"a=" + strings.Repeat("b", 64): "",
	} {
		_, err := selector.Parse(in)
		if err == nil {
			t.Errorf("Parse(%q) was accepted", in)
			continue
		}
		if want != "" && !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) = %v, want it to mention %q", in, err, want)
		}
	}
}

func TestLabelsAndAnnotationsFollowTheKubernetesRules(t *testing.T) {
	long := strings.Repeat("x", 64)
	good := map[string]string{"team": "support", "robotelos.io/tier": "prod", "empty": ""}
	if err := selector.ValidateLabels(good); err != nil {
		t.Fatalf("valid labels refused: %v", err)
	}
	for name, labels := range map[string]map[string]string{
		"a key that is too long":    {long: "v"},
		"a value that is too long":  {"k": long},
		"a key with a bad prefix":   {"Bad_Prefix/key": "v"},
		"a key with spaces":         {"a key": "v"},
		"a value with a bad symbol": {"k": "a b"},
		"an empty key":              {"": "v"},
	} {
		if err := selector.ValidateLabels(labels); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := selector.ValidateAnnotations(map[string]string{"robotelos.io/commit": strings.Repeat("v", 1000), "note": "any text, with spaces"}); err != nil {
		t.Fatalf("valid annotations refused: %v", err)
	}
	if err := selector.ValidateAnnotations(map[string]string{"bad key": "v"}); err == nil {
		t.Error("an annotation key with a space was accepted")
	}
	if err := selector.ValidateAnnotations(map[string]string{"big": strings.Repeat("v", 257*1024)}); err == nil {
		t.Error("annotations over 256 KiB were accepted")
	}
}

// No selector the parser accepts may produce SQL whose placeholders do not match its arguments.
func FuzzSelectorSQLMatchesItsArguments(f *testing.F) {
	for _, s := range []string{"a=b", "a!=b,c", "a in (b,c),!d", "x notin (y)", "", "a=b,a=c"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		sel, err := selector.Parse(in)
		if err != nil {
			return
		}
		sql, args, err := sel.SQL("labels", 1)
		if err != nil {
			t.Fatal(err)
		}
		assertOnlyKnownTokens(t, in, sql)
		for i := range args {
			if !strings.Contains(sql, "$"+itoa(i+1)) {
				t.Fatalf("%q: SQL %q does not use argument %d", in, sql, i+1)
			}
		}
		if strings.Contains(sql, "$"+itoa(len(args)+1)) {
			t.Fatalf("%q: SQL %q uses a placeholder with no argument", in, sql)
		}
	})
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return string(digits[n])
	}
	return itoa(n/10) + string(digits[n%10])
}

// allowedSQL is every token a selector's SQL may contain. User text never appears in the SQL, only
// in the arguments, so nothing in a key or a value can change what the statement means.
var allowedSQL = regexp.MustCompile(`^(?:\s+|\(|\)|,|\$\d+|labels|l\.labels|::jsonb|::text\[\]|@>|->>|=|ANY|COALESCE|NOT|AND|FALSE|TRUE|jsonb_exists)+$`)

func assertOnlyKnownTokens(t *testing.T, in, sql string) {
	t.Helper()
	if !allowedSQL.MatchString(sql) {
		t.Fatalf("%q produced SQL with text that is not a known token: %q", in, sql)
	}
}

func TestTheSQLNeverContainsUserText(t *testing.T) {
	a, _ := selector.Parse("team=support,tier in (a,b),!legacy,env notin (x)")
	b, _ := selector.Parse("t2=yyy,u2 in (c,d),!l2,e2 notin (v)") // the same operators in the same key order
	sa, _, errA := a.SQL("labels", 1)
	sb, _, errB := b.SQL("labels", 1)
	if errA != nil || errB != nil || sa != sb {
		t.Fatalf("the SQL depends on keys or values:\n%s\n%s", sa, sb)
	}
	assertOnlyKnownTokens(t, "shape", sa)
}

func TestHostileSelectorsAreRefusedOrStayData(t *testing.T) {
	for _, in := range []string{
		"a=b) OR (1=1", "a=b'; DROP TABLE agents; --", `a="b"`, "a=b\x00", "a in (b,c')", "a=b/*", "a=b,,c", "(a=b)", "a=b OR c=d",
		"a=b;c", "a\n=b", "$1=b", "a=$1", "a=b\\", "x/y/z=b", "-a=b", "a=-b", "a=b-",
	} {
		sel, err := selector.Parse(in)
		if err != nil {
			continue // refused by the grammar: fine
		}
		sql, args, err := sel.SQL("labels", 1)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		assertOnlyKnownTokens(t, in, sql)
		if strings.Count(sql, "(") != strings.Count(sql, ")") {
			t.Errorf("%q: unbalanced parentheses in %q", in, sql)
		}
		_ = args // user text is in the arguments, never in the SQL
	}
}

func TestOnlyAPlainColumnNameIsAccepted(t *testing.T) {
	sel, _ := selector.Parse("a=b")
	for _, column := range []string{"", "labels; DROP TABLE x", "labels --", "a b", "labels)", "1labels", "\"labels\"", "a.b.c", "LABELS", "labels'"} {
		if _, _, err := sel.SQL(column, 1); err == nil {
			t.Errorf("the column %q was accepted", column)
		}
	}
	for _, column := range []string{"labels", "l.labels", "agent_labels2"} {
		if _, _, err := sel.SQL(column, 1); err != nil {
			t.Errorf("the column %q was refused: %v", column, err)
		}
	}
	if _, _, err := sel.SQL("labels", 0); err == nil {
		t.Error("a placeholder number below 1 was accepted")
	}
}

func TestASelectorCannotBeMadeHugeToSlowTheDatabase(t *testing.T) {
	many := make([]string, 0, 40)
	for i := range 40 {
		many = append(many, "k"+strconv.Itoa(i)+"=v")
	}
	values := make([]string, 0, 100)
	for i := range 100 {
		values = append(values, "v"+strconv.Itoa(i))
	}
	for name, in := range map[string]string{
		"too many requirements": strings.Join(many, ","),
		"too many values":       "k in (" + strings.Join(values, ",") + ")",
		"a very long selector":  "k=" + strings.Repeat("v", 3000),
	} {
		if _, err := selector.Parse(in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	ok := make([]string, 0, 16)
	for i := range 16 {
		ok = append(ok, "k"+strconv.Itoa(i)+"=v")
	}
	if _, err := selector.Parse(strings.Join(ok, ",")); err != nil {
		t.Errorf("16 requirements were refused: %v", err)
	}
}

func TestTooManyLabelsAreRefused(t *testing.T) {
	set := map[string]string{}
	for i := range 65 {
		set["k"+strconv.Itoa(i)] = "v"
	}
	if err := selector.ValidateLabels(set); err == nil {
		t.Error("65 labels were accepted")
	}
	delete(set, "k0")
	if err := selector.ValidateLabels(set); err != nil {
		t.Errorf("64 labels were refused: %v", err)
	}
}

func TestASelectorMatchesALabelSetInMemoryAsKubernetesDoes(t *testing.T) {
	cases := []struct {
		expr   string
		labels map[string]string
		want   bool
	}{
		{"", nil, true},
		{"team=a", map[string]string{"team": "a"}, true},
		{"team=a", map[string]string{"team": "b"}, false},
		{"team=a", nil, false},
		{"team!=a", nil, true},
		{"team!=a", map[string]string{"team": "a"}, false},
		{"team in (a,b)", map[string]string{"team": "b"}, true},
		{"team in (a,b)", map[string]string{"team": "c"}, false},
		{"team notin (a,b)", nil, true},
		{"team notin (a,b)", map[string]string{"team": "a"}, false},
		{"tier", map[string]string{"tier": ""}, true},
		{"tier", nil, false},
		{"!tier", nil, true},
		{"!tier", map[string]string{"tier": "x"}, false},
		{"team=a,tier=b", map[string]string{"team": "a", "tier": "b"}, true},
		{"team=a,tier=b", map[string]string{"team": "a"}, false},
		{"robotelos.io/channel=preview", map[string]string{"robotelos.io/channel": "preview"}, true},
	}
	for _, c := range cases {
		sel, err := selector.Parse(c.expr)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.expr, err)
		}
		if got := sel.Matches(c.labels); got != c.want {
			t.Errorf("%q over %v = %v, want %v", c.expr, c.labels, got, c.want)
		}
	}
}
