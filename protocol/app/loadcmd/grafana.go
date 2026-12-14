// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// grafanaTokenEnv names the variable that holds the service account token of the Grafana at
// --grafana-url. Like the server token it is never a flag. A local stack needs none.
const grafanaTokenEnv = "ROBOTELOS_GRAFANA_TOKEN"

// markRun writes the start annotation of a run at the Grafana of the connection and returns the
// function that writes the end annotation. Without a Grafana both do nothing. A start that cannot
// be written is an error; an end that cannot be written is a warning, because the run is done.
func markRun(ctx context.Context, conn connection, runID, suite string, stderr io.Writer) (end func(), err error) {
	if conn.grafanaURL == "" {
		return func() {}, nil
	}
	g := loadtest.Grafana{URL: conn.grafanaURL, Token: conn.grafanaToken}
	m := loadtest.RunMark{RunID: runID, Suite: suite, Commit: loadtest.CurrentEnv().Commit, Target: targetName(conn.url)}
	if err := g.Annotate(ctx, "start", m, time.Now()); err != nil {
		return nil, fmt.Errorf("mark the run: %w", err)
	}
	return func() {
		// Not the context of the run: an interrupted run is marked at its end too.
		if err := g.Annotate(context.Background(), "end", m, time.Now()); err != nil {
			say(stderr, "WARNING: %v\n", err)
		}
	}, nil
}

// targetName is the --url of a run without anything that could be a credential.
func targetName(address string) string {
	if address == "" {
		return "in-process"
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		u, err = url.Parse("//" + address) // the host:port of gRPC
		if err != nil {
			return "external"
		}
	}
	return u.Host
}
