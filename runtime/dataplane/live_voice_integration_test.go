//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// TestLiveGoalSpecsOverTextAndVoice uses one corpus and one real-model data plane.
// Both channels share the protocol client, scenario driver and assertions.
func TestLiveGoalSpecsOverTextAndVoice(t *testing.T) {
	if os.Getenv("ROBOTELOS_E2E_LIVE_VOICE") != "1" {
		t.Skip("set ROBOTELOS_E2E_LIVE_VOICE=1 to run paired text and voice acceptance")
	}
	modelEnv, label, ok := liveModels(os.Getenv)
	if !ok {
		t.Fatal("configure Ollama or Azure for the live interpreter, planner and narrator")
	}
	for _, name := range []string{
		"LIVEKIT_URL", "LIVEKIT_API_KEY", "LIVEKIT_API_SECRET",
		"ROBOTELOS_E2E_VOICE_GATEWAY_BIN", "ROBOTELOS_E2E_VOICE_CALLER_BIN",
		"ROBOTELOS_E2E_SPEACHES_URL",
	} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s is required for paired live acceptance", name)
		}
	}
	t.Logf("both channels use the %s", label)
	specs := loadGoalSpecs(t, evals.ProfileLive)
	st := newStackWith(t, modelEnv)
	defer stopGoalStack(t, st)
	target := goalTarget(st)
	voice := startLiveVoice(t, target)
	options := liveOptions()
	reportBase := os.Getenv("ROBOTELOS_E2E_REPORT")
	for _, channel := range []string{"text", "voice"} {
		t.Run(channel, func(t *testing.T) {
			o := options
			o.ChannelName = channel
			if channel == "voice" {
				o.Channel = voice
				o.RequireSpokenReply = true
			}
			r := e2e.Run(t.Context(), target, specs, o)
			logLiveReport(t, r)
			if reportBase != "" {
				writeLiveReport(t, r, reportBase+"."+channel+".json")
			}
		})
	}
}

func startLiveVoice(t *testing.T, target e2e.Target) *e2e.HTTPChannel {
	t.Helper()
	gatewayAddr, callerAddr := freeAddr(t), freeAddr(t)
	gatewayToken, callerToken := rand.Text(), rand.Text()
	// Use the binaries' real inference endpoint and clear any overrides from a mock chain.
	// The old names of issue #483 stop the gateway (and the provider's the caller); a developer shell may export LISTEN or
	// GATEWAY_TOKEN for the caller, so each child clears the old names it refuses (empty is unset).
	startVoiceProcess(t, "ROBOTELOS_E2E_VOICE_GATEWAY_BIN", "ROBOTELOS_VOICE_LISTEN", gatewayAddr,
		"GATEWAY_TOKEN=", "GATEWAY_INSECURE=", "LISTEN=", "QUIET_MS=", "BARGE_IN=", "LIVEKIT_PUBLIC_URL=",
		"VOICE_PROVIDER=", "STT_MODEL=", "STT_LANGUAGE=", "TTS_MODEL=", "TTS_VOICE=", "SPEACHES_URL=", "SPEACHES_API_KEY=", "LIVEKIT_INFERENCE_URL=",
		"ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL=", "ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL=",
		"ROBOTELOS_URL=", "ROBOTELOS_TRANSPORT=ws", "ROBOTELOS_ALLOWED_URLS="+target.URL,
		"ROBOTELOS_VOICE_GATEWAY_TOKEN="+gatewayToken,
		"ROBOTELOS_VOICE_PROVIDER=speaches", "ROBOTELOS_VOICE_SPEACHES_URL="+os.Getenv("ROBOTELOS_E2E_SPEACHES_URL"),
		"ROBOTELOS_VOICE_STT_MODEL="+os.Getenv("ROBOTELOS_E2E_STT_MODEL"), "ROBOTELOS_VOICE_TTS_MODEL="+os.Getenv("ROBOTELOS_E2E_TTS_MODEL"))
	startVoiceProcess(t, "ROBOTELOS_E2E_VOICE_CALLER_BIN", "LISTEN", callerAddr,
		"VOICE_PROVIDER=", "STT_MODEL=", "STT_LANGUAGE=", "TTS_MODEL=", "TTS_VOICE=", "SPEACHES_URL=", "SPEACHES_API_KEY=", "LIVEKIT_INFERENCE_URL=",
		"ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL=", "CALLER_SCRIPT_URL=",
		"GATEWAY_URL=http://"+gatewayAddr, "GATEWAY_TOKEN="+gatewayToken, "CALLER_TOKEN="+callerToken,
		"ROBOTELOS_VOICE_PROVIDER=speaches", "ROBOTELOS_VOICE_SPEACHES_URL="+os.Getenv("ROBOTELOS_E2E_SPEACHES_URL"),
		"ROBOTELOS_VOICE_TTS_MODEL="+os.Getenv("ROBOTELOS_E2E_TTS_MODEL"))
	return &e2e.HTTPChannel{
		BaseURL: "http://" + callerAddr, Token: callerToken,
		RobotelosToken: target.Token, RobotelosURL: target.URL, RobotelosTransport: target.Transport,
		Language: "en", ListenFor: 15 * time.Second,
	}
}

// startVoiceProcess starts the binary named by envName and sets its listen address under listenVar: the gateway reads
// ROBOTELOS_VOICE_LISTEN, the caller LISTEN.
func startVoiceProcess(t *testing.T, envName, listenVar, addr string, env ...string) {
	t.Helper()
	path := os.Getenv(envName)
	if !filepath.IsAbs(path) {
		t.Fatalf("%s must name an absolute path to a locally built binary", envName)
	}
	cmd := exec.CommandContext(t.Context(), path)
	cmd.Env = append(os.Environ(), env...)
	cmd.Env = append(cmd.Env, listenVar+"="+addr)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", envName, err)
	}
	t.Cleanup(func() { _ = cmd.Wait() })
	waitFor(t, "http://"+addr+"/healthz")
}
