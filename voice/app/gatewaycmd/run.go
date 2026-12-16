// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

// Package gatewaycmd is the logic of the voice-gateway command (main: cmd/voice-gateway). The voice gateway is
// a control API that starts a voice session for
// a Robotelos conversation, joins a LiveKit room as the agent and carries speech between the
// room and the conversation. Speech recognition and synthesis go through LiveKit Inference.
//
// Configuration is by environment, never by file:
//
//	LIVEKIT_URL, LIVEKIT_API_KEY, LIVEKIT_API_SECRET   the LiveKit project (LiveKit's own names)
//	ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL                 what a browser uses to reach LiveKit (default LIVEKIT_URL)
//	ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL              the inference gateway (default: LiveKit Cloud's)
//	ROBOTELOS_URL                                      the Robotelos server, for example http://host.docker.internal:8787
//	ROBOTELOS_TRANSPORT                                ws, grpc or sse, to use exactly that transport at ROBOTELOS_URL (default: discover)
//	ROBOTELOS_VOICE_LISTEN                             address of the control API (default 127.0.0.1:8090; ":8090" inside the container)
//	ROBOTELOS_VOICE_GATEWAY_TOKEN                      shared secret callers present as a bearer token (required unless
//	                                                   ROBOTELOS_VOICE_GATEWAY_INSECURE)
//	ROBOTELOS_VOICE_GATEWAY_INSECURE                   true, 1, t or TRUE: no token, for a closed local experiment only (no loopback
//	                                                   check); default false; a value strconv.ParseBool refuses, such as yes, stops
//	                                                   the start (exit 2)
//	ROBOTELOS_ALLOWED_URLS                             comma separated Robotelos addresses a request may name in robotelos_url (default: none)
//	ROBOTELOS_VOICE_PROVIDER                           livekit-inference (default) or speaches, the local provider
//	                                                   (ROBOTELOS_VOICE_SPEACHES_URL, ROBOTELOS_VOICE_SPEACHES_API_KEY, see package provider)
//	ROBOTELOS_VOICE_STT_MODEL, ROBOTELOS_VOICE_STT_LANGUAGE, ROBOTELOS_VOICE_TTS_MODEL, ROBOTELOS_VOICE_TTS_VOICE
//	                                                   defaults of the provider (deepgram/nova-3, cartesia/sonic-2, or the Speaches models)
//	ROBOTELOS_VOICE_QUIET_MS                           silence that ends a turn (default 900; a value that is not a positive
//	                                                   whole number is ignored)
//	ROBOTELOS_VOICE_BARGE_IN                           on or off (default): hold the agent's speech so that it can be interrupted
//	VOICE_USAGE_DATABASE_URL                           the data database as robotelos_voice (insert only): finished calls of an
//	                                                   account are recorded as voice minutes (needs ROBOTELOS_VOICE_GATEWAY_TOKEN)
//	VOICE_ENVIRONMENT                                  dev, stg or prod: the environment named on each recorded call
//
// The names before issue #483 (GATEWAY_TOKEN, GATEWAY_INSECURE, LISTEN, QUIET_MS, BARGE_IN, VOICE_PROVIDER, STT_MODEL,
// STT_LANGUAGE, TTS_MODEL, TTS_VOICE, SPEACHES_URL, SPEACHES_API_KEY, LIVEKIT_PUBLIC_URL, LIVEKIT_INFERENCE_URL) have no
// alias: one still set stops the start and the message names its new name (ADR 0047, decision 5).
//
// An error in this configuration exits 2 (ADR 0045, decision 5); a failure after it, such as
// ROBOTELOS_VOICE_LISTEN in use, exits 1.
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
	go func() {
		<-ctx.Done()
		g.Close()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("voice gateway listening", "addr", srv.Addr, "livekit", lkURL, "robotelos", robotelosURL, "barge_in", bargeIn)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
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
