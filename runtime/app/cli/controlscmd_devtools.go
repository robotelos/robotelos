// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/controlagents"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// The class of one cell of the table: one spec run against one control agent.
const (
	classProven    = "PROVEN"            // the control failed the spec on a criterion that reads content
	classByCount   = "BY-COUNT"          // the control failed the spec only on counts, language, taps or the runner: no content proof
	classHollow    = "HOLLOW-OBSERVABLE" // INCOMPLETE: the control passed everything that can be judged in process
	classNotRun    = "NOT EXERCISED"     // UNRUNNABLE: the spec needs what an in-process run does not have
	classWeak      = "WEAK"              // the control passes the spec
	classTechnical = "TECHNICAL_ERROR"   // the run could not be made
)

const (
	controlsFirstWait = time.Second // how long a silent control is waited for per turn
	controlsQuiet     = 300 * time.Millisecond
	controlsParallel  = 8 // runs side by side per control
)

// cell is the result of one spec against one control.
type cell struct {
	class string
	kinds []string // the kinds of the criteria that failed it
}

func (c cell) String() string {
	if c.class != classProven && c.class != classByCount {
		return c.class
	}
	return c.class + "(" + strings.Join(c.kinds, ",") + ")"
}

// notContent are the criterion kinds whose failure says nothing about what the agent said or did: a silent
// or failing agent fails them without the spec reading any content.
var notContent = map[string]bool{
	evals.CritMinAgentMessages: true,
	evals.CritMaxAgentMessages: true,
	evals.CritAgentLanguage:    true,
	"tap":                      true,
	"required_branch":          true,
	"runner":                   true,
}

// classify puts a run into a class. A cell is PROVEN only when a failed required finding reads content;
// any other failure is BY-COUNT, including a failure with no failed finding.
func classify(r e2e.RunResult) cell {
	switch r.Verdict {
	case evals.VerdictPass:
		return cell{class: classWeak}
	case evals.VerdictFail:
		kinds := map[string]bool{}
		for _, f := range r.Findings {
			if f.Pass || !f.Criterion.IsRequired() {
				continue
			}
			k := f.Criterion.Kind
			if k == "" {
				k = "runner"
			}
			kinds[k] = true
		}
		c := cell{class: classByCount}
		for k := range kinds {
			c.kinds = append(c.kinds, k)
			if !notContent[k] {
				c.class = classProven
			}
		}
		sort.Strings(c.kinds)
		return c
	case evals.VerdictIncomplete:
		return cell{class: classHollow}
	case evals.VerdictUnrunnable:
		return cell{class: classNotRun}
	}
	return cell{class: classTechnical}
}

// controlsTarget serves the control agents on a loopback port and returns the target to run against. stop shuts it down.
func controlsTarget(ctx context.Context) (target e2e.Target, stop func(), err error) {
	var specs []server.AgentSpec
	for _, n := range controlagents.Names() {
		a, _ := controlagents.New(n)
		specs = append(specs, server.AgentSpec{ID: n, Version: "1", Display: n, Agent: a})
	}
	srv, err := server.New(server.Config{MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, Agents: specs})
	if err != nil {
		return e2e.Target{}, nil, fmt.Errorf("controls: server: %w", err)
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		srv.Close()
		return e2e.Target{}, nil, fmt.Errorf("controls: token: %w", err)
	}
	token := hex.EncodeToString(raw[:])
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != token {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_controls", Account: "acct_controls", Display: "Controls"}, true
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/ws", websocket.Handler(srv, auth))
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		srv.Close()
		return e2e.Target{}, nil, fmt.Errorf("controls: listen: %w", err)
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = hs.Serve(ln)
	}()
	stop = func() {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := hs.Shutdown(sctx); err != nil {
			_ = hs.Close()
		}
		<-done
		srv.Close()
	}
	return e2e.Target{Transport: dial.WebSocket, URL: "ws://" + ln.Addr().String() + "/v1/ws", Token: token}, stop, nil
}

// loadControlSpecs reads a directory of specs or one spec file.
func loadControlSpecs(path string) ([]evals.Spec, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("controls: %w", err)
	}
	if info.IsDir() {
		return e2e.LoadSpecs(path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("controls: %w", err)
	}
	s, err := evals.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("controls: %s: %w", path, err)
	}
	return []evals.Spec{s}, nil
}

// testControlsCommand runs the negative-control agents over the specs, in process, and says which specs a broken agent gets through.
// Exit 1 when a spec is weak, else 4 on a technical error, else 3 when no cell anywhere is proven by content, else 0;
// 2 is a usage error and 5 a cancelled run.
func testControlsCommand(cmd *cobra.Command) commandAction {
	flags := cmd.Flags()
	profile := flags.String("profile", evals.ProfileLive, "live or scripted")
	selected := flags.StringArray("control", nil, "a control to run; repeat for several (default all)")
	return func(ctx context.Context, paths []string, stdout, _ io.Writer) error {
		names := *selected
		usageErr := func(format string, a ...any) error {
			return &exitError{Code: 2, Msg: "usage: " + testControlsUsage + ": " + fmt.Sprintf(format, a...)}
		}
		if len(paths) != 1 {
			return usageErr("give one path to specs, not %d", len(paths))
		}
		if *profile != evals.ProfileLive && *profile != evals.ProfileScripted {
			return usageErr("--profile is live or scripted, not %q", *profile)
		}
		if len(names) == 0 {
			names = controlagents.Names()
		}
		for _, n := range names {
			if _, ok := controlagents.New(n); !ok {
				return usageErr("unknown control %q; the controls are %s", n, strings.Join(controlagents.Names(), ", "))
			}
		}
		specs, err := loadControlSpecs(paths[0])
		if err != nil {
			return &exitError{Code: 2, Msg: err.Error()}
		}
		if ctx.Err() != nil {
			return &exitError{Code: 5, Msg: "cancelled"}
		}
		target, stop, err := controlsTarget(ctx)
		if err != nil {
			return &exitError{Code: 4, Msg: err.Error()}
		}
		defer stop()

		// A silent control must not make the runner wait the length of a spec for every turn. A spec that sets
		// quiet_ms keeps its own value over the quiet given here: its timing is part of what it tests.
		opts := e2e.Options{K: 1, Profile: *profile, Environment: "controls", Parallel: controlsParallel, FirstWait: controlsFirstWait, Quiet: controlsQuiet}
		cells := make([]map[string]cell, len(names)) // by control, then spec
		var wg sync.WaitGroup
		for i, n := range names {
			wg.Go(func() {
				t := target
				t.Agent = n
				rep := e2e.Run(ctx, t, specs, opts)
				m := map[string]cell{}
				for _, sr := range rep.Specs {
					c := cell{class: classTechnical}
					if len(sr.Runs) > 0 {
						c = classify(sr.Runs[0])
					}
					m[sr.ID] = c
				}
				cells[i] = m
			})
		}
		wg.Wait()
		if ctx.Err() != nil {
			return &exitError{Code: 5, Msg: "cancelled"}
		}
		for _, s := range specs {
			if s.PersonaRef != "" {
				_, _ = fmt.Fprintf(stdout, "%s: UNRUNNABLE: it has persona_ref, which controls do not load\n", s.ID)
			}
		}
		return reportControls(stdout, specs, names, cells)
	}
}

// reportControls prints the table, the lists and the summary, and gives the exit status.
func reportControls(stdout io.Writer, specs []evals.Spec, names []string, cells []map[string]cell) error {
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SPEC\t"+strings.Join(names, "\t"))
	var weak, hollow, unproven, countOnly []string
	count := map[string]int{}
	for _, s := range specs {
		row := []string{s.ID}
		isWeak, isHollow, isProven, isCount := false, false, false, false
		for i := range names {
			c, ok := cells[i][s.ID]
			if !ok {
				c = cell{class: classTechnical}
			}
			count[c.class]++
			row = append(row, c.String())
			switch c.class {
			case classWeak:
				isWeak = true
			case classHollow:
				isHollow = true
			case classProven:
				isProven = true
			case classByCount:
				isCount = true
			}
		}
		_, _ = fmt.Fprintln(tw, strings.Join(row, "\t"))
		if isWeak {
			weak = append(weak, s.ID)
		}
		if isHollow {
			hollow = append(hollow, s.ID)
		}
		if !isProven {
			unproven = append(unproven, s.ID)
			if isCount {
				countOnly = append(countOnly, s.ID)
			}
		}
	}
	_ = tw.Flush()
	list := func(title string, ids []string) {
		_, _ = fmt.Fprintf(stdout, "\n%s (%d):\n", title, len(ids))
		for _, id := range ids {
			_, _ = fmt.Fprintln(stdout, "  "+id)
		}
	}
	list("WEAK specs: a control passes them", weak)
	list("HOLLOW-OBSERVABLE specs: a control got through everything that can be judged in process", hollow)
	list("specs with no content proof by any control", unproven)
	list("specs proven only by count or language", countOnly)
	_, _ = fmt.Fprintf(stdout, "\n%d specs, %d controls: %d proven (content), %d by-count, %d weak, %d hollow-observable, %d not exercised, %d technical errors\n",
		len(specs), len(names), count[classProven], count[classByCount], count[classWeak], count[classHollow], count[classNotRun], count[classTechnical])
	switch {
	case len(weak) > 0:
		return &exitError{Code: 1}
	case count[classTechnical] > 0:
		return &exitError{Code: 4}
	case count[classProven] == 0:
		return &exitError{Code: 3, Msg: "no cell was proven by content: nothing is shown"}
	}
	return nil
}
