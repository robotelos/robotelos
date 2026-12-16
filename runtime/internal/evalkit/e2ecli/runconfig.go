// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// flagConfig names the run config file of robotelos test run.
const flagConfig = "config"

// runConfigFormat is the format of a run config file.
const runConfigFormat = "robotelos.run-config/1"

// maxRunConfig is the most bytes of a run config file.
const maxRunConfig = 64 << 10

// tokenEnvPattern is what target.token_env of a file must match: a file cannot make the runner send the value of any variable of the
// process (such as a cloud credential) to the target.
var tokenEnvPattern = regexp.MustCompile(`^ROBOTELOS_[A-Z0-9_]+$`)

// runConfig is the recurring settings of a run. It holds no token or other secret, only the name of the variable that holds the token.
type runConfig struct {
	Format string `json:"format"`
	Target struct {
		URL          string `json:"url"`
		Transport    string `json:"transport"`
		DiscoveryURL string `json:"discovery_url"`
		Agent        string `json:"agent"`
		InspectURL   string `json:"inspect_url"`
		EffectsURL   string `json:"effects_url"`
		TokenEnv     string `json:"token_env"`
	} `json:"target"`
	UserModel struct {
		Name        string   `json:"name"`
		URL         string   `json:"url"`
		Seed        *int64   `json:"seed"`
		Budget      *int     `json:"budget"`
		Temperature *float64 `json:"temperature"`
		PromptFile  string   `json:"prompt_file"`
	} `json:"user_model"`
	JudgeModel struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"judge_model"`
	Profile  string   `json:"profile"`
	Personas []string `json:"personas"`
	K        *int     `json:"k"`
}

// readRunConfig reads and checks a run config file. Its errors name the file and, where there is one, the field, and never repeat a value.
func readRunConfig(path string) (runConfig, error) {
	var rc runConfig
	fail := func(format string, a ...any) (runConfig, error) {
		return runConfig{}, fmt.Errorf("run config %s: %s", path, fmt.Sprintf(format, a...))
	}
	f, err := os.Open(path)
	if err != nil {
		return fail("%v", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return fail("%v", err)
	}
	if !info.Mode().IsRegular() {
		return fail("not a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxRunConfig+1))
	if err != nil {
		return fail("%v", err)
	}
	if len(raw) > maxRunConfig {
		return fail("larger than 64 KiB")
	}
	if err := checkRunConfigKeys(raw); err != nil {
		return fail("%v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rc); err != nil {
		return fail("%v", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fail("the file must hold exactly one JSON value")
	}
	if rc.Format != runConfigFormat {
		return fail("format must be %q", runConfigFormat)
	}
	switch {
	case rc.Target.TokenEnv != "" && !tokenEnvPattern.MatchString(rc.Target.TokenEnv):
		return fail("target.token_env must match %s", tokenEnvPattern)
	case rc.Target.Transport != "" && rc.Target.Transport != dial.WebSocket && rc.Target.Transport != dial.GRPC && rc.Target.Transport != dial.SSE:
		return fail("target.transport is ws, grpc or sse")
	case rc.Profile != "" && rc.Profile != evals.ProfileScripted && rc.Profile != evals.ProfileLive:
		return fail("profile is scripted or live")
	case rc.Personas != nil && len(rc.Personas) == 0:
		return fail("personas needs at least one entry")
	}
	for _, p := range rc.Personas {
		if p == "" || strings.Contains(p, ",") {
			return fail("personas entries are file names or %s, not empty and without a comma", e2e.AsWritten)
		}
	}
	// Every address: no user name, password, query or fragment, so that no later message shows a credential.
	for _, a := range []struct {
		field, value string
		http         bool // an http or https address with a host; else also the host:port form of a gRPC target
	}{
		{"target.url", rc.Target.URL, false},
		{"target.discovery_url", rc.Target.DiscoveryURL, true},
		{"target.inspect_url", rc.Target.InspectURL, true},
		{"target.effects_url", rc.Target.EffectsURL, true},
		{"user_model.url", rc.UserModel.URL, true},
		{"judge_model.url", rc.JudgeModel.URL, true},
	} {
		if a.value == "" {
			continue
		}
		if msg := addressProblem(a.value, a.http); msg != "" {
			return fail("%s %s", a.field, msg)
		}
	}
	return rc, nil
}

// addressProblem says what is wrong with an address of the file, without repeating it; "" when it is fine.
func addressProblem(v string, httpOnly bool) string {
	if !strings.Contains(v, "://") && !httpOnly {
		if strings.ContainsAny(v, "@?#") {
			return "must not hold a user name, password, query or fragment"
		}
		return ""
	}
	u, err := neturl.Parse(v)
	switch {
	case err != nil:
		return "is not an address"
	case httpOnly && (u.Scheme != "http" && u.Scheme != "https" || u.Host == ""):
		return "must be an http or https address with a host"
	case u.Host == "":
		return "must have a host"
	case u.User != nil:
		return "must not hold a user name or password"
	case u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(v, "?#"):
		return "must not hold a query or fragment"
	}
	return ""
}

// runConfigKeys is the keys of each level of the file; a nil set is a key whose value is not an object.
var runConfigKeys = map[string]map[string]bool{
	"format": nil, "profile": nil, "personas": nil, "k": nil,
	"target":      {"url": true, "transport": true, "discovery_url": true, "agent": true, "inspect_url": true, "effects_url": true, "token_env": true},
	"user_model":  {"name": true, "url": true, "seed": true, "budget": true, "temperature": true, "prompt_file": true},
	"judge_model": {"name": true, "url": true},
}

// checkRunConfigKeys refuses a key of the wrong case, an unknown key and a duplicate key at every level, which the struct decoding would
// accept (it matches case-insensitively and keeps the last of two).
func checkRunConfigKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return errors.New("the file must hold a JSON object")
	}
	return walkObject(dec, "", func(key string) (map[string]bool, bool) {
		sub, ok := runConfigKeys[key]
		return sub, ok
	})
}

// walkObject reads the members of the object whose { is read. known says whether a key is allowed and which keys an object value of it has.
func walkObject(dec *json.Decoder, path string, known func(string) (map[string]bool, bool)) error {
	seen := map[string]bool{}
	for dec.More() {
		t, err := nextToken(dec)
		if err != nil {
			return err
		}
		key, _ := t.(string)
		sub, ok := known(key)
		switch {
		case !ok:
			return fmt.Errorf("unknown key %q (keys are lower case)", path+key)
		case seen[key]:
			return fmt.Errorf("duplicate key %q", path+key)
		}
		seen[key] = true
		if sub == nil {
			if err := skipValue(dec); err != nil {
				return err
			}
			continue
		}
		if t, err := nextToken(dec); err != nil {
			return err
		} else if t != json.Delim('{') {
			if d, ok := t.(json.Delim); ok && d == '[' {
				return fmt.Errorf("%s must be an object", path+key)
			}
			continue // a null or a value of the wrong type: the decoding names it
		}
		if err := walkObject(dec, path+key+".", func(k string) (map[string]bool, bool) { return nil, sub[k] }); err != nil {
			return err
		}
	}
	_, err := nextToken(dec) // the closing brace
	return err
}

// skipValue reads one value of any shape.
func skipValue(dec *json.Decoder) error {
	t, err := nextToken(dec)
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); ok && (d == '{' || d == '[') {
		for depth := 1; depth > 0; {
			if t, err = nextToken(dec); err != nil {
				return err
			}
			if d, ok := t.(json.Delim); ok {
				if d == '{' || d == '[' {
					depth++
				} else {
					depth--
				}
			}
		}
	}
	return nil
}

// runSetting is one flag a file sets.
type runSetting struct {
	field, flag, value string
	env                string // a non-empty variable of this name wins over the file
}

// settings lists the flags of the file, in a fixed order; empty strings and absent numbers are left out. Relative paths are relative to dir.
func (rc runConfig) settings(dir string) ([]runSetting, error) {
	var out []runSetting
	add := func(field, flag, value, env string) {
		if value != "" {
			out = append(out, runSetting{field, flag, value, env})
		}
	}
	rel := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}
	add("target.url", "url", rc.Target.URL, "")
	add("target.transport", "transport", rc.Target.Transport, "")
	add("target.discovery_url", "discovery-url", rc.Target.DiscoveryURL, "")
	add("target.agent", "agent", rc.Target.Agent, "")
	add("target.inspect_url", "inspect-url", rc.Target.InspectURL, "")
	add("target.effects_url", "effects-url", rc.Target.EffectsURL, "")
	add("target.token_env", "token-env", rc.Target.TokenEnv, "")
	add("user_model.name", flagUserModel, rc.UserModel.Name, envUserModel)
	add("user_model.url", flagUserURL, rc.UserModel.URL, envUserModelURL)
	if v := rc.UserModel.Seed; v != nil {
		add("user_model.seed", flagUserSeed, strconv.FormatInt(*v, 10), "")
	}
	if v := rc.UserModel.Budget; v != nil {
		add("user_model.budget", flagUserBudget, strconv.Itoa(*v), "")
	}
	if v := rc.UserModel.Temperature; v != nil {
		add("user_model.temperature", flagUserTemperature, strconv.FormatFloat(*v, 'g', -1, 64), "")
	}
	add("user_model.prompt_file", flagUserPrompt, rel(rc.UserModel.PromptFile), envUserPrompt)
	add("judge_model.name", flagJudgeModel, rc.JudgeModel.Name, envJudgeModel)
	add("judge_model.url", flagJudgeURL, rc.JudgeModel.URL, envJudgeModelURL)
	add("profile", "profile", rc.Profile, "")
	if len(rc.Personas) > 0 {
		entries := make([]string, len(rc.Personas))
		for i, p := range rc.Personas {
			entries[i] = p
			if p != e2e.AsWritten && !strings.HasPrefix(p, runConfigAccountPrefix) { // as-written and a persona of the account are not files
				if !filepath.IsAbs(p) && strings.Contains(dir, ",") {
					return nil, errors.New("personas: a relative entry cannot be joined with a comma when the directory of the config file holds a comma; use an absolute path or move the file")
				}
				entries[i] = rel(p)
				if strings.HasPrefix(entries[i], runConfigAccountPrefix) { // Join cleans ./account:x of a file in the current folder to account:x; keep it a path
					entries[i] = "." + string(filepath.Separator) + entries[i]
				}
			}
		}
		add("personas", flagPersona, strings.Join(entries, ","), "")
	}
	if v := rc.K; v != nil {
		add("k", "k", strconv.Itoa(*v), "")
	}
	return out, nil
}

// applyRunConfig sets the flags the file names that the command line did not give; argument, then environment (for the fields that have
// one), then the file, then the default. A value from the file counts as given afterwards.
func applyRunConfig(fs *pflag.FlagSet, path string) error {
	rc, err := readRunConfig(path)
	if err != nil {
		return err
	}
	list, err := rc.settings(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("run config %s: %w", path, err)
	}
	for _, s := range list {
		if fs.Changed(s.flag) || (s.env != "" && os.Getenv(s.env) != "") {
			continue
		}
		if err := fs.Set(s.flag, s.value); err != nil {
			return fmt.Errorf("run config %s: %s: %w", path, s.field, err)
		}
	}
	return nil
}

// nextToken reads the next token of a JSON document.
func nextToken(dec *json.Decoder) (json.Token, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("read the JSON: %w", err)
	}
	return t, nil
}

// runConfigAccountPrefix starts an entry of personas that names a persona of the account (--persona account:NAME); it is not a file name.
const runConfigAccountPrefix = "account:"
