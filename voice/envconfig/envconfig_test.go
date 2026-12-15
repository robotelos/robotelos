// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package envconfig_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/envconfig"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// ADR 0047, decision 1: trimmed, then strconv.ParseBool; unset, empty or only spaces is the default; anything else is a
// configuration error that names the variable.
func TestBoolFollowsParseBool(t *testing.T) {
	for _, def := range []bool{false, true} {
		for _, v := range []string{"", " ", "\t \n"} {
			if got, err := envconfig.Bool("X_SWITCH", v, def); err != nil || got != def {
				t.Errorf("%q with default %v: %v, %v; want the default", v, def, got, err)
			}
		}
	}
	for v, want := range map[string]bool{
		"1": true, "t": true, "T": true, "TRUE": true, "true": true, "True": true, " true ": true, "\t1\n": true,
		"0": false, "f": false, "F": false, "FALSE": false, "false": false, "False": false, " 0 ": false,
	} {
		if got, err := envconfig.Bool("X_SWITCH", v, !want); err != nil || got != want {
			t.Errorf("%q: %v, %v; want %v", v, got, err, want)
		}
	}
	for _, v := range []string{"yes", "no", "on", "off", "TRUE1", "maybe", "tru e"} {
		got, err := envconfig.Bool("X_SWITCH", v, false)
		if err == nil || got || !strings.Contains(err.Error(), "X_SWITCH") {
			t.Errorf("%q: %v, %v; want a refusal that names X_SWITCH", v, got, err)
		}
		if envconfig.ExitStatus(err) != 2 {
			t.Errorf("%q: exit status %d, want 2", v, envconfig.ExitStatus(err))
		}
	}
}

// The switch that allows a control API without a token is parsed whether or not a token is set, so a typo is refused
// even where it would have no effect (issue #482).
func TestTokenOrInsecure(t *testing.T) {
	const why = "the API starts calls"
	cases := []struct {
		name      string
		vars      map[string]string
		wantToken string
		wantErr   string // empty: no error
	}{
		{"token", map[string]string{"T_TOKEN": "s3cret"}, "s3cret", ""},
		{"token and insecure off", map[string]string{"T_TOKEN": "s3cret", "T_INSECURE": "false"}, "s3cret", ""},
		{"token and insecure on", map[string]string{"T_TOKEN": "s3cret", "T_INSECURE": "1"}, "s3cret", ""},
		{"token and an unrecognised insecure", map[string]string{"T_TOKEN": "s3cret", "T_INSECURE": "yes"}, "", "T_INSECURE"},
		{"no token, insecure 1", map[string]string{"T_INSECURE": "1"}, "", ""},
		{"no token, insecure TRUE with spaces", map[string]string{"T_INSECURE": " TRUE "}, "", ""},
		{"no token, insecure t", map[string]string{"T_INSECURE": "t"}, "", ""},
		{"no token, insecure yes", map[string]string{"T_INSECURE": "yes"}, "", "T_INSECURE"},
		{"no token, insecure TRUE1", map[string]string{"T_INSECURE": "TRUE1"}, "", "T_INSECURE"},
		{"no token, insecure only spaces", map[string]string{"T_INSECURE": "  "}, "", "T_TOKEN is required"},
		{"no token, insecure false", map[string]string{"T_INSECURE": "0"}, "", "T_TOKEN is required"},
		{"nothing set", map[string]string{}, "", "T_TOKEN is required"},
	}
	for _, c := range cases {
		token, err := envconfig.TokenOrInsecure(env(c.vars), "T_TOKEN", "T_INSECURE", why)
		switch {
		case c.wantErr == "" && (err != nil || token != c.wantToken):
			t.Errorf("%s: %q, %v; want %q and no error", c.name, token, err, c.wantToken)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: %q, %v; want an error containing %q", c.name, token, err, c.wantErr)
		case c.wantErr != "" && envconfig.ExitStatus(err) != 2:
			t.Errorf("%s: exit status %d, want 2 for a configuration error", c.name, envconfig.ExitStatus(err))
		case c.wantErr != "" && strings.Contains(err.Error(), "s3cret"):
			t.Errorf("%s: the error repeats the token: %v", c.name, err)
		}
	}
	if _, err := envconfig.TokenOrInsecure(env(nil), "T_TOKEN", "T_INSECURE", why); err == nil || !strings.Contains(err.Error(), why) {
		t.Errorf("the refusal says why the token is needed: %v", err)
	}
}

// ADR 0045, decision 5: 0 for success, 2 for a configuration error found before the program listens (also wrapped), 1
// for any other error.
func TestExitStatus(t *testing.T) {
	cfg := envconfig.Wrap(errors.New("ROBOTELOS_VOICE_BARGE_IN is \"maybe\""))
	for _, c := range []struct {
		name string
		err  error
		want int
	}{
		{"success", nil, 0},
		{"configuration", cfg, 2},
		{"wrapped configuration", fmt.Errorf("voice-caller: %w", cfg), 2},
		{"configuration made with Errorf", envconfig.Errorf("%s is required", "LIVEKIT_URL"), 2},
		{"runtime", errors.New("listen tcp: address in use"), 1},
	} {
		if got := envconfig.ExitStatus(c.err); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if envconfig.Wrap(nil) != nil {
		t.Error("Wrap(nil) must be nil, so that a call without an error stays without one")
	}
	inner := errors.New("inner")
	if !errors.Is(envconfig.Wrap(inner), inner) || envconfig.Wrap(inner).Error() != "inner" {
		t.Error("Wrap keeps the message and the chain of the error")
	}
}
