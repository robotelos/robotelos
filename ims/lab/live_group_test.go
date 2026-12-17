//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"slices"
	"testing"
)

// runningGroup runs the cases and the controls of one group and tells the results how each of them ended.
type runningGroup struct {
	t     *testing.T
	asked []string // the cases that the body asked for, also those that -run leaves out
}

// caseRun is one case while it runs.
type caseRun struct {
	ctx context.Context
	id  string
	log func(format string, values ...any)
}

// runGroup writes the passes of the group after body has returned. A body that panics or stops never gets there.
func runGroup(t *testing.T, g group, body func(*runningGroup)) {
	t.Helper()
	t.Run(g.name, func(t *testing.T) {
		if err := live.results.begin(g); err != nil {
			t.Fatal(err)
		}
		running := &runningGroup{t: t}
		body(running)
		if !slices.Equal(running.asked, g.cases) {
			t.Fatalf("this group must ask for its cases in the order of the layout\n%q\nand not\n%q", g.cases, running.asked)
		}
		complete, err := live.results.end()
		if err != nil {
			t.Fatal(err)
		}
		if !complete {
			t.Log("Not every case of this group ran and passed, so the result file has no pass from it.")
		}
	})
}

// run runs one case as a test of its own.
func (g *runningGroup) run(id string, place func(caseRun) error) {
	g.t.Helper()
	g.asked = append(g.asked, id)
	g.t.Run(id, func(t *testing.T) {
		live.used = true
		failure := place(caseRun{ctx: t.Context(), id: id, log: t.Logf})
		if err := live.results.caseEnded(id, failure); err != nil {
			t.Error(err)
		}
		if failure != nil {
			t.Fatal(failure)
		}
	})
}

// firstProblem returns the first error of these checks of one call. One fault can fail several checks, so their order decides
// which observation the result file gets. It is the order of the Python proof, with one difference. When a busy phone rings
// twice and one INVITE passed the server twice, the result here is wrong-path, and there phone-rang-again.
func firstProblem(checks ...error) error {
	for _, err := range checks {
		if err != nil {
			return err
		}
	}
	return nil
}

// control runs a check that can take back the passes of the cases before it. The check returns an error, and what it looked at.
func (g *runningGroup) control(name string, check func() (string, error)) {
	g.t.Helper()
	evidence, failure := check()
	if err := live.results.controlEnded(name, failure); err != nil {
		g.t.Error(err)
	}
	if failure != nil {
		g.t.Errorf("the control %q failed: %v", name, failure)
		return
	}
	g.t.Logf("the control %q passed: %s", name, evidence)
}

// caseRun is for a control that places a call. id is the name of its files.
func (g *runningGroup) caseRun(id string) caseRun {
	return caseRun{ctx: g.t.Context(), id: id, log: g.t.Logf}
}

// everyCasePassed is asked before a control that needs the calls of the group, or that places one of its own.
func (g *runningGroup) everyCasePassed() bool { return live.results.everyCasePassed() }

// withServer runs the Application Server during body. That it ends without an error is a control of the group.
func (g *runningGroup) withServer(body func()) {
	g.t.Helper()
	server, err := live.startServer(g.t.Context(), serverHost)
	if err != nil {
		g.t.Fatal(err)
	}
	defer server.kill()
	body()
	g.control(serverStops, func() (string, error) { return "exit status 0 after SIGTERM", server.stop() })
}
