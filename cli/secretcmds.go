// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The secret commands go through the generated client only. No request or response carries a value: a secret is named
// by the id segment of its reference (the model id of secret://models/{id}), a version by its id, and what comes back
// is the environment and the state.

// revokeSecret builds `revoke secret ID VERSION`.
func revokeSecret(args []string, account *string, format, usage string) (platformInvocation, error) {
	if len(args) != 2 || args[0] == "" || args[1] == "" || strings.Contains(args[0], "/") {
		return nil, fmt.Errorf("usage: robotelos %s", usage)
	}
	id, version := args[0], args[1]
	return func(ctx context.Context, c platformClients, stdout io.Writer) error {
		acct, err := accountOf(ctx, c, *account)
		if err != nil {
			return err
		}
		v, err := c.Secrets.RevokeSecretVersion(ctx, &controlplanev1.RevokeSecretVersionRequest{AccountId: acct, Id: id, VersionId: version})
		if err != nil {
			return err
		}
		return emit(stdout, format, v, func(w io.Writer) error {
			_, err := fmt.Fprintf(w, "secret/%s version %s (%s): %s\n", id, v.GetVersionId(), v.GetEnvironment(), secretStateName(v.GetState()))
			return err
		})
	}, nil
}

// getSecret reads the versions of a secret and their state per environment.
func getSecret(id string) (func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error, error) {
	if strings.Contains(id, "/") {
		return nil, fmt.Errorf("%q is not the id of a secret (the id segment of its reference)", id)
	}
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		s, err := c.Secrets.GetSecret(ctx, &controlplanev1.GetSecretRequest{AccountId: acct, Id: id})
		if err != nil {
			return err
		}
		return emit(stdout, format, s, func(w io.Writer) error {
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			if _, err := fmt.Fprintln(tw, "VERSION\tENVIRONMENT\tSTATE"); err != nil {
				return err
			}
			for _, v := range s.GetVersions() {
				if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\n", v.GetVersionId(), v.GetEnvironment(), secretStateName(v.GetState())); err != nil {
					return err
				}
			}
			return tw.Flush()
		})
	}, nil
}

// secretStateName is the state without the enum prefix: GRANTED, PENDING, REVOKED or UNRESOLVED.
func secretStateName(s controlplanev1.SecretVersionState) string {
	return strings.TrimPrefix(s.String(), "SECRET_VERSION_STATE_")
}
