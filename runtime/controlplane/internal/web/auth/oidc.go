// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package auth implements the browser-facing OIDC login boundary for Robotelos.
// Identity credentials remain with the configured OpenID Provider; Robotelos
// stores only a server-side session and its own user identity.
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/accountapi"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

const (
	stateCookie    = "robotelos_oidc_state"
	nonceCookie    = "robotelos_oidc_nonce"
	verifierCookie = "robotelos_oidc_verifier"
	nextCookie     = "robotelos_oidc_next"
	userIDKey      = "robotelos_user_id"
	emailKey       = "robotelos_email"
	displayNameKey = "robotelos_display_name"
)

// Config contains the relying-party settings for one OIDC issuer.
type Config struct {
	Issuer            string
	ClientID          string
	ClientSecret      string
	RedirectURL       string
	CookieSecure      bool
	ProtocolJWTSecret []byte
	// ProtocolSigner, when set, signs conversation tokens asymmetrically and the secret is not used for them.
	ProtocolSigner      conversationaccess.Signer
	ProtocolJWTIssuer   string
	ProtocolJWTAudience string
	// ProtocolFleets resolves the fleet a conversation token is for. Without it no conversation token is issued.
	ProtocolFleets conversationaccess.FleetResolver
	// Extensions add services (agents, deployments, ...) to the Control API.
	Extensions []Extension
	// Bearer verifies an access token and names its user, for the routes of an extension that accept one (the credential
	// intake serves the CLI that way). Without it such routes accept the browser session only.
	Bearer func(ctx context.Context, rawToken string) (apiidentity.Principal, error)
	// Serving, when set, keeps the in-process gRPC server behind the REST gateway running until it ends, rather than
	// until the ctx of Handler ends: a role that drains after its stop signal still answers the Control API's REST
	// routes, and stops that server after its HTTP Shutdown. Without it the ctx of Handler stops it.
	Serving context.Context
	// ServingStopBound bounds the stop of that in-process gRPC server once Serving ends: it drains for most of the
	// bound, then is stopped hard (shutdown.StopGRPC). 0 means DefaultServingStopBound; a negative bound is refused. A
	// role that awaits the stop under a close deadline sets it shorter than that deadline.
	ServingStopBound time.Duration
}

// Handler discovers and validates the configured OIDC provider and returns
// the browser auth routes, and a channel that is closed once the in-process Control API gRPC server behind them has
// stopped (within Config.ServingStopBound of the end of Config.Serving). The database must already have the web identity
// migration applied and the pool must use a restricted application role.
func Handler(ctx context.Context, cfg Config, pool *pgxpool.Pool, accountService *accounts.Service, logger *slog.Logger) (http.Handler, <-chan struct{}, error) {
	if pool == nil {
		return nil, nil, errors.New("PostgreSQL pool is required")
	}
	if accountService == nil {
		return nil, nil, errors.New("account service is required")
	}
	store := pgxstore.NewWithConfig(pool, pgxstore.Config{TableName: "robotelos_web_sessions"})
	return newHandler(ctx, cfg, store, accountService, accountService, logger)
}

// identityProvisioner is the part of the account service the callback needs.
type identityProvisioner interface {
	ProvisionIdentity(ctx context.Context, issuer, subject, email, displayName string) (accounts.User, error)
}

// newHandler builds the routes on an injected session store and identity provisioner, so tests need no database.
func newHandler(ctx context.Context, cfg Config, store scs.Store, accountService *accounts.Service, identities identityProvisioner, logger *slog.Logger) (http.Handler, <-chan struct{}, error) {
	if strings.TrimSpace(cfg.Issuer) == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.RedirectURL == "" {
		return nil, nil, errors.New("OIDC issuer, client ID, client secret, and redirect URL are required")
	}
	if store == nil {
		return nil, nil, errors.New("session store is required")
	}
	serving := cfg.Serving
	if serving == nil {
		serving = ctx
	}
	if accountService == nil {
		return nil, nil, errors.New("account service is required")
	}
	redirect, err := url.Parse(cfg.RedirectURL)
	if err != nil || redirect.Host == "" || redirect.Path != "/auth/callback" {
		return nil, nil, errors.New("OIDC redirect URL must be an absolute URL ending in /auth/callback")
	}
	localHTTP := redirect.Scheme == "http" && (redirect.Hostname() == "localhost" || redirect.Hostname() == "127.0.0.1")
	if redirect.Scheme != "https" && !localHTTP {
		return nil, nil, errors.New("OIDC redirect URL must use HTTPS (HTTP is allowed only on localhost for development)")
	}
	if redirect.Scheme == "https" && !cfg.CookieSecure {
		return nil, nil, errors.New("secure session cookies are required when the OIDC redirect uses HTTPS")
	}
	if logger == nil {
		logger = slog.Default()
	}
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("discover OIDC issuer: %w", err)
	}
	oauth := oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  cfg.RedirectURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID})
	sessions := scs.New()
	sessions.Store = store
	sessions.Cookie.Name = "robotelos_session"
	if cfg.CookieSecure {
		sessions.Cookie.Name = "__Host-robotelos_session"
	}
	sessions.Cookie.Path = "/"
	sessions.Cookie.HttpOnly = true
	sessions.Cookie.SameSite = http.SameSiteLaxMode
	sessions.Cookie.Secure = cfg.CookieSecure
	sessions.HashTokenInStore = true
	sessions.Lifetime = 12 * time.Hour
	sessions.IdleTimeout = 30 * time.Minute

	mux := http.NewServeMux()
	conversationTokens, err := conversationaccess.New(accountService, conversationaccess.Config{
		Signer: cfg.ProtocolSigner, Secret: cfg.ProtocolJWTSecret, Fleets: cfg.ProtocolFleets, Issuer: cfg.ProtocolJWTIssuer, Audience: cfg.ProtocolJWTAudience,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("configure conversation access: %w", err)
	}
	accountAPI, err := accountapi.New(accountService, logger, accountapi.WithConversationAccess(conversationTokens))
	if err != nil {
		return nil, nil, fmt.Errorf("configure account Control API: %w", err)
	}
	controlMux, stopped, err := newControlGateway(ctx, serving, cfg.ServingStopBound, sessions, cfg.CookieSecure, accountAPI, logger, cfg.Extensions...)
	if err != nil {
		return nil, nil, fmt.Errorf("configure account Control API gateway: %w", err)
	}
	mux.Handle("/api/v1/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !requestFromSameOrigin(r, redirect) {
			http.Error(w, "request origin is not allowed", http.StatusForbidden)
			return
		}
		controlMux.ServeHTTP(w, r)
	}))
	principal := requestPrincipal(sessions, redirect, cfg.Bearer)
	for _, e := range cfg.Extensions {
		if e.RegisterRoutes != nil {
			e.RegisterRoutes(mux, principal)
		}
	}
	mux.HandleFunc("GET /auth/login", func(w http.ResponseWriter, r *http.Request) {
		state := uuid.NewString()
		nonce := uuid.NewString()
		pkceVerifier := oauth2.GenerateVerifier()
		setFlowCookie(w, stateCookie, state, cfg.CookieSecure)
		setFlowCookie(w, nonceCookie, nonce, cfg.CookieSecure)
		setFlowCookie(w, verifierCookie, pkceVerifier, cfg.CookieSecure)
		setFlowCookie(w, nextCookie, safeNextPath(r.URL.Query().Get("next")), cfg.CookieSecure)
		http.Redirect(w, r, oauth.AuthCodeURL(state,
			oauth2.S256ChallengeOption(pkceVerifier),
			oidc.Nonce(nonce)), http.StatusSeeOther)
	})
	mux.HandleFunc("GET /auth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("error") != "" {
			clearFlowCookies(w, cfg.CookieSecure)
			http.Error(w, "identity provider sign-in failed", http.StatusUnauthorized)
			return
		}
		state, okState := readFlowCookie(r, stateCookie)
		nonce, okNonce := readFlowCookie(r, nonceCookie)
		pkceVerifier, okVerifier := readFlowCookie(r, verifierCookie)
		if !okState || !okNonce || !okVerifier || subtle.ConstantTimeCompare([]byte(state), []byte(r.URL.Query().Get("state"))) != 1 {
			clearFlowCookies(w, cfg.CookieSecure)
			http.Error(w, "invalid or expired sign-in state", http.StatusBadRequest)
			return
		}
		next, _ := readFlowCookie(r, nextCookie)
		clearFlowCookies(w, cfg.CookieSecure)
		token, err := oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(pkceVerifier))
		if err != nil {
			logger.WarnContext(r.Context(), "OIDC code exchange failed", "error", err)
			http.Error(w, "sign-in could not be completed", http.StatusUnauthorized)
			return
		}
		rawIDToken, ok := token.Extra("id_token").(string)
		if !ok || rawIDToken == "" {
			http.Error(w, "identity provider returned no ID token", http.StatusUnauthorized)
			return
		}
		idToken, err := verifier.Verify(r.Context(), rawIDToken)
		if err != nil || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(nonce)) != 1 {
			logger.WarnContext(r.Context(), "OIDC ID token validation failed", "error", err)
			http.Error(w, "identity provider response was invalid", http.StatusUnauthorized)
			return
		}
		var claims struct {
			Email         string `json:"email"`
			EmailVerified bool   `json:"email_verified"`
			Name          string `json:"name"`
			PreferredName string `json:"preferred_username"`
		}
		if err := idToken.Claims(&claims); err != nil || !claims.EmailVerified || strings.TrimSpace(claims.Email) == "" {
			http.Error(w, "a verified email address is required", http.StatusForbidden)
			return
		}
		name := strings.TrimSpace(claims.Name)
		if name == "" {
			name = strings.TrimSpace(claims.PreferredName)
		}
		user, err := identities.ProvisionIdentity(r.Context(), idToken.Issuer, idToken.Subject, claims.Email, name)
		if err != nil {
			logger.ErrorContext(r.Context(), "provision Robotelos identity", "error", err)
			http.Error(w, "account could not be initialized", http.StatusInternalServerError)
			return
		}
		if err := sessions.RenewToken(r.Context()); err != nil {
			logger.ErrorContext(r.Context(), "renew session token", "error", err)
			http.Error(w, "sign-in could not be completed", http.StatusInternalServerError)
			return
		}
		sessions.Put(r.Context(), userIDKey, user.ID)
		sessions.Put(r.Context(), emailKey, user.Email)
		sessions.Put(r.Context(), displayNameKey, user.DisplayName)
		redirectToNext(w, r, next)
	})
	mux.HandleFunc("POST /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if !requestFromSameOrigin(r, redirect) {
			http.Error(w, "request origin is not allowed", http.StatusForbidden)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid logout request", http.StatusBadRequest)
			return
		}
		if err := sessions.Destroy(r.Context()); err != nil {
			logger.ErrorContext(r.Context(), "destroy session", "error", err)
			http.Error(w, "logout could not be completed", http.StatusInternalServerError)
			return
		}
		redirectToNext(w, r, r.FormValue("next"))
	})
	return sessions.LoadAndSave(mux), stopped, nil
}

func requestFromSameOrigin(r *http.Request, redirect *url.URL) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Scheme, redirect.Scheme) && strings.EqualFold(parsed.Host, redirect.Host)
}

func setFlowCookie(w http.ResponseWriter, name, value string, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/auth/callback", MaxAge: 300, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
}

func readFlowCookie(r *http.Request, name string) (string, bool) {
	cookie, err := r.Cookie(name)
	if err != nil || cookie.Value == "" {
		return "", false
	}
	return cookie.Value, true
}

func clearFlowCookies(w http.ResponseWriter, secure bool) {
	for _, name := range []string{stateCookie, nonceCookie, verifierCookie, nextCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/auth/callback", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
	}
}

// redirectToNext sends the browser to next when it is a path on this site, and to "/" otherwise. The sign-in callback reads
// next back from a cookie, which the browser can change, so it is checked again here, where it is used.
func redirectToNext(w http.ResponseWriter, r *http.Request, next string) {
	target, err := url.Parse(safeNextPath(next))
	if err == nil && target.Hostname() == "" && target.Scheme == "" && strings.HasPrefix(target.Path, "/") && !strings.HasPrefix(target.Path, "//") {
		http.Redirect(w, r, target.String(), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// safeNextPath returns next when it is a path on this site, and "/" otherwise. Browsers drop tabs and line breaks inside a
// URL and read a backslash as a slash, so "/<tab>/host" and "/\host" are "//host", another site: they, control characters
// and spaces are refused, as is anything that parses with a scheme or a host.
func safeNextPath(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	for _, r := range next {
		if r <= ' ' || r == 0x7f || r == '\\' {
			return "/"
		}
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return next
}
