// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command voice-fakeinference is a fake of LiveKit Inference for speech, for local runs of the
// end to end suite without a LiveKit Cloud project: the voice gateway and the voice caller both
// point their ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL at it. The recognizer hears, verbatim and once, what the caller
// announces at POST /_script; the synthesizer returns a tone whose length follows the text.
// It is a test double: it checks the JWT like the real gateway, and nothing it says is speech.
//
//	LISTEN                 address (default 127.0.0.1:8092)
//	LIVEKIT_API_SECRET     the secret the tokens are signed with (required)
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

	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("voice-fakeinference failed", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	secret := os.Getenv("LIVEKIT_API_SECRET")
	if secret == "" {
		return errors.New("LIVEKIT_API_SECRET is required")
	}
	addr := os.Getenv("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8092"
	}
	srv := &http.Server{Addr: addr, Handler: inferencetest.NewServer(secret).Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("fake inference listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("voice-fakeinference: serve: %w", err)
	}
	return nil
}
