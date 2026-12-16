// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package envconfig holds what the voice programs (voice-gateway, voice-caller) share to read their environment: the
// boolean rule of ADR 0047 (decision 1), the token-or-insecure check of their control APIs, and the configuration error
// that maps to exit status 2 (ADR 0045, decision 5), and the table of the settings renamed to ROBOTELOS_VOICE_* with the
// check that refuses an old name still set (ADR 0047, decision 5, issue #483). It carries no build tag, so its tests run without the native
// libraries the programs need.
package envconfig

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Error is a configuration problem found before the program listens. The program exits 2 for it and 1 for any other
// error (ExitStatus).
type Error struct{ err error }

func (e *Error) Error() string { return e.err.Error() }
func (e *Error) Unwrap() error { return e.err }

// Wrap marks err as a configuration error; nil stays nil.
func Wrap(err error) error {
	if err == nil {
		return nil
	}
	return &Error{err}
}

// Errorf is fmt.Errorf marked as a configuration error.
func Errorf(format string, args ...any) error { return &Error{fmt.Errorf(format, args...)} }

// Bool reads the boolean setting name from its value (ADR 0047, decision 1): surrounding spaces are trimmed; unset,
// empty or only spaces is def; otherwise strconv.ParseBool decides, and a value it refuses is a configuration error that
// names the setting. The bad value is quoted in the error; a boolean is not a secret.
func Bool(name, value string, def bool) (bool, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, Errorf("%s must be true or false (1, t, T, TRUE, true, True or 0, f, F, FALSE, false, False), got %q", name, v)
	}
	return b, nil
}

// TokenOrInsecure returns the bearer token a control API requires (tokenName). insecureName, a boolean that defaults to
// false, allows the API without one, for a closed local experiment. The switch is parsed whether or not a token is set,
// so an unrecognised value is refused even where it would have no effect. why says what the token protects.
func TokenOrInsecure(getenv func(string) string, tokenName, insecureName, why string) (string, error) {
	insecure, err := Bool(insecureName, getenv(insecureName), false)
	if err != nil {
		return "", err
	}
	token := getenv(tokenName)
	if token == "" && !insecure {
		return "", Errorf("%s is required: %s; set %s=true only for a closed local experiment", tokenName, why, insecureName)
	}
	return token, nil
}

// ExitStatus maps what a voice program's run returned to its exit status (ADR 0045, decision 5): 0 without an error, 2
// for a configuration error, 1 for any other error.
func ExitStatus(err error) int {
	var cfgErr *Error
	switch {
	case err == nil:
		return 0
	case errors.As(err, &cfgErr):
		return 2
	default:
		return 1
	}
}
