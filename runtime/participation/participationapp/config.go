// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/asterisk"
	"github.com/robotelos/robotelos/voice/participation"
)

// The settings of the process. The package doc says what each one means.
const (
	envDatabaseURL        = "ROBOTELOS_PARTICIPATION_DATABASE_URL"
	envSweeperDatabaseURL = "ROBOTELOS_PARTICIPATION_SWEEPER_DATABASE_URL"
	envInstallation       = "ROBOTELOS_PARTICIPATION_INSTALLATION"
	envProvider           = "ROBOTELOS_PARTICIPATION_PROVIDER"
	envARIURL             = "ROBOTELOS_PARTICIPATION_ASTERISK_ARI_URL"
	envARIUser            = "ROBOTELOS_PARTICIPATION_ASTERISK_ARI_USER"
	envARIPassword        = "ROBOTELOS_PARTICIPATION_ASTERISK_ARI_PASSWORD"
	envLease              = "ROBOTELOS_PARTICIPATION_LEASE"
	envMargin             = "ROBOTELOS_PARTICIPATION_MARGIN"
	envCommand            = "ROBOTELOS_PARTICIPATION_COMMAND"
	envSettle             = "ROBOTELOS_PARTICIPATION_SETTLE"
	envLockTimeout        = "ROBOTELOS_PARTICIPATION_LOCK_TIMEOUT"
	envRenew              = "ROBOTELOS_PARTICIPATION_RENEW"
	envSweepEvery         = "ROBOTELOS_PARTICIPATION_SWEEP_EVERY"
	envSweepParallel      = "ROBOTELOS_PARTICIPATION_SWEEP_PARALLEL"
	envSweepAttempt       = "ROBOTELOS_PARTICIPATION_SWEEP_ATTEMPT"
	envSweepRetryFirst    = "ROBOTELOS_PARTICIPATION_SWEEP_RETRY_FIRST"
	envSweepRetryMost     = "ROBOTELOS_PARTICIPATION_SWEEP_RETRY_MOST"
	envSearchEvery        = "ROBOTELOS_PARTICIPATION_SEARCH_EVERY"
	envSearchParallel     = "ROBOTELOS_PARTICIPATION_SEARCH_PARALLEL"
	envHealthListen       = "ROBOTELOS_PARTICIPATION_HEALTH_LISTEN"
)

const defaultHealthListen = "127.0.0.1:8092"

// config holds what the settings say. The URLs and the password are secrets: nothing prints a config.
type config struct {
	databaseURL, sweeperURL string
	installation, provider  string
	ariURL, ariUser         string
	ariPassword             string

	timing participationstore.Timing
	renew  time.Duration

	sweepEvery, sweepAttempt, sweepRetryFirst, sweepRetryMost time.Duration
	sweepParallel                                             int
	searchEvery                                               time.Duration
	searchParallel                                            int

	healthListen string
}

// loadConfig reads the settings and reports every problem, not only the first. A problem names the setting and the rule, never the
// value. It checks what it can without a connection; the rules of the store, the sweep and the search are checked when they are built,
// which also happens before any socket to a database or the media server is opened.
func loadConfig(getenv func(string) string) (config, []string) {
	var problems []string
	problem := func(name, rule string) { problems = append(problems, name+" "+rule) }
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }
	cfg := config{healthListen: defaultHealthListen}

	duration := func(name string, into *time.Duration) {
		v, err := time.ParseDuration(get(name))
		if err != nil || v <= 0 {
			problem(name, "is required: a duration above 0, for example 5s")
			return
		}
		*into = v
	}
	count := func(name string, into *int) {
		v, err := strconv.Atoi(get(name))
		if err != nil || v < 1 || v > participationstore.MostStranded {
			problem(name, "is required: a whole number from 1 to 1000")
			return
		}
		*into = v
	}

	var calls, sweeper *pgx.ConnConfig
	calls = databaseURL(get, envDatabaseURL, &cfg.databaseURL, problem)
	sweeper = databaseURL(get, envSweeperDatabaseURL, &cfg.sweeperURL, problem)
	if calls != nil && sweeper != nil && calls.User == sweeper.User {
		problem(envSweeperDatabaseURL, "must name another user than "+envDatabaseURL+": each login has its own role")
	}

	cfg.installation = get(envInstallation)
	if _, err := participation.ResourcePrefix(cfg.installation); err != nil {
		problem(envInstallation, "is required: 1 to 32 characters a-z and 0-9, the installation of the sessions")
	}
	cfg.provider = get(envProvider)
	if err := participationstore.CheckProvider(cfg.provider); err != nil {
		problem(envProvider, "is required: 1 to 64 characters, the name of the media server as in the rows")
	}

	cfg.ariURL, cfg.ariUser, cfg.ariPassword = get(envARIURL), get(envARIUser), getenv(envARIPassword)
	// The name of the application is not a setting, and the upkeep never sends it: any valid one tests the address.
	if _, err := asterisk.New(cfg.ariURL, "user", "password", "robotelos"); err != nil {
		problem(envARIURL, "is required: the ARI address with its /ari prefix, https, or http on the loopback only")
	}
	if cfg.ariUser == "" {
		problem(envARIUser, "is required")
	}
	if strings.TrimSpace(cfg.ariPassword) == "" {
		problem(envARIPassword, "is required")
	}

	duration(envLease, &cfg.timing.Lease)
	duration(envMargin, &cfg.timing.Margin)
	duration(envCommand, &cfg.timing.Command)
	duration(envSettle, &cfg.timing.Settle)
	duration(envLockTimeout, &cfg.timing.LockTimeout)
	duration(envRenew, &cfg.renew)
	if t := cfg.timing; t.Lease > 0 && t.Margin > 0 && cfg.renew > 0 && cfg.renew > (t.Lease-t.Margin)/2 {
		problem(envRenew, "must not be longer than half of the lease minus the margin, so that a renewal can be tried twice")
	}

	duration(envSweepEvery, &cfg.sweepEvery)
	count(envSweepParallel, &cfg.sweepParallel)
	duration(envSweepAttempt, &cfg.sweepAttempt)
	duration(envSweepRetryFirst, &cfg.sweepRetryFirst)
	duration(envSweepRetryMost, &cfg.sweepRetryMost)
	duration(envSearchEvery, &cfg.searchEvery)
	count(envSearchParallel, &cfg.searchParallel)

	if v := get(envHealthListen); v != "" {
		_, port, err := net.SplitHostPort(v)
		number, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || number == 0 {
			problem(envHealthListen, "must be an address and a port that is not 0, for example "+defaultHealthListen)
		}
		cfg.healthListen = v
	}
	return cfg, problems
}

// databaseURL stores the URL and returns what the driver makes of it, or nil with a problem. The error of the driver can repeat the
// URL, so it is not used.
func databaseURL(get func(string) string, name string, into *string, problem func(name, rule string)) *pgx.ConnConfig {
	*into = get(name)
	parsed, err := pgx.ParseConfig(*into)
	if *into == "" || err != nil {
		problem(name, "is required: a PostgreSQL URL")
		return nil
	}
	return parsed
}
