// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"golang.org/x/oauth2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/apiclient"
	"github.com/robotelos/robotelos/runtime/internal/cliauth"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// commandTimeout bounds one whole API command, including sign-in refresh.
const commandTimeout = 30 * time.Second

// deps are the collaborators that touch the outside world, so tests can replace them.
type deps struct {
	store       cliauth.Store
	login       func(context.Context, cliauth.Config, io.Writer) (*oauth2.Token, error)
	tokenSource func(context.Context, cliauth.Config, cliauth.Store, string) (oauth2.TokenSource, error)
	// stdinIsTerminal says whether a person can answer a question on standard input; nil means no.
	stdinIsTerminal func() bool
}

func defaultDeps() deps {
	return deps{store: cliauth.NewKeyringStore(), login: cliauth.Login, tokenSource: cliauth.TokenSource, stdinIsTerminal: stdinIsTerminal}
}

// tokenCreds sends the access token as a bearer credential on every call.
// The token is fetched per call, so a refreshed token is picked up.
type tokenCreds struct {
	source oauth2.TokenSource
	secure bool
}

func (c tokenCreds) GetRequestMetadata(ctx context.Context, _ ...string) (map[string]string, error) {
	// A call that has a scope carries the short-lived token the interceptor obtained for it, and no other credential.
	if api, ok := apiclient.TokenFrom(ctx); ok {
		return map[string]string{"authorization": "Bearer " + api}, nil
	}
	token, err := c.source.Token()
	if err != nil {
		return nil, fmt.Errorf("obtain an access token: %w", err)
	}
	return map[string]string{"authorization": token.Type() + " " + token.AccessToken}, nil
}

// RequireTransportSecurity is false only for loopback, where the token never leaves the machine.
func (c tokenCreds) RequireTransportSecurity() bool { return c.secure }

// tokenSourceOf is how a context proves who the user is: the token of robotelos login, or the token a file or a variable holds.
func tokenSourceOf(ctx context.Context, r cliconfig.Resolved, getenv func(string) string, d deps) (oauth2.TokenSource, error) {
	if r.Login {
		source, err := d.tokenSource(ctx, cliauth.Config{Issuer: r.Issuer, ClientID: r.ClientID}, d.store, r.Name)
		if err != nil {
			return nil, fmt.Errorf("context %q: %w", r.Name, err)
		}
		return source, nil
	}
	token, err := r.Token(getenv)
	if err != nil {
		return nil, err
	}
	return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token, TokenType: "Bearer"}), nil
}

// dialWith opens the connection to the Control API of a context as its signed-in user; every service of the API
// (accounts, agents, deployments, promotions, fleets, models) uses it.
func dialWith(r cliconfig.Resolved, source oauth2.TokenSource) (*grpc.ClientConn, func(), error) {
	if r.API == "" {
		return nil, nil, fmt.Errorf("context %q has no Control API address; add one with `robotelos context set %s --api ADDR`", r.Name, r.Name)
	}
	loopback, err := netaddr.IsLoopback(r.API)
	if err != nil {
		return nil, nil, fmt.Errorf("context %q: %w", r.Name, err)
	}
	// The token travels on every call: cleartext is for the local machine only.
	transport := grpc.WithTransportCredentials(insecure.NewCredentials())
	if !loopback || r.CAFile != "" {
		creds := credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
		if r.CAFile != "" {
			creds, err = credentials.NewClientTLSFromFile(r.CAFile, "")
			if err != nil {
				return nil, nil, fmt.Errorf("context %q: load the CA certificate %s: %w", r.Name, r.CAFile, err)
			}
		}
		transport = grpc.WithTransportCredentials(creds)
	}
	// For the methods that have a scope the CLI uses a short-lived token of that one scope, not the identity token (ADR-MA-009).
	scoped := apiclient.New(nil, func(context.Context) (string, error) {
		t, err := source.Token()
		if err != nil {
			return "", fmt.Errorf("get the token: %w", err)
		}
		return t.AccessToken, nil
	})
	conn, err := grpc.NewClient(r.API, transport, grpc.WithPerRPCCredentials(tokenCreds{source: source, secure: !loopback || r.CAFile != ""}),
		grpc.WithChainUnaryInterceptor(scoped.UnaryInterceptor()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler())) // sends the command's trace to the API
	if err != nil {
		return nil, nil, fmt.Errorf("context %q: connect to %s: %w", r.Name, r.API, err)
	}
	scoped.SetIssuer(controlplanev1.NewAccountsClient(conn))
	return conn, func() { _ = conn.Close() }, nil
}

// apiError reports a Control API failure as its status code and message.
func apiError(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	return fmt.Errorf("%s: %s", st.Code(), st.Message())
}

// session is an open connection to the Control API of a context, with what the commands that also speak plain HTTP to
// the same server (the credential intake) need: the resolved context and the token.
type session struct {
	conn     *grpc.ClientConn
	closeAll func()
	resolved cliconfig.Resolved
	source   oauth2.TokenSource
}

// openSession resolves the context and connects, after the arguments were validated, so a usage error never opens a
// connection. The returned context ends with the command's time limit; call cancel and close when done.
func openSession(ctx context.Context, getenv func(string) string, explicit string, d deps) (*session, context.Context, context.CancelFunc, error) {
	path, err := cliconfig.DefaultPath(getenv)
	if err != nil {
		return nil, nil, nil, err
	}
	file, err := cliconfig.Load(path)
	if err != nil {
		return nil, nil, nil, err
	}
	resolved, err := file.Resolve(explicit, getenv)
	if err != nil {
		return nil, nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	source, err := tokenSourceOf(ctx, resolved, getenv, d)
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	conn, closeConn, err := dialWith(resolved, source)
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	return &session{conn: conn, closeAll: closeConn, resolved: resolved, source: source}, ctx, cancel, nil
}

// openContext is openSession for the commands that need the connection only.
func openContext(ctx context.Context, getenv func(string) string, explicit string, d deps) (*grpc.ClientConn, func(), context.Context, context.CancelFunc, error) {
	s, ctx, cancel, err := openSession(ctx, getenv, explicit, d)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return s.conn, s.closeAll, ctx, cancel, nil
}

// runAPICommand resolves the context, validates the arguments, then calls the API.
// Arguments are checked first so a usage error never opens a connection.
func runAPICommand(ctx context.Context, invoke invocation, stdout io.Writer, getenv func(string) string, explicit string, d deps) error {
	conn, closeConn, ctx, cancel, err := openContext(ctx, getenv, explicit, d)
	if err != nil {
		return err
	}
	defer cancel()
	defer closeConn()
	if err := invoke(ctx, apiRuntime{Accounts: controlplanev1.NewAccountsClient(conn), Getenv: getenv}, stdout); err != nil {
		return apiError(err)
	}
	return nil
}
