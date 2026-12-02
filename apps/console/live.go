// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// liveServer describes the local stack that `robotelos dev up` runs: the real gateway on PostgreSQL.
// The people to sign in as are read from ~/.robotelos/dev/users.json, which `dev up` writes.
//
//	CONSOLE_SERVER     the HTTP address of the gateway (default http://127.0.0.1:8787)
//	CONSOLE_GRPC       its gRPC address (default 127.0.0.1:8788)
//	CONSOLE_STATE_DIR  where users.json is (default ~/.robotelos/dev)
//
// A stack that is not running or not started yet is reported in Error, for the UI to show.
func liveServer(getenv func(string) string, home string) ServerInfo {
	base := strings.TrimRight(orDefault(getenv("CONSOLE_SERVER"), "http://127.0.0.1:8787"), "/")
	info := ServerInfo{
		Mode:     "live",
		SSEURL:   base,
		GRPCAddr: orDefault(getenv("CONSOLE_GRPC"), "127.0.0.1:8788"),
	}
	switch {
	case strings.HasPrefix(base, "https://"):
		info.WebSocketURL = "wss://" + strings.TrimPrefix(base, "https://") + "/v1/ws"
	default:
		info.WebSocketURL = "ws://" + strings.TrimPrefix(base, "http://") + "/v1/ws"
	}
	dir := orDefault(getenv("CONSOLE_STATE_DIR"), filepath.Join(home, ".robotelos", "dev"))
	raw, err := os.ReadFile(filepath.Join(dir, "users.json"))
	if err != nil {
		info.Error = fmt.Sprintf("no local stack found (%v): start it with `robotelos dev up`", err)
		return info
	}
	if err := json.Unmarshal(raw, &info.Users); err != nil || len(info.Users) == 0 {
		info.Users = nil
		info.Error = filepath.Join(dir, "users.json") + " is not a list of users; run `robotelos dev up` again"
	}
	return info
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// Server returns the address and the users of the server the console talks to: the local stack of
// `robotelos dev up`, or the embedded one when CONSOLE_EMBEDDED=1.
func (h *Hub) Server() ServerInfo {
	if h.embedded != nil {
		return h.embedded.info
	}
	return h.live
}
