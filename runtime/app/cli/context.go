// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"

	"github.com/spf13/cobra"
)

const contextUsage = `robotelos context manages which Robotelos instance the CLI talks to, like kubectl contexts.

Usage:
  robotelos context list                                 list the contexts; * marks the current one
  robotelos context current                              print the context that commands would use
  robotelos context use <name>                           make a context current
  robotelos context set <name> (--server ADDR | --api ADDR) (--token-file PATH | --token-env VAR | --login --issuer URL)
                      [--web URL] [--client-id ID] [--ca-file PATH] [--project SLUG] [--use]
                                                      add or replace a context and its instance
  robotelos context delete <name>                        remove a context from this machine

The context is chosen by --context NAME, then ROBOTELOS_CONTEXT, then current-context.
The config file is ~/.robotelos/config, or the path in ROBOTELOS_CONFIG. Tokens are never stored in it:
--token-file names a file that holds the token, and --token-env names an environment variable.
`

func listContexts(path string, stdout io.Writer, format string) error {
	f, err := cliconfig.Load(path)
	if err != nil {
		return err
	}
	if format == "json" {
		return writeContextListJSON(stdout, f)
	}
	if len(f.Contexts) == 0 {
		_, err := fmt.Fprintf(stdout, "no contexts in %s; add one with robotelos context set\n", path)
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "CURRENT\tNAME\tSERVER\tPROJECT")
	for _, name := range f.ContextNames() {
		c, _ := f.Context(name)
		mark := ""
		if name == f.CurrentContext {
			mark = "*"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", mark, name, f.AddressOf(name), c.Context.Project)
	}
	return w.Flush()
}

func currentContext(path string, stdout io.Writer, getenv func(string) string, explicit string) error {
	f, err := cliconfig.Load(path)
	if err != nil {
		return err
	}
	r, err := f.Resolve(explicit, getenv)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, r.Name)
	return err
}

func useContext(path string, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: robotelos context use <name>")
	}
	f, err := cliconfig.Load(path)
	if err != nil {
		return err
	}
	if err := f.UseContext(args[0]); err != nil {
		return err
	}
	return cliconfig.Save(path, f)
}

func setContext(cmd *cobra.Command) func(string, []string) error {
	flags := cmd.Flags()
	server := flags.String("server", "", "address of the instance, for example https://robotelos.example.com or 127.0.0.1:8788")
	tokenFile := flags.String("token-file", "", "file that contains the bearer token")
	tokenEnv := flags.String("token-env", "", "environment variable that contains the bearer token")
	api := flags.String("api", "", "Control API (gRPC) address, for example api.robotelos.example.com:443 or 127.0.0.1:8787")
	web := flags.String("web", "", "address of the accounts server over HTTP, for the credential intake, for example https://robotelos.example.com")
	issuer := flags.String("issuer", "", "OIDC issuer URL that robotelos login signs in at")
	clientID := flags.String("client-id", "", "OIDC public client for robotelos login (default "+cliconfig.DefaultClientID+")")
	caFile := flags.String("ca-file", "", "CA certificate that signed the Control API certificate")
	login := flags.Bool("login", false, "use robotelos login (device flow, OS keychain) instead of a token file or variable")
	project := flags.String("project", "", "project (team account) to run in")
	use := flags.Bool("use", false, "make this context current")
	return func(path string, positional []string) error {
		if len(positional) != 1 {
			return errors.New("usage: robotelos context set <name> --server ADDR (--token-file PATH | --token-env VAR)")
		}
		name := positional[0]

		user := cliconfig.User{TokenEnv: strings.TrimSpace(*tokenEnv), Login: *login}
		cluster := cliconfig.Cluster{
			Server: strings.TrimSpace(*server), API: strings.TrimSpace(*api), Web: strings.TrimSpace(*web), Issuer: strings.TrimSpace(*issuer), ClientID: strings.TrimSpace(*clientID),
		}
		if *caFile != "" {
			abs, err := filepath.Abs(*caFile)
			if err != nil {
				return fmt.Errorf("resolve CA file: %w", err)
			}
			cluster.CAFile = abs
		}
		if *tokenFile != "" {
			abs, err := filepath.Abs(*tokenFile)
			if err != nil {
				return fmt.Errorf("resolve token file: %w", err)
			}
			user.TokenFile = abs
		}

		f, err := cliconfig.Load(path)
		if err != nil {
			return err
		}
		if err := f.SetContext(name, cluster, user, strings.TrimSpace(*project)); err != nil {
			return err
		}
		if *use {
			if err := f.UseContext(name); err != nil {
				return err
			}
		}
		return cliconfig.Save(path, f)
	}
}

func deleteContext(path string, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: robotelos context delete <name>")
	}
	f, err := cliconfig.Load(path)
	if err != nil {
		return err
	}
	if err := f.DeleteContext(args[0]); err != nil {
		return err
	}
	if err := cliconfig.Save(path, f); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "deleted context", args[0])
	return err
}
