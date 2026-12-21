// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participationapp is the process robotelos-participation (robotelos/robotelos#532, docs/architecture/design-participation-controller.md).
// It runs the sweep for calls whose owner stopped and the search for leftovers on the media server, and exports their metrics. No assistant
// can come in through it: it has no endpoint and takes no grant. Nothing deploys it yet: there is no image and no chart.
//
// The environment configures it. Every setting is required, except the health address. The values after "lab:" are the lab values of the
// design; they are an example and no default.
//
//	ROBOTELOS_PARTICIPATION_DATABASE_URL            PostgreSQL URL of the login robotelos_participation (calls)
//	ROBOTELOS_PARTICIPATION_SWEEPER_DATABASE_URL    PostgreSQL URL of the login robotelos_participation_sweeper; another user than the first
//	ROBOTELOS_PARTICIPATION_INSTALLATION            installation of the sessions, 1 to 32 characters a-z and 0-9; only its resources are removed
//	ROBOTELOS_PARTICIPATION_PROVIDER                name of the media server as in the rows, 1 to 64 characters
//	ROBOTELOS_PARTICIPATION_ASTERISK_ARI_URL        ARI address with its /ari prefix; https, or http on the loopback only
//	ROBOTELOS_PARTICIPATION_ASTERISK_ARI_USER       ARI user
//	ROBOTELOS_PARTICIPATION_ASTERISK_ARI_PASSWORD   ARI password
//	ROBOTELOS_PARTICIPATION_LEASE                   how long a claim or renewal of a call holds (lab: 6s)
//	ROBOTELOS_PARTICIPATION_MARGIN                  the owner stops this much before the lease ends (lab: 1s)
//	ROBOTELOS_PARTICIPATION_COMMAND                 time to send one command to the media server (lab: 5s)
//	ROBOTELOS_PARTICIPATION_SETTLE                  time after which a late command has shown itself; also the time between the two looks of the
//	                                                search, which is one property of the media server (lab: 5s)
//	ROBOTELOS_PARTICIPATION_LOCK_TIMEOUT            bound of each wait for a lock of the database (lab: 10s)
//	ROBOTELOS_PARTICIPATION_RENEW                   time between two renewals of a lease, at most (LEASE - MARGIN) / 2 (lab: 2s)
//	ROBOTELOS_PARTICIPATION_SWEEP_EVERY             time between two looks for calls without an owner (lab: 1s)
//	ROBOTELOS_PARTICIPATION_SWEEP_PARALLEL          calls cleaned up at once, 1 to 1000 (lab: 8)
//	ROBOTELOS_PARTICIPATION_SWEEP_ATTEMPT           bound of one try for a call, longer than the longest wait of the store and one request (lab: 20s)
//	ROBOTELOS_PARTICIPATION_SWEEP_RETRY_FIRST       pause after the first failed try of a call (lab: 1s)
//	ROBOTELOS_PARTICIPATION_SWEEP_RETRY_MOST        longest pause, which the pause doubles up to (lab: 30s)
//	ROBOTELOS_PARTICIPATION_SEARCH_EVERY            time between two looks for leftovers, at least SETTLE / 0.9 (lab: 10s)
//	ROBOTELOS_PARTICIPATION_SEARCH_PARALLEL         removals at once, 1 to 1000 (lab: 2)
//	ROBOTELOS_PARTICIPATION_HEALTH_LISTEN           address of /healthz and /readyz (default 127.0.0.1:8092)
//
// Telemetry is configured by the standard OTEL_* variables, as in the data plane. There is no /metrics route: set
// OTEL_METRICS_EXPORTER (for example prometheus with OTEL_EXPORTER_PROMETHEUS_PORT, or otlp). The instruments are those of
// runtime/participation/participationmetrics.
//
// Start. The settings and the rules of the store, the sweep and the search are checked first, before any socket to a database, to the
// media server or for the health address is opened. Then the health address opens: /healthz answers 200 from then on, and /readyz 503 until the start is done. The
// two databases must answer and the two logins must be proved, together within 10 s. Nothing else starts before the proof. A media server
// that does not answer does not stop the start: the sweep and the search report it and go on. /readyz does not wait for the first
// search; the end of the first search is one log line.
//
// Stop. On SIGTERM or an interrupt /readyz goes away first. Then the sweep and the search end: each waits for at most two requests to
// the database and one to the media server (5 s each). The gauges are unregistered, which can wait 2 s for a read that is running, the
// health server stops (2 s), the pools close, and the telemetry is flushed (5 s). That is about 24 s at most, so the grace period of the
// process is at least 30 s.
//
// Pools. The calls login has twice SWEEP_PARALLEL connections, the sweeper login three. All of them are kept.
//
// Exit status (ADR 0045): 0 after a signal, also during the start. 2 for invalid settings, found before any socket opens, and for a
// telemetry setup that fails. 1 for everything from the proof of the logins on (a refused login, a schema that is too old, a read copy, a
// database that does not answer), for an occupied health address, and for a part that ends before it was asked to.
//
// Accepted limit (the product owner, 2026-12-21; see Leftovers in runtime/participation). With the right installation ID on a wrong or
// empty database, the search removes the live assistants of this installation, and the proof of the logins cannot see that.
//
// Open limit. Nobody checks that PROVIDER and the ARI address name the same server: with a wrong address, the answer "not found" ends the
// row of a stopped owner while its assistant is still in the call. It has to be decided before a process with this package is deployed.
//
// Logs hold no URL, no password and no person. An error of the database driver can name host and user, never a password.
package participationapp
