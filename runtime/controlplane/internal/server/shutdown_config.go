// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// The shutdown bounds of the control plane process (issue #216). Each is a Go duration such as "10s". The defaults are
// the approved budget of docs/architecture/lock-and-shutdown-audit.md, and the chart sets the same values.
const (
	// ShutdownAccountsHTTPVar bounds the shutdown of the accounts HTTP server.
	ShutdownAccountsHTTPVar = "ROBOTELOS_SHUTDOWN_ACCOUNTS_HTTP_TIMEOUT"
	// ShutdownNativeGRPCVar bounds the graceful stop of the native gRPC server of accounts; then it is stopped hard.
	ShutdownNativeGRPCVar = "ROBOTELOS_SHUTDOWN_NATIVE_GRPC_TIMEOUT"
	// ShutdownCloseVar is the one deadline a role gives all its deferred closes (database pools and the like).
	ShutdownCloseVar = "ROBOTELOS_SHUTDOWN_CLOSE_TIMEOUT"
	// ShutdownFleetsGRPCVar bounds the graceful stop of the fleets gRPC server; then it is stopped hard.
	ShutdownFleetsGRPCVar = "ROBOTELOS_SHUTDOWN_FLEETS_GRPC_TIMEOUT"
	// ShutdownFleetsHTTPVar bounds the shutdown of the fleets HTTP endpoint.
	ShutdownFleetsHTTPVar = "ROBOTELOS_SHUTDOWN_FLEETS_HTTP_TIMEOUT"
	// ShutdownExecutionsGRPCVar bounds the graceful stop of the executions Runtime gRPC server; then it is stopped hard.
	ShutdownExecutionsGRPCVar = "ROBOTELOS_SHUTDOWN_EXECUTIONS_GRPC_TIMEOUT"
	// ShutdownExecutionsHTTPVar bounds the shutdown of the executions liveness HTTP server.
	ShutdownExecutionsHTTPVar = "ROBOTELOS_SHUTDOWN_EXECUTIONS_HTTP_TIMEOUT"
	// ShutdownTelemetryVar bounds the telemetry flush after all roles stopped.
	ShutdownTelemetryVar = "ROBOTELOS_SHUTDOWN_TELEMETRY_TIMEOUT"
	// TerminationGracePeriodVar is the pod's terminationGracePeriodSeconds, a whole number of seconds. The chart sets
	// it from the same value as the pod; unset means the chart default, and the budget is checked against it.
	TerminationGracePeriodVar = "ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
	// ShutdownReadinessDelayVar is the drain pause of the accounts role: from the stop signal it answers /readyz with 503
	// and keeps serving for this long, then its HTTP Shutdown starts. 0 turns the pause off.
	ShutdownReadinessDelayVar = "ROBOTELOS_SHUTDOWN_READINESS_DELAY"
)

// DefaultTelemetryFlush is the telemetry flush bound when the configuration could not be read.
const DefaultTelemetryFlush = 5 * time.Second

const (
	defaultGracePeriod = 45 * time.Second
	// shutdownMargin is the fixed reserve between the bounds and SIGKILL: process exit, scheduling, a slow node.
	shutdownMargin = 10 * time.Second
	// minShutdownBound refuses a bound so small that every stop would time out.
	minShutdownBound = 100 * time.Millisecond
)

// ShutdownBounds are the time limits of the stop sequence of the control plane process.
type ShutdownBounds struct {
	AccountsHTTP   time.Duration
	NativeGRPC     time.Duration
	Close          time.Duration
	FleetsGRPC     time.Duration
	FleetsHTTP     time.Duration
	ExecutionsGRPC time.Duration
	ExecutionsHTTP time.Duration
	Telemetry      time.Duration
	// ReadinessDelay is the drain pause of the accounts role before its HTTP Shutdown; 0 means none.
	ReadinessDelay time.Duration
	GracePeriod    time.Duration
}

// loadShutdownBounds reads every bound, whichever roles run, so a configuration file may name them all. It refuses a
// bound under 100ms and a budget that does not fit the grace period: the roles stop in parallel, so the longest role,
// then the telemetry flush and the fixed margin must fit.
func loadShutdownBounds(getenv func(string) string, roleNames []string) (ShutdownBounds, error) {
	b := ShutdownBounds{GracePeriod: defaultGracePeriod}
	var errs []error
	for _, s := range []struct {
		name string
		into *time.Duration
		def  time.Duration
		// zeroOff lets 0 turn the step off; it is then not held to the minimum.
		zeroOff bool
	}{
		{ShutdownAccountsHTTPVar, &b.AccountsHTTP, 10 * time.Second, false},
		{ShutdownNativeGRPCVar, &b.NativeGRPC, 8 * time.Second, false},
		{ShutdownCloseVar, &b.Close, 5 * time.Second, false},
		{ShutdownFleetsGRPCVar, &b.FleetsGRPC, 10 * time.Second, false},
		{ShutdownFleetsHTTPVar, &b.FleetsHTTP, 10 * time.Second, false},
		{ShutdownExecutionsGRPCVar, &b.ExecutionsGRPC, 10 * time.Second, false},
		{ShutdownExecutionsHTTPVar, &b.ExecutionsHTTP, 10 * time.Second, false},
		{ShutdownTelemetryVar, &b.Telemetry, DefaultTelemetryFlush, false},
		{ShutdownReadinessDelayVar, &b.ReadinessDelay, 3 * time.Second, true},
	} {
		*s.into = s.def
		raw := getenv(s.name)
		if raw == "" {
			continue
		}
		d, err := time.ParseDuration(raw)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %q is not a duration such as 10s", s.name, raw))
		case d == 0 && s.zeroOff:
			*s.into = 0
		case d < 0 && s.zeroOff:
			errs = append(errs, fmt.Errorf("%s: %s is negative; 0 turns it off", s.name, d))
		case d < minShutdownBound:
			errs = append(errs, fmt.Errorf("%s: %s is below the minimum of %s", s.name, d, minShutdownBound))
		default:
			*s.into = d
		}
	}
	if raw := getenv(TerminationGracePeriodVar); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%s: %q is not a positive whole number of seconds", TerminationGracePeriodVar, raw))
		} else {
			b.GracePeriod = time.Duration(n) * time.Second
		}
	}
	if len(errs) > 0 {
		return ShutdownBounds{}, errors.Join(errs...)
	}
	longest, role := time.Duration(0), ""
	for _, name := range roleNames {
		if d := b.roleBound(name); d > longest {
			longest, role = d, name
		}
	}
	if need := longest + b.Telemetry + shutdownMargin; need > b.GracePeriod {
		return ShutdownBounds{}, fmt.Errorf("the shutdown bounds need %s (role %s %s, telemetry %s, margin %s), more than the grace period of %s (%s); lower the bounds or raise the grace period",
			need, role, longest, b.Telemetry, shutdownMargin, b.GracePeriod, TerminationGracePeriodVar)
	}
	return b, nil
}

// roleBound is the worst-case stop time of one role: its steps run one after the other.
func (b ShutdownBounds) roleBound(name string) time.Duration {
	switch name {
	case RoleAccounts:
		// The drain pause runs before the HTTP Shutdown, so it counts for accounts only.
		return b.ReadinessDelay + b.AccountsHTTP + b.NativeGRPC + b.Close
	case RoleFleets:
		return b.FleetsGRPC + b.FleetsHTTP + b.Close
	case RoleExecutions:
		return b.ExecutionsHTTP + b.ExecutionsGRPC + b.Close
	default:
		return b.Close
	}
}
