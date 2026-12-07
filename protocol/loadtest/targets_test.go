// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

func TestLoadTargetsReadsEveryField(t *testing.T) {
	ts, err := LoadTargets([]byte(`
targets:
  k:
    environment: kind
    url: ws://127.0.0.1:1/v1/ws
    token-env: A_TOKEN
    disposable: true
    grafana:
      url: http://127.0.0.1:3330
      token-file: ~/grafana.token
`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ts.Target("k")
	want := TargetEntry{
		Environment: "kind", URL: "ws://127.0.0.1:1/v1/ws", TokenEnv: "A_TOKEN", Disposable: true,
		Grafana: GrafanaTarget{URL: "http://127.0.0.1:3330", TokenFile: "~/grafana.token"},
	}
	if err != nil || got != want {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := ts.Target("other"); err == nil {
		t.Fatal("an unknown target name was accepted")
	}
}

// The file holds no secret and nothing is silently ignored. An error never repeats a value.
func TestLoadTargetsRefuses(t *testing.T) {
	const secret = "s3cr3t-value-123"
	for name, entry := range map[string]string{
		"a token value":             "{token: " + secret + "}",
		"an unknown grafana key":    "{grafana: {password: " + secret + "}}",
		"a user in the url":         "{url: 'ws://u:" + secret + "@h/v1/ws'}",
		"a query in the url":        "{url: 'ws://h/v1/ws?token=" + secret + "'}",
		"a user in the grafana url": "{grafana: {url: 'http://u:" + secret + "@h'}}",
		"a value as variable name":  "{token-env: " + secret + "}",
		"two token sources":         "{token-env: A, token-file: b}",
		"two grafana token sources": "{grafana: {token-env: A, token-file: b}}",
		"disposable prod":           "{environment: Prod, disposable: true}",
		"disposable dev":            "{environment: dev, disposable: true}",
		"disposable stg":            "{environment: STG, disposable: true}",
		"an unsafe environment":     "{environment: ../x}",
		"a wrong type":              "{disposable: " + secret + "}",
	} {
		if _, err := LoadTargets([]byte("targets:\n  k: " + entry + "\n")); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
	for name, doc := range map[string]string{"empty": "", "an unknown top key": "targets: {}\nmore: 1\n", "two documents": "targets: {k: {}}\n---\ntargets: {}\n"} {
		if _, err := LoadTargets([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestTheExampleTargetFileLoads(t *testing.T) {
	b, err := os.ReadFile(repo.Path(t, "stress", "targets.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargets(b); err != nil {
		t.Fatal(err)
	}
}

func TestEnvironmentNamesAreOnePathSegment(t *testing.T) {
	for _, ok := range []string{"local", "kind", "dev", "perf-7", "a.b_c"} {
		if !ValidEnvironmentName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "a:b", "a b", "trailing.", "con", "NUL.x", strings.Repeat("a", 65)} {
		if ValidEnvironmentName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestATokenGoesInPlainOnlyToLoopback(t *testing.T) {
	for _, c := range []struct {
		transport, address string
		ok                 bool
	}{
		{"ws", "ws://127.0.0.1:1/v1/ws", true},
		{"ws", "ws://localhost/v1/ws", true},
		{"ws", "wss://example.invalid/v1/ws", true},
		{"ws", "ws://example.invalid/v1/ws", false},
		{"ws", "http://example.invalid/v1/ws", false},
		{"sse", "https://example.invalid", true},
		{"sse", "http://[::1]:8787", true},
		{"sse", "http://10.0.0.5:8787", false},
		{"sse", "example.invalid:8787", false},
		{"grpc", "127.0.0.1:8788", true},
		{"grpc", "localhost:8788", true},
		{"grpc", "example.invalid:443", false},
		{"grpc", "dns:///example.invalid:443", false},
		{"pipe", "", true},
	} {
		if err := CheckTokenTransport(c.transport, c.address); (err == nil) != c.ok {
			t.Errorf("%s %s: %v, want ok=%v", c.transport, c.address, err, c.ok)
		}
	}
}

func TestTheBaselineKeyPrefersTheExpectedEnvironment(t *testing.T) {
	for _, c := range []struct {
		target RunTarget
		key    string
		ok     bool
	}{
		{RunTarget{ExpectedEnvironment: "kind"}, "kind", true},
		{RunTarget{Class: TargetClassStarted, ExpectedEnvironment: "perf-7"}, "perf-7", true},
		{RunTarget{ExpectedEnvironment: "dev", StatedEnvironment: "dev"}, "dev", true},
		{RunTarget{ExpectedEnvironment: "dev", StatedEnvironment: "stg"}, "", false},
		{RunTarget{ExpectedEnvironment: "../x"}, "", false},
		{RunTarget{StatedEnvironment: "a/b"}, "", false},
	} {
		if key, ok := BaselineKey(c.target); key != c.key || ok != c.ok {
			t.Errorf("%+v: %q %v", c.target, key, ok)
		}
	}
}

func TestTheRecordSaysItsCaseAndDataLeftOnADisposableTarget(t *testing.T) {
	r := sampleRun()
	r.Case, r.Cleanup.DataLeftOnDisposable, r.Target.ExpectedEnvironment = "fanout-followers-2", true, "kind"
	w := newWriter(t)
	got, err := w.Finish(r)
	if err != nil || got.Verdict != VerdictPass {
		t.Fatalf("%s %v %v", got.Verdict, got.Reasons, err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(w.Dir(), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	js, rep := read("run.json"), read("report.md")
	for _, want := range []string{`"case": "fanout-followers-2"`, `"data_left_on_disposable": true`, `"expected_environment": "kind"`} {
		if !strings.Contains(js, want) {
			t.Errorf("run.json lacks %s", want)
		}
	}
	for _, want := range []string{"| Case | fanout-followers-2 |", "data was left on a disposable target", "| Expected environment | kind |"} {
		if !strings.Contains(rep, want) {
			t.Errorf("report.md lacks %q", want)
		}
	}
}
