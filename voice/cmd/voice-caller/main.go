// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

// Command voice-caller is a simulated person on a call, for the end to end suite: robotelos-e2e
// with --channel voice asks it to start a call for a conversation, to speak what a scenario
// says and to hang up. It asks the voice gateway for the session, joins the room, and speaks
// with LiveKit Inference or, with VOICE_PROVIDER=speaches, a local Speaches server (speech synthesis).
//
// Configuration is by environment, never by file:
//
//	LIVEKIT_API_KEY, LIVEKIT_API_SECRET   the LiveKit project (for Inference)
//	LIVEKIT_INFERENCE_URL                 the inference gateway (default: LiveKit Cloud's)
//	GATEWAY_URL, GATEWAY_TOKEN            the voice gateway's control API and its token
//	LISTEN                                address of the caller's API (default 127.0.0.1:8091)
//	CALLER_TOKEN                          bearer token callers of this API present (required unless CALLER_INSECURE)
//	CALLER_INSECURE                       true, 1, t or TRUE: no CALLER_TOKEN, for a closed local experiment only (no loopback check);
//	                                      default false; a value strconv.ParseBool refuses, such as yes, stops the start (exit 2)
//	VOICE_PROVIDER, SPEACHES_URL          the speech provider, as for the gateway (package provider)
//	TTS_MODEL, TTS_VOICE                  defaults of the provider
//	CALLER_RECORDING                      "on" allows a start request to record its call (default off; any other value but "off" is an error)
//	CALLER_SCRIPT_URL                     with a fake recognizer (voice-fakeinference): its script endpoint, for example http://fake:8092/_script
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/envconfig"
	"github.com/robotelos/robotelos/voice/livekit"
	"github.com/robotelos/robotelos/voice/provider"
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	err := run(log)
	if err != nil {
		log.Error("voice-caller failed", "error", err)
	}
	// 2 for an error in the configuration, found before the caller listens; 1 for a failure after that (ADR 0045, decision 5).
	os.Exit(envconfig.ExitStatus(err))
}

func run(log *slog.Logger) error {
	key, secret, gw := os.Getenv("LIVEKIT_API_KEY"), os.Getenv("LIVEKIT_API_SECRET"), os.Getenv("GATEWAY_URL")
	// The insecure switch is parsed first and whether or not a token is set (ADR 0047, decision 1).
	token, err := envconfig.TokenOrInsecure(os.Getenv, "CALLER_TOKEN", "CALLER_INSECURE", "the API starts calls into the system under test")
	if err != nil {
		return err
	}
	for name, v := range map[string]string{"LIVEKIT_API_KEY": key, "LIVEKIT_API_SECRET": secret, "GATEWAY_URL": gw} {
		if v == "" {
			return envconfig.Errorf("%s is required", name)
		}
	}
	sp, err := provider.FromEnv(os.Getenv, key, secret)
	if err != nil {
		return envconfig.Wrap(err)
	}
	recording, err := caller.ParseRecordingSwitch(os.Getenv("CALLER_RECORDING"))
	if err != nil {
		return envconfig.Wrap(err)
	}
	tts := sp.TTS
	if script := os.Getenv("CALLER_SCRIPT_URL"); script != "" {
		tts = caller.ScriptedTTS{Inner: tts, ScriptURL: script}
	}
	c := &caller.Caller{
		Gateway:          &caller.HTTPGateway{BaseURL: gw, Token: os.Getenv("GATEWAY_TOKEN")},
		TTS:              tts,
		TTSOptions:       sp.TTSOptions,
		NewPerson:        func() caller.Person { return livekit.NewPerson() },
		RecordingAllowed: recording,
	}
	srv := &http.Server{Addr: env("LISTEN", "127.0.0.1:8091"), Handler: c.Handler(token), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		c.Close(shutdown)
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("voice caller listening", "addr", srv.Addr, "gateway", gw)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("voice-caller: serve: %w", err)
	}
	return nil
}
