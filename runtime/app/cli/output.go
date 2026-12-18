// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/devstack"
)

// outputUsage is the help text of the -o flag shared by the list and status commands.
const outputUsage = "output format: text or json (json is for scripts and CI)"

// outputFlag registers -o on a flag set and returns the value pointer.
func outputFlag(flags *pflag.FlagSet) *string {
	return flags.StringP("o", "o", "text", outputUsage)
}

// validateOutput accepts the empty value (text) and the two supported formats.
func validateOutput(format string) error {
	switch format {
	case "", "text", "json":
		return nil
	}
	return fmt.Errorf("unknown output format %q; use text or json", format)
}

// writeJSON writes v as indented JSON followed by a newline.
func writeJSON(w io.Writer, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

// writeDevStatusJSON is the JSON form of "robotelos dev status".
func writeDevStatusJSON(w io.Writer, container string, o devstack.Options) error {
	if container == "" {
		container = "not created"
	}
	return writeJSON(w, map[string]any{
		"container":     container,
		"http":          o.HTTPAddr,
		"grpc":          o.GRPCAddr,
		"postgres_port": o.PostgresPort,
		"web":           o.WebAddr,
		"fleet_grpc":    o.FleetGRPCAddr,
		"control_api":   o.ControlAPIAddr,
	})
}

// contextListJSON is the JSON form of "robotelos context list".
type contextListJSON struct {
	Current  string             `json:"current"`
	Contexts []contextEntryJSON `json:"contexts"`
}

type contextEntryJSON struct {
	Name    string `json:"name"`
	Server  string `json:"server"`
	Project string `json:"project"`
	Current bool   `json:"current"`
}

// writeContextListJSON writes every context with its server and project, and marks the current one.
func writeContextListJSON(w io.Writer, f cliconfig.File) error {
	out := contextListJSON{Current: f.CurrentContext, Contexts: []contextEntryJSON{}}
	for _, name := range f.ContextNames() {
		c, _ := f.Context(name)
		out.Contexts = append(out.Contexts, contextEntryJSON{
			Name: name, Server: f.AddressOf(name), Project: c.Context.Project, Current: name == f.CurrentContext,
		})
	}
	return writeJSON(w, out)
}
