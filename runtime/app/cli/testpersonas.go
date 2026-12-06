// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2ecli"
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
		s, ctx, cancel, err := openSession(ctx, getenv, *explicit, d)
		if err != nil {
			return e2ecli.AccountLookup{}, sessionFailure(err)
		}
		defer cancel()
		defer s.closeAll()
		id, err := accountOf(ctx, platformClients{Accounts: controlplanev1.NewAccountsClient(s.conn)}, account)
		if errors.Is(err, errNoActiveAccount) {
			return e2ecli.AccountLookup{}, fmt.Errorf("%w: %w", e2ecli.ErrAccountUsage, err)
		}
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

// sessionFailure maps a failure to open the session. What the person can fix is a usage error: no login or an expired one, no context,
// a keychain that cannot be read, a certificate that is not trusted (checked first: a url.Error that wraps one also looks like a network
// error). Only a network error or a deadline of the identity provider discovery is an error of the run, and so is a cancel (exit 5 once
// the context is done). Limit: a refresh that fails while the Control API is called reaches here as codes.Unauthenticated, which
// fromAPI keeps as usage: it cannot be told apart from a login the provider refused.
func sessionFailure(err error) error {
	var (
		unknownAuthority x509.UnknownAuthorityError
		invalid          x509.CertificateInvalidError
		hostname         x509.HostnameError
		verification     *tls.CertificateVerificationError
	)
	if errors.As(err, &unknownAuthority) || errors.As(err, &invalid) || errors.As(err, &hostname) || errors.As(err, &verification) {
		return fmt.Errorf("%w: %w", e2ecli.ErrAccountUsage, err)
	}
	var (
		opError  *net.OpError
		dnsError *net.DNSError
		timeout  interface{ Timeout() bool }
	)
	if errors.As(err, &opError) || errors.As(err, &dnsError) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		(errors.As(err, &timeout) && timeout.Timeout()) {
		return err
	}
	return fmt.Errorf("%w: %w", e2ecli.ErrAccountUsage, err)
}
