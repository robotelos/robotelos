// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package roles runs the roles of a server program. A Robotelos server (the control plane, the data
// plane) is one process that runs the roles named in one environment variable; this package parses
// that list and runs the roles together so that every program behaves alike. Decision: docs/adr/0011.
package roles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Role is one thing a server program does. Run blocks until ctx ends or the role fails.
type Role struct {
	Name string
	Run  func(ctx context.Context) error
}

// Spec describes the roles a program knows and the variable that names them.
type Spec struct {
	Var     string   // the environment variable, named in every error
	Known   []string // the valid role names
	Default string   // the role run when the variable is empty
}

// Parse reads the comma separated role list. Empty means the default role. Names are case
// insensitive. An unknown, empty or repeated entry is an error, so a misspelling cannot silently
// leave a role out.
func (s Spec) Parse(list string) ([]string, error) {
	if strings.TrimSpace(list) == "" {
		return []string{s.Default}, nil
	}
	var out []string
	seen := map[string]bool{}
	for part := range strings.SplitSeq(list, ",") {
		r := strings.ToLower(strings.TrimSpace(part))
		switch {
		case r == "":
			return nil, fmt.Errorf("%s: %q has an empty entry; valid roles are %s", s.Var, list, strings.Join(s.Known, ", "))
		case !slices.Contains(s.Known, r):
			return nil, fmt.Errorf("%s: unknown role %q; valid roles are %s", s.Var, r, strings.Join(s.Known, ", "))
		case seen[r]:
			return nil, fmt.Errorf("%s: role %q is listed twice", s.Var, r)
		}
		seen[r] = true
		out = append(out, r)
	}
	return out, nil
}

// Run runs every role at once. The first role to end, with an error or without one while the
// process was meant to run, stops the others, and Run returns only after every role has stopped.
// A clean stop (ctx ended, every role returned nil) returns nil.
func Run(ctx context.Context, roles []Role) error {
	if len(roles) == 0 {
		return errors.New("roles: no role to run")
	}
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(roles))
	for _, r := range roles {
		go func() { results <- result{r.Name, r.Run(rctx)} }()
	}
	var errs []error
	for range roles {
		res := <-results
		switch {
		case res.err != nil:
			errs = append(errs, fmt.Errorf("role %s: %w", res.name, res.err))
		case rctx.Err() == nil:
			errs = append(errs, fmt.Errorf("role %s exited while the process was meant to run", res.name))
		}
		cancel() // the first to end stops the rest
	}
	return errors.Join(errs...) // every role has reported, so every role has stopped
}
