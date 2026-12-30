// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package journey holds the opt-in test of the documented local journey: a released CLI starts the platform with
// "robotelos dev up", and the person signs in, adds a user, takes an agent to prod and chats with it. The test is
// behind the build tag devupjourney (journey_test.go). This file holds the helpers, which have ordinary unit tests.
//
// The package imports the standard library only. It tests the released program from outside and shares no code with it
// (internal/architecture checks that).
package journey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"
)

// checkSnapshot refuses a CLI that is not a stamped, clean build. It reads the output of "robotelos version -o json".
// A build without a stamp reports the version "dev"; a build from a modified tree reports treeState "dirty".
func checkSnapshot(versionJSON []byte) error {
	var info struct {
		Version   string `json:"version"`
		TreeState string `json:"treeState"`
	}
	if err := json.Unmarshal(versionJSON, &info); err != nil {
		return fmt.Errorf("the output of version -o json is not JSON: %w", err)
	}
	switch {
	case info.Version == "":
		return errors.New("the CLI reports no version")
	case info.Version == "dev":
		return errors.New(`the CLI version is "dev": it is an unstamped build, not a snapshot`)
	case info.TreeState != "clean":
		return fmt.Errorf("the CLI treeState is %q, want \"clean\"", info.TreeState)
	}
	return nil
}

// childEnv is the whole environment of the CLI under test. It is built from nothing: PATH is one empty directory, so
// docker and the server binaries cannot be found, and the configuration, home and temporary directories are inside
// root. Of the parent environment only the variables Windows needs to run a process are passed on. No ROBOTELOS_* other
// than ROBOTELOS_CONFIG and no DOCKER_* variable reaches the child.
func childEnv(parent func(string) string, root string) []string {
	env := []string{
		"PATH=" + filepath.Join(root, "emptypath"),
		"ROBOTELOS_CONFIG=" + filepath.Join(root, "state", "config"),
		"HOME=" + filepath.Join(root, "home"),
		"USERPROFILE=" + filepath.Join(root, "home"),
		"APPDATA=" + filepath.Join(root, "home", "appdata"),
		"LOCALAPPDATA=" + filepath.Join(root, "home", "localappdata"),
		"TEMP=" + filepath.Join(root, "tmp"),
		"TMP=" + filepath.Join(root, "tmp"),
		"TMPDIR=" + filepath.Join(root, "tmp"),
	}
	for _, k := range []string{"SystemRoot", "windir", "PATHEXT"} {
		if v := parent(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// step is one line of the journey. A nil run means that no check is written for it yet.
type step struct {
	name string
	run  func(context.Context) error
}

// runSteps runs the steps in order and stops at the first one that fails or has no check.
func runSteps(ctx context.Context, steps []step) error {
	for i, s := range steps {
		if s.run == nil {
			return fmt.Errorf("step %d (%s): no check written yet", i+1, s.name)
		}
		if err := s.run(ctx); err != nil {
			return fmt.Errorf("step %d (%s): %w", i+1, s.name, err)
		}
	}
	return nil
}

// waitHealthy polls url until it answers 200. It fails when the process exits first, with any status, or when ctx ends
// first. Both failures quote the output of the process.
func waitHealthy(ctx context.Context, url string, exited <-chan error, output func() string, every time.Duration) error {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case err := <-exited:
			status := "status 0"
			if err != nil {
				status = err.Error()
			}
			return fmt.Errorf("the process exited (%s) before %s answered 200; its output:\n%s", status, url, output())
		case <-ctx.Done():
			return fmt.Errorf("the deadline passed (%w) before %s answered 200; the output so far:\n%s", ctx.Err(), url, output())
		case <-ticker.C:
			if answers200(ctx, url) {
				return nil
			}
		}
	}
}

func answers200(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}
