// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package apiclient lets a client of the Control API (the CLI and the MCP server) call it with a short-lived token of the
// narrowest scope the call needs instead of the caller's whole identity token (ADR-MA-009). For a method that a scope names,
// it asks the token endpoint (Accounts.IssueApiToken), with the identity token, for a token of that one scope for the account
// of the request, keeps it until shortly before it expires, and sends it in place of the identity token. A leaked scoped token
// is worth a few minutes and one scope. A method no scope names, or a request without an account, goes with the identity
// token as before.
//
// A token is the property of the identity that asked for it: the cache is keyed by a hash of the identity token, so a server
// that serves many people over one connection never hands one person's token to another. If the token cannot be had the call
// fails; it does not quietly use the broader identity token. The one exception is a server that offers no tokens (Unimplemented
// or FailedPrecondition): the client then uses the identity token and asks again only after a while.
package apiclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/api/scopes"
)

const (
	// refreshBefore is how long before its expiry a token is replaced, so a call never starts with a token that dies on the way.
	refreshBefore = 30 * time.Second
	// notOfferedFor is how long a server that offers no tokens is left alone.
	notOfferedFor = 5 * time.Minute
	maxCached     = 256
)

// TokenIssuer is the token endpoint: the generated Accounts client satisfies it.
type TokenIssuer interface {
	IssueApiToken(ctx context.Context, in *controlplanev1.IssueApiTokenRequest, opts ...grpc.CallOption) (*controlplanev1.ApiToken, error)
}

// Identity returns the identity provider's access token of the caller of ctx: the CLI's signed-in user, or, for the MCP
// server, the bearer token of the request.
type Identity func(ctx context.Context) (string, error)

// Option configures a Client.
type Option func(*Client)

// WithClock replaces the wall clock, for tests.
func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

type tokenKey struct{}

// TokenFrom returns the API token the interceptor chose for this call, for credentials that attach the authorization.
func TokenFrom(ctx context.Context) (string, bool) {
	t, ok := ctx.Value(tokenKey{}).(string)
	return t, ok && t != ""
}

type entry struct {
	token   string
	expires time.Time
}

// Client holds the issuer, the identity and the cache of tokens.
type Client struct {
	issuer   TokenIssuer // guarded by mu
	identity Identity
	now      func() time.Time

	mu         sync.Mutex
	cache      map[string]entry
	notOffered time.Time
}

// New builds a Client.
func New(issuer TokenIssuer, identity Identity, opts ...Option) *Client {
	c := &Client{issuer: issuer, identity: identity, now: time.Now, cache: map[string]entry{}}
	for _, o := range opts {
		o(c)
	}
	return c
}

type accountRequest interface{ GetAccountId() string }

// SetIssuer attaches the token endpoint once the connection that carries it exists. Until then calls go with the identity token.
func (c *Client) SetIssuer(issuer TokenIssuer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.issuer = issuer
}

// UnaryInterceptor swaps in a scoped token for the methods a scope names.
func (c *Client) UnaryInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		scope, ok := scopes.ForMethod(method)
		r, hasAccount := req.(accountRequest)
		if !ok || !hasAccount || r.GetAccountId() == "" {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		identity, err := c.identity(ctx)
		if err != nil || identity == "" {
			// Not signed in: the call goes on and the server refuses it, where the user is told how to sign in.
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		token, err := c.tokenFor(ctx, identity, r.GetAccountId(), scope)
		if err != nil {
			return err
		}
		if token == "" {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		return invoker(withToken(ctx, token), method, req, reply, cc, opts...)
	}
}

// withToken records the token for credentials that read it, and replaces an authorization header the caller put in the
// outgoing metadata, so the call carries exactly one credential.
func withToken(ctx context.Context, token string) context.Context {
	ctx = context.WithValue(ctx, tokenKey{}, token)
	if md, ok := metadata.FromOutgoingContext(ctx); ok && len(md.Get("authorization")) > 0 {
		md = md.Copy()
		md.Set("authorization", "Bearer "+token)
		ctx = metadata.NewOutgoingContext(ctx, md)
	}
	return ctx
}

func (c *Client) tokenFor(ctx context.Context, identity, account, scope string) (string, error) {
	key := cacheKey(identity, account, scope)
	now := c.now()
	c.mu.Lock()
	if e, ok := c.cache[key]; ok && now.Add(refreshBefore).Before(e.expires) {
		c.mu.Unlock()
		return e.token, nil
	}
	if now.Before(c.notOffered) {
		c.mu.Unlock()
		return "", nil
	}
	issuer := c.issuer
	c.mu.Unlock()
	if issuer == nil {
		return "", nil
	}

	issued, err := issuer.IssueApiToken(ctx, &controlplanev1.IssueApiTokenRequest{AccountId: account, Scopes: []string{scope}})
	if err != nil {
		switch status.Code(err) {
		case codes.Unimplemented, codes.FailedPrecondition:
			c.mu.Lock()
			c.notOffered = now.Add(notOfferedFor)
			c.mu.Unlock()
			return "", nil
		}
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.evict(now)
	c.cache[key] = entry{token: issued.GetAccessToken(), expires: issued.GetExpiresAt().AsTime()}
	return issued.GetAccessToken(), nil
}

// evict drops expired entries and, if the cache is still full, the entry that expires first.
func (c *Client) evict(now time.Time) {
	for k, e := range c.cache {
		if !now.Before(e.expires) {
			delete(c.cache, k)
		}
	}
	for len(c.cache) >= maxCached {
		oldest, first := "", time.Time{}
		for k, e := range c.cache {
			if oldest == "" || e.expires.Before(first) {
				oldest, first = k, e.expires
			}
		}
		delete(c.cache, oldest)
	}
}

// CachedTokens is the number of tokens held, for tests.
func (c *Client) CachedTokens() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.cache)
}

func cacheKey(identity, account, scope string) string {
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:]) + "|" + account + "|" + scope
}

// IdentityFromMetadata is the Identity of a server that forwards its caller's token: the bearer token the caller put in the
// outgoing metadata of ctx. Two authorization values are refused as ambiguous, so a caller can never choose which token is used.
func IdentityFromMetadata(ctx context.Context) (string, error) {
	md, _ := metadata.FromOutgoingContext(ctx)
	values := md.Get("authorization")
	if len(values) != 1 {
		return "", errors.New("apiclient: exactly one authorization value is required")
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
		return "", errors.New("apiclient: the authorization is not a bearer token")
	}
	return strings.TrimSpace(token), nil
}
