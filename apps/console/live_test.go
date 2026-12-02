// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeUsers(t *testing.T, home, body string) {
	t.Helper()
	dir := filepath.Join(home, ".robotelos", "dev")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func noEnv(string) string { return "" }

func TestLiveServerReadsTheUsersOfTheLocalStack(t *testing.T) {
	home := t.TempDir()
	writeUsers(t, home, `[{"name":"Alice","token":"tok-a"},{"name":"Bob","token":"tok-b"}]`)
	info := liveServer(noEnv, home)
	if info.Error != "" || info.Mode != "live" {
		t.Fatalf("info: %+v", info)
	}
	if info.SSEURL != "http://127.0.0.1:8787" || info.WebSocketURL != "ws://127.0.0.1:8787/v1/ws" || info.GRPCAddr != "127.0.0.1:8788" {
		t.Fatalf("addresses: %+v", info)
	}
	if len(info.Users) != 2 || info.Users[0] != (DemoUser{"Alice", "tok-a"}) || info.Users[1] != (DemoUser{"Bob", "tok-b"}) {
		t.Fatalf("users: %+v", info.Users)
	}
}

func TestLiveServerAddressesCanBeChanged(t *testing.T) {
	home := t.TempDir()
	writeUsers(t, home, `[{"name":"Alice","token":"t"}]`)
	env := func(k string) string {
		return map[string]string{"CONSOLE_SERVER": "https://robotelos.example:9000/", "CONSOLE_GRPC": "robotelos.example:9001"}[k]
	}
	info := liveServer(env, home)
	if info.SSEURL != "https://robotelos.example:9000" || info.WebSocketURL != "wss://robotelos.example:9000/v1/ws" || info.GRPCAddr != "robotelos.example:9001" {
		t.Fatalf("addresses: %+v", info)
	}
}

func TestLiveServerWithoutAStackSaysHowToStartOne(t *testing.T) {
	info := liveServer(noEnv, t.TempDir())
	if !strings.Contains(info.Error, "robotelos dev up") || len(info.Users) != 0 {
		t.Fatalf("info: %+v", info)
	}
	home := t.TempDir()
	writeUsers(t, home, `not json`)
	if info := liveServer(noEnv, home); info.Error == "" {
		t.Fatal("a broken users file must be reported")
	}
}
