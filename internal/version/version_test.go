// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package version

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func reader(version string, settings map[string]string) func() (*debug.BuildInfo, bool) {
	return func() (*debug.BuildInfo, bool) {
		bi := &debug.BuildInfo{}
		bi.Main.Version = version
		for k, v := range settings {
			bi.Settings = append(bi.Settings, debug.BuildSetting{Key: k, Value: v})
		}
		return bi, true
	}
}

func withVars(t *testing.T, v, c, ts, d string) {
	t.Helper()
	ov, oc, ot, od := Version, Commit, TreeState, Date
	Version, Commit, TreeState, Date = v, c, ts, d
	t.Cleanup(func() { Version, Commit, TreeState, Date = ov, oc, ot, od })
}

func TestLdflagsWin(t *testing.T) {
	withVars(t, "1.2.3", "abcdef0123", "dirty", "2026-01-02T03:04:05Z")
	got := get(reader("v9.9.9", map[string]string{"vcs.revision": "ffffffffff", "vcs.modified": "false", "vcs.time": "other"}))
	want := Info{Version: "1.2.3", Commit: "abcdef0123", TreeState: "dirty", Date: "2026-01-02T03:04:05Z", GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestLeadingVIsRemoved(t *testing.T) {
	withVars(t, "v1.2.3", "", "", "")
	if got := get(reader("", nil)).Version; got != "1.2.3" {
		t.Fatalf("linker value: got %q", got)
	}
	withVars(t, "", "", "", "")
	if got := get(reader("v0.4.0", nil)).Version; got != "0.4.0" {
		t.Fatalf("build info: got %q", got)
	}
	if got := get(reader("v0.4.0-rc.1+dirty", nil)).Version; got != "0.4.0-rc.1+dirty" {
		t.Fatalf("pre-release: got %q", got)
	}
}

func TestBuildInfoFallback(t *testing.T) {
	withVars(t, "", "", "", "")
	got := get(reader("v0.4.0", map[string]string{"vcs.revision": "0123456789abcdef", "vcs.modified": "true", "vcs.time": "2026-02-03T00:00:00Z"}))
	if got.Version != "0.4.0" || got.Commit != "0123456789abcdef" || got.TreeState != "dirty" || got.Date != "2026-02-03T00:00:00Z" {
		t.Fatalf("got %+v", got)
	}
	got = get(reader("v0.4.0", map[string]string{"vcs.modified": "false"}))
	if got.TreeState != "clean" {
		t.Fatalf("modified=false must be clean, got %q", got.TreeState)
	}
	got = get(reader("v0.4.0", map[string]string{"vcs.modified": "garbage"}))
	if got.TreeState != "" {
		t.Fatalf("unknown modified value must stay empty, got %q", got.TreeState)
	}
}

func TestLinkerValuesBeatEachBuildInfoSetting(t *testing.T) {
	withVars(t, "", "linkercommit", "clean", "linkerdate")
	got := get(reader("", map[string]string{"vcs.revision": "r", "vcs.modified": "true", "vcs.time": "t"}))
	if got.Commit != "linkercommit" || got.TreeState != "clean" || got.Date != "linkerdate" {
		t.Fatalf("got %+v", got)
	}
}

func TestDevFallbacks(t *testing.T) {
	withVars(t, "", "", "", "")
	for name, rd := range map[string]func() (*debug.BuildInfo, bool){
		"devel":    reader("(devel)", nil),
		"empty":    reader("", nil),
		"no build": func() (*debug.BuildInfo, bool) { return nil, false },
		"nil info": func() (*debug.BuildInfo, bool) { return nil, true },
	} {
		got := get(rd)
		if got.Version != "dev" || got.Commit != "" || got.TreeState != "" || got.Date != "" {
			t.Errorf("%s: got %+v", name, got)
		}
		if got.GoVersion != runtime.Version() || got.Platform != runtime.GOOS+"/"+runtime.GOARCH {
			t.Errorf("%s: runtime fields: %+v", name, got)
		}
	}
}

func TestGetUsesRealBuildInfo(t *testing.T) {
	withVars(t, "", "", "", "")
	if got := Get(); got.Version == "" || got.GoVersion == "" {
		t.Fatalf("Get must always fill Version and GoVersion: %+v", got)
	}
}

func TestString(t *testing.T) {
	full := Info{Version: "1.0.0", Commit: "0123456789", TreeState: "dirty", Date: "2026-01-01T00:00:00Z", GoVersion: "go1.27"}
	if got, want := full.String("robotelos"), "robotelos 1.0.0 (commit 0123456, dirty, built 2026-01-01T00:00:00Z, go1.27)"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	clean := Info{Version: "dev", Commit: "abc", TreeState: "clean", GoVersion: "go1.27"}
	if got, want := clean.String("x"), "x dev (commit abc, built unknown, go1.27)"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	unknown := Info{Version: "dev", GoVersion: "go1.27"}
	if got, want := unknown.String("x"), "x dev (commit unknown, built unknown, go1.27)"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if strings.Contains(full.String("x"), "\n") {
		t.Fatal("String must be one line")
	}
}

func TestInfoJSONNames(t *testing.T) {
	raw, err := json.Marshal(Info{Version: "v", Commit: "c", TreeState: "clean", Date: "d", GoVersion: "g", Platform: "p"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":"v","commit":"c","treeState":"clean","buildDate":"d","goVersion":"g","platform":"p"}`
	if string(raw) != want {
		t.Fatalf("got %s want %s", raw, want)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, bytes.ErrTooLarge }

func TestHandleFlag(t *testing.T) {
	withVars(t, "1.0.0", "0123456789", "clean", "now")
	var out bytes.Buffer
	if !HandleFlag("robotelos", []string{"--version"}, &out) {
		t.Fatal("--version must be handled")
	}
	if !strings.HasPrefix(out.String(), "robotelos 1.0.0 (commit 0123456") || !strings.HasSuffix(out.String(), "\n") {
		t.Fatalf("output %q", out.String())
	}
	for _, args := range [][]string{nil, {}, {"--version", "x"}, {"-version"}, {"version"}, {"x", "--version"}} {
		out.Reset()
		if HandleFlag("robotelos", args, &out) || out.Len() != 0 {
			t.Errorf("%v must not be handled (out %q)", args, out.String())
		}
	}
	if !HandleFlag("robotelos", []string{"--version"}, failWriter{}) {
		t.Fatal("a failed write is ignored; the flag is still handled")
	}
}

func TestAttrs(t *testing.T) {
	withVars(t, "1.0.0", "0123456789", "", "")
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("started", Attrs()...)
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["version"] != "1.0.0" || rec["commit"] != "0123456789" {
		t.Fatalf("record %v", rec)
	}
	withVars(t, "1.0.0", "", "", "")
	attrs := Attrs()
	if len(attrs) != 2 || attrs[1].(slog.Attr).Value.String() != "unknown" {
		t.Fatalf("missing commit must log unknown: %v", attrs)
	}
}
