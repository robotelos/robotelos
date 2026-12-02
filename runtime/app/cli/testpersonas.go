// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/e2ecli"
)

// personaPageSize is the largest page the Control API serves.
const personaPageSize = 100

// maxPersonaPages bounds the walk through the pages of one name, so that a server that never ends its pages cannot hold the command.
const maxPersonaPages = 1000

// accountPersonaLister reads the personas of an account:NAME entry of robotelos test run with the login of the command line. It opens one
// session for all names, asks every page of ListPersonas for each name (the server matches a part of the name or the description; the
// caller picks the exact name), and closes the connection before the run starts. explicit is the value of --context, read when called.
func accountPersonaLister(getenv func(string) string, explicit *string, d deps) e2ecli.AccountLister {
	return func(ctx context.Context, account string, names []string) (e2ecli.AccountLookup, error) {
		usage := func(err error) error { return fmt.Errorf("%w: %w", e2ecli.ErrAccountUsage, err) }
		s, ctx, cancel, err := openSession(ctx, getenv, *explicit, d)
		if err != nil {
			return e2ecli.AccountLookup{}, usage(err)
		}
		defer cancel()
		defer s.closeAll()
		id, err := accountOf(ctx, platformClients{Accounts: controlplanev1.NewAccountsClient(s.conn)}, account)
		if err != nil {
			return e2ecli.AccountLookup{}, fromAPI(err, "find the account")
		}
		client := controlplanev1.NewPersonasClient(s.conn)
		out := e2ecli.AccountLookup{AccountID: id, Matches: map[string][]*controlplanev1.Persona{}}
		for _, name := range names {
			token := ""
			for range maxPersonaPages {
				r, err := client.ListPersonas(ctx, &controlplanev1.ListPersonasRequest{AccountId: id, Query: name, PageSize: personaPageSize, PageToken: token})
				if err != nil {
					return e2ecli.AccountLookup{}, fromAPI(err, "list the personas of account "+id)
				}
				out.Matches[name] = append(out.Matches[name], r.GetPersonas()...)
				if token = r.GetNextPageToken(); token == "" {
					break
				}
			}
			if token != "" {
				return e2ecli.AccountLookup{}, fmt.Errorf("list the personas of account %s: more than %d pages for %q", id, maxPersonaPages, name)
			}
		}
		return out, nil
	}
}

// fromAPI maps a Control API failure: what the person can fix is a usage error, anything else an error of the run.
func fromAPI(err error, what string) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s: %w", what, err)
	}
	switch status.Code(err) {
	case codes.PermissionDenied, codes.NotFound, codes.Unauthenticated, codes.InvalidArgument, codes.FailedPrecondition:
		return fmt.Errorf("%w: %s: %w", e2ecli.ErrAccountUsage, what, apiError(err))
	}
	if _, ok := status.FromError(err); ok {
		return fmt.Errorf("%s: %w", what, apiError(err))
	}
	return fmt.Errorf("%s: %w", what, err)
}
