// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/robotelos/robotelos/runtime/internal/cliauth"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

// resolveLoginContext finds the context and checks that it signs in with robotelos login.
func resolveLoginContext(getenv func(string) string, explicit string) (cliconfig.Resolved, error) {
	path, err := cliconfig.DefaultPath(getenv)
	if err != nil {
		return cliconfig.Resolved{}, err
	}
	file, err := cliconfig.Load(path)
	if err != nil {
		return cliconfig.Resolved{}, err
	}
	resolved, err := file.Resolve(explicit, getenv)
	if err != nil {
		return cliconfig.Resolved{}, err
	}
	if !resolved.Login {
		return cliconfig.Resolved{}, fmt.Errorf("context %q uses a static token (token-file or token-env), not robotelos login; set it up with `robotelos context set %s --api ADDR --issuer URL --login`", resolved.Name, resolved.Name)
	}
	return resolved, nil
}

// loginCommand signs in with the device flow and keeps the refresh token in the OS keychain.
func loginCommand(ctx context.Context, args []string, stdout io.Writer, getenv func(string) string, explicit string, d deps) error {
	if len(args) != 0 {
		return errors.New("usage: robotelos login")
	}
	resolved, err := resolveLoginContext(getenv, explicit)
	if err != nil {
		return err
	}
	token, err := d.login(ctx, cliauth.Config{Issuer: resolved.Issuer, ClientID: resolved.ClientID}, stdout)
	if err != nil {
		return err
	}
	if token.RefreshToken == "" {
		return errors.New("the identity provider issued no refresh token, so the login cannot be kept; check that the client may use refresh tokens")
	}
	if err := d.store.Save(resolved.Name, token.RefreshToken); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "Logged in to context %s.\n", resolved.Name)
	return err
}

// logoutCommand forgets the stored login of a context. It does not revoke the session at the identity provider.
func logoutCommand(args []string, stdout io.Writer, getenv func(string) string, explicit string, d deps) error {
	if len(args) != 0 {
		return errors.New("usage: robotelos logout")
	}
	resolved, err := resolveLoginContext(getenv, explicit)
	if err != nil {
		return err
	}
	if err := d.store.Delete(resolved.Name); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "Logged out of context %s.\n", resolved.Name)
	return err
}
