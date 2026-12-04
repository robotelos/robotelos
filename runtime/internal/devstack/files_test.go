// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// regularFile creates a regular file, so that any path below it cannot be created.
func regularFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// closedPortURL returns a loopback database URL whose port has no listener.
func closedPortURL(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("postgres://u:p@127.0.0.1:%d/db?sslmode=disable&connect_timeout=2", port)
}

func TestDirWritableCreatesTheDirectoryAndLeavesNoProbeFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "nested")
	if err := dirWritable(dir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("the directory must be created: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("the probe file must be removed, found %d entries", len(entries))
	}
}

func TestDirWritableReportsAPathThatCannotBeCreated(t *testing.T) {
	dir := filepath.Join(regularFile(t), "sub")
	err := dirWritable(dir)
	if err == nil {
		t.Fatal("a path below a regular file must be refused")
	}
	if !strings.HasPrefix(err.Error(), "create "+dir+": ") {
		t.Fatalf("want the create-directory error for %s, got %v", dir, err)
	}
}

func TestWriteEnvFileWritesTheDatabaseEnvironmentInTheStateDir(t *testing.T) {
	o := Options{StateDir: filepath.Join(t.TempDir(), "state")}
	if err := writeEnvFile(o, State{PostgresPassword: "abc123"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(o.StateDir, "postgres.env")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "POSTGRES_PASSWORD=abc123\nPOSTGRES_DB=" + dbName + "\n"; string(got) != want {
		t.Fatalf("env file = %q, want %q", got, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("the env file holds a secret and must not be readable by others: %v", info.Mode().Perm())
		}
	}
}

func TestWriteEnvFileFailsWhenTheStateDirIsAFile(t *testing.T) {
	o := Options{StateDir: regularFile(t)}
	err := writeEnvFile(o, State{PostgresPassword: "abc123"})
	if err == nil || !strings.HasPrefix(err.Error(), "create "+o.StateDir+": ") {
		t.Fatalf("want the create-directory error, got %v", err)
	}
}

func TestWaitForPostgresTimesOutOnAClosedPort(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := waitForPostgres(ctx, closedPortURL(t), time.Nanosecond)
	if err == nil || !strings.HasPrefix(err.Error(), "PostgreSQL did not become ready within 1ns: ") {
		t.Fatalf("want the timeout error, got %v", err)
	}
}

func TestWaitForPostgresStopsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start := time.Now()
	// The timeout is far away (and short enough to fail the test, not hang it, without the case): only the cancellation can end the wait. Without the ctx.Done case the call keeps
	// retrying until the timeout and then wraps the open error, which also matches context.Canceled, so the
	// duration and the message prefix are what tell the two apart.
	err := waitForPostgres(ctx, closedPortURL(t), 30*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if strings.HasPrefix(err.Error(), "PostgreSQL did not become ready") {
		t.Fatalf("the wait must end on the cancellation, not on the timeout: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("a cancelled context must end the wait at once, it took %s", elapsed)
	}
}

func TestLoadOrCreateStateRefusesInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadOrCreateState(dir)
	if err == nil || !strings.HasPrefix(err.Error(), "parse "+path+": ") {
		t.Fatalf("want the parse error, got %v", err)
	}
	if st != (State{}) {
		t.Fatalf("no state must be returned with an error: %+v", st)
	}
}

func TestLoadOrCreateStateReportsAnUnreadableStateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := LoadOrCreateState(dir)
	if err == nil || !strings.HasPrefix(err.Error(), "read "+path+": ") {
		t.Fatalf("want the read error, got %v", err)
	}
	if info, statErr := os.Stat(path); statErr != nil || !info.IsDir() {
		t.Fatalf("state.json must be left as it was, a directory: %v", statErr)
	}
}

func TestLoadOrCreateStateRefusesAStateWithoutAToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	body := []byte(`{"postgres_password":"aa","app_password":"bb","worker_password":"cc"}`)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadOrCreateState(dir)
	if err == nil || !strings.HasPrefix(err.Error(), path+": token is missing") {
		t.Fatalf("want the missing-token error, got %v", err)
	}
	if st != (State{}) {
		t.Fatalf("no state must be returned with an error: %+v", st)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, body) {
		t.Fatalf("a refused state file must not be rewritten, now: %s", after)
	}
}
