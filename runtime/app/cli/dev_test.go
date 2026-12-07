// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/devstack"
)

func TestDoctorTextMarksEachCheck(t *testing.T) {
	var out bytes.Buffer
	writeDoctorText(&out, []devstack.CheckResult{
		{Name: "docker", OK: true, Detail: "server 27.0.1"},
		{Name: "gateway http port", OK: false, Detail: "127.0.0.1:8787 is in use"},
	})
	got := out.String()
	for _, want := range []string{"ok    docker", "FAIL  gateway http port", "127.0.0.1:8787 is in use"} {
		if !strings.Contains(got, want) {
			t.Fatalf("report lacks %q:\n%s", want, got)
		}
	}
}

func TestDevDoctorRejectsExtraArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "doctor", "surprise"}, &out, &errOut, func(string) string { return "" })
	if err == nil {
		t.Fatal("doctor takes no positional arguments")
	}
}

func TestDevHelpTellsWhichBinariesRunAndThatNothingIsLinked(t *testing.T) {
	var out strings.Builder
	if err := run(t.Context(), []string{"help", "dev"}, &out, &out, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"robotelos-data-plane", "robotelos-migrate", "--database-url", "NOBYPASSRLS"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the help of dev lacks %q:\n%s", want, out.String())
		}
	}
}

func TestTheDatabaseURLComesFromTheFlagTheFileOrTheEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(file, []byte("postgres://owner:fromfile@h/db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		switch k {
		case "ROBOTELOS_DEV_DATABASE_URL":
			return "postgres://owner:fromenv@h/db"
		case "ROBOTELOS_DATABASE_URL":
			return "postgres://real:production@prod/db" // set for other tools: dev up must never use it
		}
		return ""
	}
	for _, tc := range []struct{ flag, file, want string }{
		{"postgres://owner:flag@h/db", "", "postgres://owner:flag@h/db"},
		{"", file, "postgres://owner:fromfile@h/db"},
		{"", "", "postgres://owner:fromenv@h/db"},
	} {
		got, err := resolveDatabaseURL(tc.flag, tc.file, env)
		if err != nil || got != tc.want {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
	if _, err := resolveDatabaseURL("postgres://x@h/db", file, env); err == nil {
		t.Error("the flag and the file together are ambiguous")
	}
	if _, err := resolveDatabaseURL("", filepath.Join(t.TempDir(), "missing"), env); err == nil {
		t.Error("an unreadable file is an error")
	}
	onlyOther := func(k string) string {
		if k == "ROBOTELOS_DATABASE_URL" {
			return "postgres://real:production@prod/db"
		}
		return ""
	}
	if got, err := resolveDatabaseURL("", "", onlyOther); err != nil || got != "" {
		t.Errorf("ROBOTELOS_DATABASE_URL belongs to other tools; dev up must use the container: %q %v", got, err)
	}
	if got, err := resolveDatabaseURL("", "", func(string) string { return "" }); err != nil || got != "" {
		t.Errorf("no URL at all means the container: %q %v", got, err)
	}
}
