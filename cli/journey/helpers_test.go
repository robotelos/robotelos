// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckSnapshotRefusesABuildThatIsNotACleanSnapshot(t *testing.T) {
	cases := []struct {
		name, json, wantErr string
	}{
		{"stamped and clean", `{"version":"0.1.0-snapshot.3","treeState":"clean"}`, ""},
		{"plain release", `{"version":"1.2.3","treeState":"clean"}`, ""},
		{"version dev", `{"version":"dev","treeState":"clean"}`, `version is "dev"`},
		{"no version", `{"treeState":"clean"}`, "no version"},
		{"dirty tree", `{"version":"0.1.0","treeState":"dirty"}`, `treeState is "dirty"`},
		{"unknown tree", `{"version":"0.1.0"}`, `treeState is ""`},
		{"not json", `robotelos 0.1.0`, "not JSON"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkSnapshot([]byte(c.json))
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("error %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestChildEnvIsBuiltFromAnAllowlist(t *testing.T) {
	parent := map[string]string{
		"PATH": "/usr/bin", "DOCKER_HOST": "npipe:////./pipe/docker_engine", "DOCKER_CONFIG": "/x",
		"ROBOTELOS_TOKEN": "t", "ROBOTELOS_CONFIG": "/home/me/.robotelos/config", "ROBOTELOS_DEV_DATABASE_URL": "u",
		"SystemRoot": `C:\Windows`, "windir": `C:\Windows`, "AWS_SECRET_ACCESS_KEY": "s", "HOME": "/home/me",
	}
	root := t.TempDir()
	env := childEnv(func(k string) string { return parent[k] }, root)

	got := map[string]string{}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			t.Fatalf("entry %q has no =", kv)
		}
		if _, dup := got[strings.ToUpper(k)]; dup {
			t.Errorf("variable %s is set twice", k)
		}
		got[strings.ToUpper(k)] = v
	}
	for k := range got {
		if strings.HasPrefix(k, "DOCKER_") || (strings.HasPrefix(k, "ROBOTELOS_") && k != "ROBOTELOS_CONFIG") || k == "AWS_SECRET_ACCESS_KEY" {
			t.Errorf("variable %s must not reach the child", k)
		}
	}
	if got["SYSTEMROOT"] != `C:\Windows` {
		t.Errorf("SystemRoot = %q, want it passed through", got["SYSTEMROOT"])
	}
	for _, k := range []string{"PATH", "ROBOTELOS_CONFIG", "HOME", "USERPROFILE", "TEMP", "TMP"} {
		v := got[k]
		if v == "" || !strings.HasPrefix(v, root+string(filepath.Separator)) {
			t.Errorf("%s = %q, want a path inside %s", k, v, root)
		}
	}
	if strings.Contains(got["PATH"], string(filepath.ListSeparator)) {
		t.Errorf("PATH = %q, want exactly one directory", got["PATH"])
	}
}

func TestRunStepsStopsAtTheFirstStepWithoutACheck(t *testing.T) {
	var ran []string
	mk := func(name string) func(context.Context) error {
		return func(context.Context) error { ran = append(ran, name); return nil }
	}
	steps := []step{{"start", mk("start")}, {"admin login", nil}, {"second user", mk("second user")}}
	err := runSteps(context.Background(), steps)
	if err == nil || err.Error() != "step 2 (admin login): no check written yet" {
		t.Fatalf("error = %v", err)
	}
	if len(ran) != 1 || ran[0] != "start" {
		t.Errorf("ran %v, want only the first step", ran)
	}

	boom := errors.New("boom")
	err = runSteps(context.Background(), []step{{"start", func(context.Context) error { return boom }}})
	if !errors.Is(err, boom) || !strings.HasPrefix(err.Error(), "step 1 (start): ") {
		t.Errorf("error = %v, want step 1 (start) wrapping boom", err)
	}
}

func TestWaitHealthyNeedsAPositiveSignal(t *testing.T) {
	out := func() string { return "line one\nline two" }

	t.Run("answers 200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := waitHealthy(ctx, srv.URL, make(chan error), out, 10*time.Millisecond); err != nil {
			t.Fatalf("not healthy: %v", err)
		}
	})
	t.Run("a 500 is not healthy", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		if err := waitHealthy(ctx, srv.URL, make(chan error), out, 10*time.Millisecond); err == nil {
			t.Fatal("a 500 counted as healthy")
		}
	})
	t.Run("exit with status 0 fails and quotes the output", func(t *testing.T) {
		exited := make(chan error, 1)
		exited <- nil
		err := waitHealthy(context.Background(), "http://127.0.0.1:1/healthz", exited, out, 10*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "exited") || !strings.Contains(err.Error(), "line two") {
			t.Fatalf("error = %v, want an exit failure quoting the output", err)
		}
	})
	t.Run("exit with an error fails", func(t *testing.T) {
		exited := make(chan error, 1)
		exited <- errors.New("exit status 1")
		err := waitHealthy(context.Background(), "http://127.0.0.1:1/healthz", exited, out, 10*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "exit status 1") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("deadline fails and quotes the output", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		err := waitHealthy(ctx, "http://127.0.0.1:1/healthz", make(chan error), out, 10*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "deadline") || !strings.Contains(err.Error(), "line one") {
			t.Fatalf("error = %v, want a deadline failure quoting the output", err)
		}
	})
}
