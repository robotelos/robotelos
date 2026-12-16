// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The settings under robotelos. carry the tenant scope that row-level security reads (issue #410, track D). A pooled connection is
// reused by the next request of another account, so production code may set them only for the transaction: set_config with the
// literal true as its third argument. A session-level SET, a set_config that is not transaction-local, or a robotelos. startup
// parameter would let one account's scope carry over to the next request on the same connection.
//
// rlsSettingAllowlist names the only production file that may set a robotelos. startup parameter: the MCP mock's pool, whose
// connections serve one fixed account for their whole life (runtime/internal/mcpmock/pgfixtures/pool.go).
var rlsSettingAllowlist = map[string]bool{
	"runtime/internal/mcpmock/pgfixtures/pool.go": true,
}

var (
	setConfigCall    = regexp.MustCompile(`(?i)\bset_config\s*\(`)
	sessionSet       = regexp.MustCompile(`(?i)\bSET\s+(SESSION\s+)?"?robotelos\.[A-Za-z0-9_]+"?\s*(=|TO\b)`)
	startupParamKey  = regexp.MustCompile(`RuntimeParams\s*\[\s*"robotelos\.`)
	startupOption    = regexp.MustCompile(`-c\s*"?robotelos\.`)
	dsnParam         = regexp.MustCompile(`\brobotelos\.[A-Za-z0-9_]+=`)    // URL query or keyword/value DSN
	mapKey           = regexp.MustCompile(`"robotelos\.[A-Za-z0-9_]+"\s*:`) // RuntimeParams written as a map literal
	generatedComment = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)
)

// rlsSettingViolations returns what is wrong with the robotelos. settings in one Go source file.
func rlsSettingViolations(src string) []string {
	var bad []string
	for _, loc := range setConfigCall.FindAllStringIndex(src, -1) {
		args, ok := sqlCallArgs(src[loc[1]:])
		call := strings.TrimSpace(src[loc[0]:min(len(src), loc[1]+120)])
		if !ok || len(args) != 3 {
			bad = append(bad, "set_config whose arguments cannot be read: "+call)
			continue
		}
		name := strings.TrimSpace(args[0])
		literal := len(name) >= 2 && name[0] == '\'' && name[len(name)-1] == '\''
		if literal && !strings.HasPrefix(strings.Trim(name, "'"), "robotelos.") {
			continue // another setting, not a tenant scope
		}
		if !literal {
			bad = append(bad, "set_config with a name that is not a literal cannot be proven transaction-local: "+call)
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(args[2]), "true") {
			bad = append(bad, "set_config of "+name+" is not transaction-local (third argument "+strings.TrimSpace(args[2])+"): "+call)
		}
	}
	for _, re := range []*regexp.Regexp{sessionSet, startupParamKey, startupOption, dsnParam, mapKey} {
		for _, m := range re.FindAllString(src, -1) {
			bad = append(bad, "session-wide robotelos. setting: "+m)
		}
	}
	return bad
}

// sqlCallArgs splits the arguments of a call whose opening parenthesis was consumed, at the commas of its own level, and
// skips SQL string literals. It reports false when the call does not close.
func sqlCallArgs(s string) ([]string, bool) {
	var args []string
	depth, start, quoted := 0, 0, false
	for i := range len(s) {
		c := s[i]
		switch {
		case quoted:
			if c == '\'' {
				quoted = false
			}
		case c == '\'':
			quoted = true
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				return append(args, s[start:i]), true
			}
			depth--
		case c == ',' && depth == 0:
			args = append(args, s[start:i])
			start = i + 1
		case c == '`' || c == '"':
			return nil, false // the Go string ended inside the call
		}
	}
	return nil, false
}

func TestRLSSettingsAreTransactionLocal(t *testing.T) {
	root := repoRoot(t)
	scanned := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		src := string(raw)
		if generatedComment.MatchString(src) || rlsSettingAllowlist[rel] {
			return nil
		}
		scanned++
		for _, v := range rlsSettingViolations(src) {
			t.Errorf("%s: %s", rel, v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 100 {
		t.Fatalf("scanned only %d Go files: the walk did not reach the production code", scanned)
	}
	for rel := range rlsSettingAllowlist {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("allowlisted file %s is gone: remove it from the allowlist (%v)", rel, err)
		}
	}
}

// The checker itself: what it must refuse and what it must let through.
func TestRLSSettingCheckerRefusesSessionWideSettings(t *testing.T) {
	refused := map[string]string{
		"session set_config":         "tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, false)`, a)",
		"other robotelos name":       "tx.Exec(ctx, `SELECT set_config('robotelos.fleet_id', $1, FALSE)`, a)",
		"second of two calls":        "tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, false)`)",
		"third argument a parameter": "tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, $2)`, a, true)",
		"name not a literal":         "tx.Exec(ctx, `SELECT set_config($1, $2, true)`, k, v)",
		"session SET":                "tx.Exec(ctx, `SET robotelos.account_id = 'a'`)",
		"SET SESSION":                "tx.Exec(ctx, `set session robotelos.account_id TO 'a'`)",
		"startup parameter":          `cfg.ConnConfig.RuntimeParams["robotelos.account_id"] = account`,
		"options parameter":          `u := "postgres://h/db?options=-c robotelos.account_id=a"`,
		"dsn parameter":              `u := "postgres://h/db?sslmode=disable&robotelos.account_id=a"`,
		"keyword DSN":                `dsn := "host=db robotelos.account_id=a"`,
		"map literal":                `cfg.RuntimeParams = map[string]string{"robotelos.account_id": account}`,
	}
	for name, src := range refused {
		if len(rlsSettingViolations(src)) == 0 {
			t.Errorf("%s: %q passed the check", name, src)
		}
	}
	allowed := map[string]string{
		"transaction-local":  "tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, a)",
		"two local settings": "tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, true)`)",
		"another setting":    "tx.Exec(ctx, `SELECT set_config('search_path', $1, false)`, s)",
		"SET LOCAL":          "tx.Exec(ctx, `SET LOCAL robotelos.account_id = 'a'`)",
		"env var advice":     `errors.New("set ROBOTELOS_TOKEN")`,
		"advice in an error": `fmt.Errorf("not scoped (set robotelos.account_id, see PoolConfig)")`,
	}
	for name, src := range allowed {
		if v := rlsSettingViolations(src); len(v) != 0 {
			t.Errorf("%s: %q was refused: %v", name, src, v)
		}
	}
}
