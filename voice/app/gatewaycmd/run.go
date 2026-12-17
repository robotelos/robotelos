// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package gatewaycmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/callusage"
	"github.com/robotelos/robotelos/voice/envconfig"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/livekit"
	"github.com/robotelos/robotelos/voice/provider"
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// Run serves the gateway until SIGINT or SIGTERM, configured by the environment. An error in the configuration, found
// before the gateway listens, is an envconfig.Error (exit status 2); envconfig.ExitStatus maps the result.
func Run(log *slog.Logger) error {
	// First, before any other setting is read: an old name still set stops the start (ADR 0047, decision 5, issue #483).
	if err := envconfig.RefuseRenamed(os.Getenv, envconfig.GatewayRenames()); err != nil {
		return err
	}
	lkURL, key, secret, robotelosURL := os.Getenv("LIVEKIT_URL"), os.Getenv("LIVEKIT_API_KEY"), os.Getenv("LIVEKIT_API_SECRET"), os.Getenv("ROBOTELOS_URL")
	// The insecure switch is parsed first and whether or not a token is set (ADR 0047, decision 1).
	token, err := envconfig.TokenOrInsecure(os.Getenv, "ROBOTELOS_VOICE_GATEWAY_TOKEN", "ROBOTELOS_VOICE_GATEWAY_INSECURE", "the control API starts calls and hands out room tokens")
	if err != nil {
		return err
	}
	for name, v := range map[string]string{"LIVEKIT_URL": lkURL, "LIVEKIT_API_KEY": key, "LIVEKIT_API_SECRET": secret} {
		if v == "" {
			return envconfig.Errorf("%s is required", name)
		}
	}
	quiet := voice.DefaultQuiet
	if ms, err := strconv.Atoi(os.Getenv("ROBOTELOS_VOICE_QUIET_MS")); err == nil && ms > 0 {
		quiet = time.Duration(ms) * time.Millisecond
	}
	bargeIn, err := gateway.ParseBargeIn(os.Getenv("ROBOTELOS_VOICE_BARGE_IN"))
	if err != nil {
		return envconfig.Wrap(err)
	}
	recorder, closeUsage, err := callusage.Connect(context.Background(), os.Getenv("VOICE_USAGE_DATABASE_URL"), token)
	if err != nil {
		// Connect does not reach the database; every error it returns is a configuration error (exit status 2).
		return envconfig.Wrap(err)
	}
	defer closeUsage()
	allowed := splitList(os.Getenv("ROBOTELOS_ALLOWED_URLS"))
	sp, err := provider.FromEnv(os.Getenv, key, secret)
	if err != nil {
		return envconfig.Wrap(err)
	}
	g := gateway.New(gateway.Config{
		LiveKitURL: lkURL, PublicLiveKitURL: env("ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL", lkURL), APIKey: key, APISecret: secret,
		STT: sp.STT, TTS: sp.TTS, Quiet: quiet, Log: log, BargeIn: bargeIn,
		APIToken:          token,
		CallRecorder:      recorder,
		Environment:       os.Getenv("VOICE_ENVIRONMENT"),
		AllowRobotelosURL: func(u string) bool { return gateway.URLAllowed(u, allowed) },
		STTOptions:        sp.STTOptions,
		TTSOptions:        sp.TTSOptions,
		NewTransport: func(room string) voice.Transport {
			return livekit.New(livekit.Config{URL: lkURL, APIKey: key, APISecret: secret, Room: room, Identity: "robotelos-agent"})
		},
		DialUpstream: func(ctx context.Context, r gateway.StartRequest) (transport.Conn, error) {
			url, tr, err := robotelosTarget(robotelosURL, os.Getenv("ROBOTELOS_TRANSPORT"), r)
			if err != nil {
				return nil, err
			}
			if tr, err = gateway.UpstreamTransport(url, tr); err != nil {
				return nil, err
			}
			conn, err := dial.Conn(ctx, dial.Options{Transport: tr, URL: url, Token: r.RobotelosToken})
			if err != nil {
				return nil, fmt.Errorf("dial the Robotelos server for the customer's lane: %w", err)
			}
			return conn, nil
		},
		OpenConversation: func(ctx context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			url, tr, err := robotelosTarget(robotelosURL, os.Getenv("ROBOTELOS_TRANSPORT"), r)
			if err != nil {
				return nil, nil, err
			}
			c, err := robotelos.Connect(ctx, robotelos.Options{Transport: tr, URL: url, Token: r.RobotelosToken, ClientName: "voice-gateway", Kind: gateway.ClientKind, Capabilities: capsPtr()})
			if err != nil {
				return nil, nil, err
			}
			conv, err := c.Open(ctx, r.ConversationID)
			if err != nil {
				_ = c.Close()
				return nil, nil, err
			}
			return conv, c, nil
		},
	})
	srv := &http.Server{Addr: env("ROBOTELOS_VOICE_LISTEN", "127.0.0.1:8090"), Handler: g.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("voice gateway listening", "addr", srv.Addr, "livekit", lkURL, "robotelos", robotelosURL, "barge_in", bargeIn)
	return serve(ctx, srv, g.Close, 10*time.Second)
}

func capsPtr() *protocol.ClientCapabilities {
	c := gateway.ClientCapabilities()
	return &c
}

// robotelosTarget is where the person's conversation lives: the request's own address when it names one
// (the gateway checked that it is allowed), else the gateway's configuration.
func robotelosTarget(defURL, defTransport string, r gateway.StartRequest) (url, tr string, err error) {
	url, tr = defURL, defTransport
	if r.RobotelosURL != "" {
		url, tr = r.RobotelosURL, r.RobotelosTransport
	}
	if url == "" {
		return "", "", errors.New("no Robotelos server address: set ROBOTELOS_URL or pass robotelos_url in the request")
	}
	return url, tr, nil
}

// splitList splits a comma separated list and drops empty entries.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
