// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
	"github.com/robotelos/robotelos/runtime/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/apiaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/audit"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/channels"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/credentialseal"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetevents"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetstatus"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/keycloakadmin"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/mcpservers"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformadmin"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretintake"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretstore"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys/openbao"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/skills"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/voicecatalog"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/web/auth"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/controlplane/testfixtures"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// accountsConfig is the configuration of the accounts role, read from ROBOTELOS_WEB_*. The role runs as
// its own database role (robotelos_web): ROBOTELOS_WEB_DATABASE_URL, not ROBOTELOS_DATABASE_URL.
type accountsConfig struct {
	address, databaseURL                        string
	issuer, clientID, clientSecret, redirectURL string
	protocolJWTSecret                           []byte
	tokenSigner                                 signingkeys.Provider
	protocolJWTIssuer, protocolJWTAudience      string
	cookieSecure                                bool
	native                                      nativeConfig
	// platformAdmins are the user ids that administer fleets and runtime pools; controlDatabaseURL
	// is the robotelos_control login those operations use. Both set enables the Fleets API.
	platformAdmins []string
	// mcpAdminClientID and mcpAdminSecret are the credentials of the Keycloak client that administers the MCP OAuth clients
	// that registered themselves; without them the administration page says it is not configured.
	mcpAdminClientID, mcpAdminSecret string
	controlDatabaseURL               string
	// meterURL and meterTokenFile name the metering service (ROBOTELOS_OPENMETER_URL, ROBOTELOS_OPENMETER_TOKEN_FILE). Without a
	// meterURL the Usage API is not served.
	meterURL, meterTokenFile string
	voiceProviderBaseURL     string
	// secrets is where credential values live, nil until a store is configured; without it the credential intake is off
	// and no model reports a credential. publicURL is the address people reach this server at, which the one-time
	// credential links are built on.
	secrets   secretstore.Store
	publicURL string
	// mcpEgress says which addresses the control plane may call for an MCP server (ROBOTELOS_MCP_EGRESS_ALLOW,
	// ROBOTELOS_MCP_EGRESS_ALLOW_HTTP). The default allows https to public addresses only: a private network or plain
	// http is the operator's decision, never an account's.
	mcpEgress mcpclient.Policy
	// pages seals the page tokens of the lists (ROBOTELOS_API_PAGE_TOKEN_KEYS).
	pages *page.Codec
}

// onControlHandler sees the Control API handler a role built; a test uses it to see the role stop what is behind it.
var onControlHandler = func(http.Handler) {}

// runAccounts serves the Control API and the browser login until ctx ends, and then through the drain pause of
// bounds.ReadinessDelay, with readiness at 503. Whatever path it returns by, one bounded stop
// sequence stops what it started: the HTTP server, the native gRPC server, then the pools at once (roleStop).
func runAccounts(ctx context.Context, cfg accountsConfig, bounds ShutdownBounds, logger *slog.Logger) (err error) {
	stop := newRoleStop(logger, bounds.Close)
	defer func() { err = errors.Join(err, stop.run()) }()
	pool, err := obs.NewPool(ctx, cfg.databaseURL, obs.Providers{})
	if err != nil {
		return fmt.Errorf("configure web database pool: %w", err)
	}
	stop.closeStep("web database pool", pool.Close)
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("connect web database: %w", err)
	}
	var sessionsTable, identityTable, accountsTable, membershipsTable, invitationsTable, permissionsTable bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('robotelos_web_sessions') IS NOT NULL, to_regclass('robotelos_external_identities') IS NOT NULL, to_regclass('accounts') IS NOT NULL, to_regclass('accounts_memberships') IS NOT NULL, to_regclass('invitations') IS NOT NULL, to_regclass('role_permissions') IS NOT NULL`).Scan(&sessionsTable, &identityTable, &accountsTable, &membershipsTable, &invitationsTable, &permissionsTable); err != nil {
		return fmt.Errorf("check web schema: %w (apply database migrations first)", err)
	}
	if !sessionsTable || !identityTable || !accountsTable || !membershipsTable || !invitationsTable || !permissionsTable {
		return errors.New("web account schema is missing; apply database migrations first")
	}
	var accountOptions []accounts.Option
	if cfg.issuer != "" && cfg.mcpAdminClientID != "" && cfg.mcpAdminSecret != "" {
		kcAdmin, kcErr := keycloakadmin.New(keycloakadmin.Config{
			Issuer:       cfg.issuer,
			ClientID:     cfg.mcpAdminClientID,
			ClientSecret: cfg.mcpAdminSecret,
		})
		if kcErr != nil {
			logger.WarnContext(ctx, "Keycloak admin for personal account deletion is misconfigured", "error", kcErr)
		} else {
			accountOptions = append(accountOptions, accounts.WithKeycloakIdentityDeleter(kcAdmin, cfg.issuer))
		}
	}
	accountService, err := accounts.New(pool, accountOptions...)
	if err != nil {
		return fmt.Errorf("configure account service: %w", err)
	}
	platform, credentialIntake, closePlatform, err := buildPlatform(ctx, cfg, pool, logger)
	if err != nil {
		return err
	}
	stop.closeStep("control database pool", closePlatform)
	// A conversation token names the environment and the fleet whose gateway verifies it; both API surfaces resolve the fleet here.
	conversationFleets, err := conversationaccess.NewFleetStore(pool)
	if err != nil {
		return fmt.Errorf("configure conversation access fleets: %w", err)
	}
	// One verifier of bearer tokens serves the native gRPC API and the credential intake's HTTP routes.
	var authenticator *bearerauth.Authenticator
	var bearer func(context.Context, string) (apiidentity.Principal, error)
	if cfg.native.enabled() {
		authenticator, err = bearerauth.New(ctx, bearerauth.Config{Issuer: cfg.issuer, Audience: cfg.native.audience}, accountService)
		if err != nil {
			return fmt.Errorf("configure native API authentication: %w", err)
		}
		bearer = authenticator.Principal
	}
	extension := auth.Extension{RegisterServer: platform.Register, RegisterHandlers: platform.RegisterGateway}
	if credentialIntake != nil {
		extension.RegisterRoutes = func(mux *http.ServeMux, authenticate func(*http.Request) (apiidentity.Principal, error)) {
			credentialIntake.Register(mux, authenticate)
		}
	}
	// The in-process gRPC server behind the REST gateway serves until this ends, not until ctx ends, so the Control API
	// keeps answering through the drain pause. A close step ends it: it runs after the HTTP Shutdown on every return
	// path, and awaits the gateway's bounded stop of that server, whose bound is shorter than the close bound.
	serving, stopServing := context.WithCancel(context.WithoutCancel(ctx))
	var servingStopped <-chan struct{}
	stop.closeStep("Control API in-process gRPC", func() {
		stopServing()
		if servingStopped != nil {
			<-servingStopped
		}
	})
	handler, servingStopped, err := auth.Handler(ctx, auth.Config{
		Issuer: cfg.issuer, ClientID: cfg.clientID, ClientSecret: cfg.clientSecret,
		RedirectURL: cfg.redirectURL, CookieSecure: cfg.cookieSecure,
		ProtocolJWTSecret: cfg.protocolJWTSecret, ProtocolSigner: cfg.conversationSigner(), ProtocolJWTIssuer: cfg.protocolJWTIssuer,
		ProtocolJWTAudience: cfg.protocolJWTAudience, ProtocolFleets: conversationFleets,
		Extensions: []auth.Extension{extension},
		Bearer:     bearer,
		Serving:    serving,
		// Strictly shorter than the close bound the close step above awaits it under.
		ServingStopBound: controlAPIStopBound(bounds.Close),
	}, pool, accountService, logger)
	if err != nil {
		return fmt.Errorf("configure browser authentication: %w", err)
	}
	onControlHandler(handler)
	if cfg.native.enabled() {
		native, err := startNativeAPI(ctx, cfg, stop, accountService, conversationFleets, authenticator, platform, logger)
		if err != nil {
			return err
		}
		stop.grpc("native gRPC", native, bounds.NativeGRPC)
	}
	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	defer stopCleanup()
	go cleanExpiredSessions(cleanupCtx, pool, logger)
	if cfg.tokenSigner != nil {
		go keepFresh(cleanupCtx, cfg.tokenSigner, 5*time.Minute, logger)
	}
	mux := http.NewServeMux()
	mux.Handle("/", handler)
	if cfg.tokenSigner != nil {
		// The public keys that verify conversation tokens: a gateway or fleet needs nothing else. No authentication, no secret.
		mux.Handle("/.well-known/jwks.json", cfg.tokenSigner.Handler())
	}
	// Liveness stays 200 through the stop: a failing liveness probe would restart the pod in the middle of it.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", readiness(ctx))
	server := &http.Server{
		Addr: cfg.address, Handler: mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	stop.httpServer("accounts HTTP", server, bounds.AccountsHTTP)
	errorsCh := make(chan error, 1)
	go func() {
		logger.Info("accounts role listening", "address", cfg.address)
		errorsCh <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		// The drain pause: readiness answers 503 from now on while the role keeps serving, then the deferred stop
		// sequence shuts the servers down within their bounds. roles.Run also ends ctx when another role fails, so the
		// role pauses then too; an error of this role's own server returns at once below, without a pause.
		return drainPause(bounds.ReadinessDelay, errorsCh)
	case err := <-errorsCh:
		return servedErr(err)
	}
}

// controlAPIStopBound is the stop bound of the in-process Control API gRPC server: the close bound less a tenth of it,
// at most 1 s, so the close step that awaits the stop, with the closes of the hop after it, ends within the close bound.
// The close bound is at least minShutdownBound, so the result is never 0 or negative.
func controlAPIStopBound(closeBound time.Duration) time.Duration {
	return closeBound - min(closeBound/10, time.Second)
}

// drainPause waits delay before the HTTP Shutdown, or less if the server ends on its own first; that result is returned.
func drainPause(delay time.Duration, served <-chan error) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case err := <-served:
		return servedErr(err)
	}
}

func servedErr(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("serve accounts role: %w", err)
}

// readiness answers the readiness probe: 200 while the role runs, 503 from the moment its context ends. The role keeps
// serving through its drain pause after that (ROBOTELOS_SHUTDOWN_READINESS_DELAY), a window in which probes and load
// balancers can see the 503 while requests still succeed. The kubelet probes every 10 s by default, so a short window
// often goes unseen; whether an endpoint is removed on pod deletion before the pause ends is not verified here.
func readiness(ctx context.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("stopping\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	}
}

// sessionCleanupEvery is how often expired browser sessions are removed; a variable so a test can shorten it.
var sessionCleanupEvery = time.Hour

func cleanExpiredSessions(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) {
	ticker := time.NewTicker(sessionCleanupEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := pool.Exec(ctx, `DELETE FROM robotelos_web_sessions WHERE expiry <= now()`); err != nil {
				logger.WarnContext(ctx, "remove expired browser sessions", "error", err)
			}
		}
	}
}

// loadAccountsConfig reads and checks the accounts settings from getenv.
func loadAccountsConfig(getenv func(string) string) (accountsConfig, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := accountsConfig{
		address:             value("ROBOTELOS_WEB_HTTP_ADDR"),
		databaseURL:         value("ROBOTELOS_WEB_DATABASE_URL"),
		issuer:              value("ROBOTELOS_WEB_OIDC_ISSUER"),
		clientID:            value("ROBOTELOS_WEB_OIDC_CLIENT_ID"),
		clientSecret:        value("ROBOTELOS_WEB_OIDC_CLIENT_SECRET"),
		redirectURL:         value("ROBOTELOS_WEB_OIDC_REDIRECT_URL"),
		protocolJWTIssuer:   value("ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER"),
		protocolJWTAudience: value("ROBOTELOS_WEB_PROTOCOL_JWT_AUDIENCE"),
	}
	if secretFile := value("ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE"); secretFile != "" {
		secret, err := os.ReadFile(secretFile)
		if err != nil {
			return accountsConfig{}, fmt.Errorf("read ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE: %w", err)
		}
		cfg.protocolJWTSecret = bytes.TrimSpace(secret)
		if len(cfg.protocolJWTSecret) < 32 {
			return accountsConfig{}, errors.New("ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE must contain at least 32 bytes")
		}
	}
	signer, err := loadTokenSigner(getenv)
	if err != nil {
		return accountsConfig{}, err
	}
	cfg.tokenSigner = signer
	if cfg.address == "" {
		cfg.address = ":8090"
	}
	secureRaw := value("ROBOTELOS_WEB_COOKIE_SECURE")
	if secureRaw == "" {
		cfg.cookieSecure = true
	} else {
		secure, err := strconv.ParseBool(secureRaw)
		if err != nil {
			return accountsConfig{}, errors.New("ROBOTELOS_WEB_COOKIE_SECURE must be true or false")
		}
		cfg.cookieSecure = secure
	}
	secrets, err := loadSecretStore(value)
	if err != nil {
		return accountsConfig{}, err
	}
	cfg.secrets = secrets
	if cfg.publicURL, err = publicURLOf(value("ROBOTELOS_WEB_PUBLIC_URL"), cfg.redirectURL); err != nil {
		return accountsConfig{}, err
	}
	if cfg.mcpEgress, err = loadMCPEgress(value); err != nil {
		return accountsConfig{}, err
	}
	if cfg.pages, err = loadPageCodec(value); err != nil {
		return accountsConfig{}, err
	}
	cfg.controlDatabaseURL = value("ROBOTELOS_CONTROL_DATABASE_URL")
	cfg.meterURL, cfg.meterTokenFile = value("ROBOTELOS_OPENMETER_URL"), value("ROBOTELOS_OPENMETER_TOKEN_FILE")
	if cfg.databaseURL, err = pgdsn.DSNFromEnv(getenv, cfg.databaseURL); err != nil {
		return accountsConfig{}, err
	}
	if cfg.controlDatabaseURL, err = pgdsn.DSNFromEnv(getenv, cfg.controlDatabaseURL); err != nil {
		return accountsConfig{}, err
	}
	cfg.voiceProviderBaseURL = value("ROBOTELOS_ELEVENLABS_API_BASE_URL")
	for id := range strings.SplitSeq(value("ROBOTELOS_PLATFORM_ADMINS"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			cfg.platformAdmins = append(cfg.platformAdmins, id)
		}
	}
	if (cfg.controlDatabaseURL == "") != (len(cfg.platformAdmins) == 0) {
		return accountsConfig{}, errors.New("ROBOTELOS_CONTROL_DATABASE_URL and ROBOTELOS_PLATFORM_ADMINS must be set together to enable fleet administration")
	}
	cfg.mcpAdminClientID = value("ROBOTELOS_MCP_ADMIN_CLIENT_ID")
	if secretFile := value("ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE"); secretFile != "" {
		secret, err := os.ReadFile(secretFile)
		if err != nil {
			return accountsConfig{}, fmt.Errorf("read ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE: %w", err)
		}
		cfg.mcpAdminSecret = strings.TrimSpace(string(secret))
	}
	if (cfg.mcpAdminClientID == "") != (cfg.mcpAdminSecret == "") {
		return accountsConfig{}, errors.New("ROBOTELOS_MCP_ADMIN_CLIENT_ID and ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE must be set together to enable the administration of MCP OAuth clients")
	}
	native, err := loadNativeConfig(getenv)
	if err != nil {
		return accountsConfig{}, err
	}
	cfg.native = native
	var missing []string
	for key, field := range map[string]string{
		"ROBOTELOS_WEB_DATABASE_URL":       cfg.databaseURL,
		"ROBOTELOS_WEB_OIDC_ISSUER":        cfg.issuer,
		"ROBOTELOS_WEB_OIDC_CLIENT_ID":     cfg.clientID,
		"ROBOTELOS_WEB_OIDC_CLIENT_SECRET": cfg.clientSecret,
		"ROBOTELOS_WEB_OIDC_REDIRECT_URL":  cfg.redirectURL,
	} {
		if field == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return accountsConfig{}, fmt.Errorf("missing required accounts configuration: %s", strings.Join(missing, ", "))
	}
	return cfg, nil
}

// buildPlatform builds the agent lifecycle services of the Control API over the accounts role's
// pool, and the fleet administration if it is configured. The returned function releases what it opened.
func buildPlatform(ctx context.Context, cfg accountsConfig, pool *pgxpool.Pool, logger *slog.Logger) (platformapi.Services, *secretintake.Intake, func(), error) {
	var present bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('agents') IS NOT NULL AND to_regclass('agent_releases') IS NOT NULL AND to_regclass('agent_rollouts') IS NOT NULL`).Scan(&present); err != nil || !present {
		return platformapi.Services{}, nil, func() {}, errors.New("the control plane resource schema is missing; apply database migrations first")
	}
	agentService, err := agents.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure agent service: %w", err)
	}
	deployService, err := deploy.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure deployment service: %w", err)
	}
	auditService, err := audit.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure audit service: %w", err)
	}
	fleetEventsService, err := fleetevents.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure fleet events service: %w", err)
	}
	accountFleetsService, err := fleetstatus.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure account fleets service: %w", err)
	}
	var credentials models.Credentials
	if cfg.secrets != nil {
		credentials = cfg.secrets
	}
	modelService, err := models.New(pool, credentials)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure model service: %w", err)
	}
	promptService, err := prompts.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure prompt service: %w", err)
	}
	skillService, err := skills.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure skill service: %w", err)
	}
	var mcpCredentials mcpservers.Credentials
	if cfg.secrets != nil {
		mcpCredentials = cfg.secrets
	}
	mcpServerService, err := mcpservers.New(pool, mcpCredentials, mcpclient.New(cfg.mcpEgress, mcpclient.DefaultLimits()))
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure MCP server service: %w", err)
	}
	testFixtureService, err := testfixtures.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure test fixture service: %w", err)
	}
	channelService, err := channels.New(pool)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure channel service: %w", err)
	}
	services := platformapi.Services{Agents: agentService, Deploy: deployService, Audit: auditService, FleetEvents: fleetEventsService, AccountFleets: accountFleetsService, Models: modelService, Prompts: promptService, Skills: skillService, McpServers: mcpServerService, TestFixtures: testFixtureService, Channels: channelService, Pages: cfg.pages, Logger: logger}
	// The credential intake exists where there is a store to write into; the link RPC says so where there is not.
	var credentialIntake *secretintake.Intake
	if cfg.secrets != nil {
		credentialIntake, err = secretintake.New(secretintake.Config{Pool: pool, Store: cfg.secrets, Kinds: []secretintake.Kind{models.CredentialKind{}, mcpservers.CredentialKind{}}, PublicURL: cfg.publicURL, Logger: logger})
		if err != nil {
			return platformapi.Services{}, nil, nil, fmt.Errorf("configure credential intake: %w", err)
		}
		services.CredentialLinks = credentialIntake
	}
	credentialKinds := []secretintake.Kind{models.CredentialKind{}, mcpservers.CredentialKind{}}
	secretService, err := secrets.New(pool, models.CredentialKind{}, mcpservers.CredentialKind{})
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure secret service: %w", err)
	}
	services.Secrets = secretService
	// The intake grants are signed with the control plane's token signing key and carry its configured issuer, which the
	// fleet's intake verifies; without a key the grant RPC says so.
	if cfg.tokenSigner != nil {
		grantService, err := intakegrants.New(intakegrants.Config{Pool: pool, Signer: cfg.tokenSigner, Kinds: credentialKinds, Grant: cfg.intakeGrantOptions()})
		if err != nil {
			return platformapi.Services{}, nil, nil, fmt.Errorf("configure intake grants: %w", err)
		}
		services.IntakeGrants = grantService
	}
	closeAll := func() {}
	services.PlatformAdmin = platformadmin.New(nil, nil)
	voiceCatalogService, err := voicecatalog.New(pool, nil, nil, cfg.voiceProviderBaseURL)
	if err != nil {
		return platformapi.Services{}, nil, nil, fmt.Errorf("configure selectable voice catalog: %w", err)
	}
	services.VoiceCatalog = voiceCatalogService
	if cfg.controlDatabaseURL != "" {
		controlPool, err := obs.NewPool(ctx, cfg.controlDatabaseURL, obs.Providers{})
		if err != nil {
			return platformapi.Services{}, nil, nil, fmt.Errorf("configure control database pool: %w", err)
		}
		if err := controlPool.Ping(ctx); err != nil {
			controlPool.Close()
			return platformapi.Services{}, nil, nil, fmt.Errorf("connect control database: %w", err)
		}
		admins := map[string]bool{}
		for _, id := range cfg.platformAdmins {
			admins[id] = true
		}
		fleetService, err := fleets.New(controlPool, func(id string) bool { return admins[id] })
		if err != nil {
			controlPool.Close()
			return platformapi.Services{}, nil, nil, err
		}
		services.Fleets = fleetService
		voiceCatalogService, err := voicecatalog.New(pool, controlPool, func(id string) bool { return admins[id] }, cfg.voiceProviderBaseURL)
		if err != nil {
			controlPool.Close()
			return platformapi.Services{}, nil, nil, err
		}
		services.VoiceCatalog = voiceCatalogService
		services.PlatformAdmin = platformadmin.New(controlPool, func(id string) bool { return admins[id] })
		if cfg.meterURL != "" {
			meter, err := newMeterClient(usageConfig{meterURL: cfg.meterURL, tokenFile: cfg.meterTokenFile})
			if err != nil {
				controlPool.Close()
				return platformapi.Services{}, nil, nil, fmt.Errorf("configure the metering client: %w", err)
			}
			if services.Usage, err = usage.NewService(pool, controlPool, meter, func(id string) bool { return admins[id] }, usage.WithMeterTimeout(meterTimeout)); err != nil {
				controlPool.Close()
				return platformapi.Services{}, nil, nil, err
			}
			if services.Plans, err = billing.NewService(meter, func(id string) bool { return admins[id] }); err != nil {
				controlPool.Close()
				return platformapi.Services{}, nil, nil, err
			}
			if services.Billing, err = newBillingService(pool, meter, services.Usage); err != nil {
				controlPool.Close()
				return platformapi.Services{}, nil, nil, err
			}
		}
		if cfg.mcpAdminClientID != "" {
			directory, err := keycloakadmin.New(keycloakadmin.Config{Issuer: cfg.issuer, ClientID: cfg.mcpAdminClientID, ClientSecret: cfg.mcpAdminSecret})
			if err != nil {
				controlPool.Close()
				return platformapi.Services{}, nil, nil, fmt.Errorf("configure the MCP OAuth client administration: %w", err)
			}
			services.PlatformAdmin.WithMCPClients(directory)
		}
		closeAll = controlPool.Close
	}
	return services, credentialIntake, closeAll, nil
}

// loadSecretStore builds the secret store the settings name, or none. The development store needs a sealing key, a
// directory and the statement that this is a development or test deployment; a half-given setting is refused instead
// of leaving the intake off without a word.
// loadMCPEgress reads the operator's egress settings for the calls to MCP servers. A typo fails at startup instead of
// silently opening or closing a range.
func loadMCPEgress(value func(string) string) (mcpclient.Policy, error) {
	allowHTTP := false
	if raw := value("ROBOTELOS_MCP_EGRESS_ALLOW_HTTP"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return mcpclient.Policy{}, errors.New("ROBOTELOS_MCP_EGRESS_ALLOW_HTTP must be true or false")
		}
		allowHTTP = parsed
	}
	policy, err := mcpclient.ParsePolicy(allowHTTP, value("ROBOTELOS_MCP_EGRESS_ALLOW"))
	if err != nil {
		return mcpclient.Policy{}, fmt.Errorf("ROBOTELOS_MCP_EGRESS_ALLOW: %w", err)
	}
	return policy, nil
}

// loadPageCodec reads the keys that seal the page tokens of the lists: ROBOTELOS_API_PAGE_TOKEN_KEYS, base64 keys of at
// least 32 bytes separated by commas. The first seals new tokens and every one opens, so a key is rotated by putting
// the new one first and dropping the old one after three days, the life of a token. Without the setting the process
// makes a key of its own: right for one replica and for development; a deployment with several replicas states the keys.
func loadPageCodec(value func(string) string) (*page.Codec, error) {
	raw := strings.TrimSpace(value("ROBOTELOS_API_PAGE_TOKEN_KEYS"))
	if raw == "" {
		return page.RandomCodec(), nil
	}
	var keys [][]byte
	for i, part := range strings.Split(raw, ",") {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("ROBOTELOS_API_PAGE_TOKEN_KEYS: key %d is not base64", i+1)
		}
		keys = append(keys, key)
	}
	codec, err := page.NewCodec(keys...)
	if err != nil {
		return nil, fmt.Errorf("ROBOTELOS_API_PAGE_TOKEN_KEYS: %w", err)
	}
	return codec, nil
}

func loadSecretStore(value func(string) string) (secretstore.Store, error) {
	keyFile, dir := value("ROBOTELOS_WEB_CREDENTIAL_KEY_FILE"), value("ROBOTELOS_WEB_SECRET_STORE_DIR")
	if keyFile == "" && dir == "" {
		return nil, nil
	}
	if keyFile == "" || dir == "" {
		return nil, errors.New("ROBOTELOS_WEB_CREDENTIAL_KEY_FILE and ROBOTELOS_WEB_SECRET_STORE_DIR must be set together to enable the credential intake")
	}
	sealer, err := credentialseal.FromKeyFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("ROBOTELOS_WEB_CREDENTIAL_KEY_FILE: %w", err)
	}
	store, err := secretstore.NewFile(dir, sealer, value("ROBOTELOS_ENVIRONMENT"))
	if err != nil {
		return nil, err
	}
	return store, nil
}

// publicURLOf is the address the credential links are built on: the one that is stated, else the origin of the OIDC
// redirect URL, which is where the browser reaches this server.
func publicURLOf(stated, redirectURL string) (string, error) {
	raw, name := stated, "ROBOTELOS_WEB_PUBLIC_URL"
	if raw == "" {
		raw, name = redirectURL, "ROBOTELOS_WEB_OIDC_REDIRECT_URL"
	}
	if raw == "" {
		return "", nil // the missing redirect URL is reported with the other missing settings
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", fmt.Errorf("%s must be an absolute http or https URL", name)
	}
	return u.Scheme + "://" + u.Host, nil
}

// loadTokenSigner reads the control plane's token signing key (ADR-MA-009): ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE is a PEM
// ECDSA P-256 private key that signs conversation tokens, and ROBOTELOS_WEB_PROTOCOL_JWT_RETIRED_KEY_FILES lists, comma
// separated, keys that no longer sign but stay published until the tokens they signed have expired. No setting is not an
// error: the shared secret still signs, for a deployment that has not migrated. Nothing here is a secret in the process
// environment; the key is a file.
func loadTokenSigner(getenv func(string) string) (signingkeys.Provider, error) {
	keyFile := strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE"))
	retiredList := strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_RETIRED_KEY_FILES"))
	baoAddr := strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_ADDR"))
	baoToken := strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_TOKEN_FILE"))
	baoKey := strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_KEY"))
	if baoAddr != "" || baoToken != "" || baoKey != "" {
		return loadOpenBaoSigner(getenv, keyFile != "" || retiredList != "", baoAddr, baoToken, baoKey)
	}
	if keyFile == "" {
		if retiredList != "" {
			return nil, errors.New("ROBOTELOS_WEB_PROTOCOL_JWT_RETIRED_KEY_FILES needs ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE")
		}
		return nil, nil
	}
	paths := []string{keyFile}
	for p := range strings.SplitSeq(retiredList, ",") {
		if p = strings.TrimSpace(p); p != "" {
			paths = append(paths, p)
		}
	}
	ring, err := signingkeys.Load(paths...)
	if err != nil {
		return nil, fmt.Errorf("ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE / _RETIRED_KEY_FILES: %w", err)
	}
	return ring, nil
}

// loadOpenBaoSigner keeps the signing key in an OpenBao Transit engine, the open-source key backend for a laptop, CI or a
// deployment without a cloud KMS: the private key never reaches this process. It is exclusive with the key file.
func loadOpenBaoSigner(getenv func(string) string, fileKeyToo bool, addr, tokenFile, key string) (signingkeys.Provider, error) {
	if fileKeyToo {
		return nil, errors.New("ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE and ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_* are alternatives; set one")
	}
	if addr == "" || tokenFile == "" || key == "" {
		return nil, errors.New("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_ADDR, _TOKEN_FILE and _KEY must be set together")
	}
	minVersion := 0
	if v := strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_MIN_VERSION")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return nil, errors.New("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_MIN_VERSION must be a positive integer")
		}
		minVersion = n
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	signer, err := openbao.Open(ctx, openbao.Config{Addr: addr, TokenFile: tokenFile, Key: key, Mount: strings.TrimSpace(getenv("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_MOUNT")), MinVersion: minVersion})
	if err != nil {
		return nil, fmt.Errorf("ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_*: %w", err)
	}
	return signer, nil
}

// keepFresh re-reads a key backend on a timer, so a rotation made there is picked up without a restart.
func keepFresh(ctx context.Context, p signingkeys.Provider, every time.Duration, logger *slog.Logger) {
	r, ok := p.(interface{ Refresh(context.Context) error })
	if !ok {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.Refresh(ctx); err != nil {
				logger.Warn("refresh the token signing key; keeping the last one", "error", err)
			}
		}
	}
}

// conversationSigner is the signer for the conversation issuer, a true nil interface when no key is configured.
func (c accountsConfig) conversationSigner() conversationaccess.Signer {
	if c.tokenSigner == nil {
		return nil
	}
	return c.tokenSigner
}

// apiAccessOptions carries the issuer the deployment configured for the control plane's tokens to the API token, so it is the
// same string the gateway is told and the conversation token carries. Without one the default applies.
func (c accountsConfig) apiAccessOptions() []apiaccess.Option {
	if c.protocolJWTIssuer == "" {
		return nil
	}
	return []apiaccess.Option{apiaccess.WithIssuer(c.protocolJWTIssuer)}
}

// intakeGrantOptions carries the issuer the deployment configured for the control plane's tokens to the intake grant, so
// the fleet's intake (ROBOTELOS_INTAKE_ISSUER) is told the same string. Without one the default applies.
func (c accountsConfig) intakeGrantOptions() []intakegrant.Option {
	if c.protocolJWTIssuer == "" {
		return nil
	}
	return []intakegrant.Option{intakegrant.WithIssuer(c.protocolJWTIssuer)}
}
