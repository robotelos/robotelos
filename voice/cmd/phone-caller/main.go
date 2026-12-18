// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command phone-caller runs the spoken calls of the end to end suite as phone calls over an IMS core (issue #652). It serves the
// same API as voice-caller, for robotelos-e2e with --channel voice, but the user and a second person call a room on Asterisk with two SIP
// phones, and the assistant joins them there. Package phonelab says what this lab is and what it is not.
//
// Configuration is by environment:
//
//	ROBOTELOS_PHONE_FILE             JSON file with the proxy, the room and the two registered phones (phonelab.File)
//	ROBOTELOS_PHONE_ARI              Asterisk's REST interface with its /ari prefix; plain http only to this machine
//	ROBOTELOS_PHONE_ARI_USER, ROBOTELOS_PHONE_ARI_PASSWORD
//	ROBOTELOS_PHONE_SPEACHES_URL     the Speaches server, ending in /v1
//	ROBOTELOS_PHONE_MEDIA_TIMEOUT    optional Go duration (30s): a phone ends its call when the room sent no audio for so long,
//	                                 counted from the answer; unset, empty or 0 is off
//	ROBOTELOS_PHONE_VOICE            the user's voice when a request names none (default af_bella)
//	ROBOTELOS_PHONE_ASSISTANT_VOICE  default bf_emma
//	ROBOTELOS_PHONE_RECORDINGS       directory; each call gets one in it, complete when it has a call.json
//	ROBOTELOS_PHONE_ALLOWED_URL      comma separated Robotelos addresses that a request may name; the person's token goes there
//	ROBOTELOS_PHONE_LISTEN           default 127.0.0.1:8095
//	ROBOTELOS_PHONE_TOKEN            bearer token that callers of the API present
//	ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER
//	                                 for a proof only, such as 15s: this long after the assistant came in, the authority that renews its
//	                                 permission stops answering, and the assistant has to leave by itself (default: never)
//
// All without a default are required. An error in them exits 2, a later failure 1.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/envconfig"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/phonelab"
	"github.com/robotelos/robotelos/voice/speaches"
)

// stasisApp is where the dialplan of the lab's Asterisk sends everybody who calls.
const stasisApp = "robotelos-lab"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Getenv, log)
	stop()
	if err != nil {
		log.Error("phone-caller failed", "error", err)
	}
	os.Exit(envconfig.ExitStatus(err))
}

// run serves until ctx ends.
func run(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	srv, hangUp, err := configure(ctx, getenv, log)
	if err != nil {
		return err
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		hangUp(shutdown)
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("phone caller listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("phone-caller: serve: %w", err)
	}
	<-stopped // the call is down and its files are written
	return nil
}

// configure builds the service from the environment. hangUp ends the calls that are under way. ctx is the context of the process.
func configure(ctx context.Context, getenv func(string) string, log *slog.Logger) (srv *http.Server, hangUp func(context.Context), err error) {
	or := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	for _, name := range []string{
		"ROBOTELOS_PHONE_FILE", "ROBOTELOS_PHONE_ARI", "ROBOTELOS_PHONE_ARI_USER", "ROBOTELOS_PHONE_ARI_PASSWORD", "ROBOTELOS_PHONE_SPEACHES_URL",
		"ROBOTELOS_PHONE_RECORDINGS", "ROBOTELOS_PHONE_ALLOWED_URL", "ROBOTELOS_PHONE_TOKEN",
	} {
		if getenv(name) == "" {
			return nil, nil, envconfig.Errorf("%s is required", name)
		}
	}
	data, err := os.ReadFile(getenv("ROBOTELOS_PHONE_FILE"))
	if err != nil {
		return nil, nil, envconfig.Errorf("ROBOTELOS_PHONE_FILE: %w", err)
	}
	phones, err := phonelab.ParseFile(data)
	if err != nil {
		return nil, nil, envconfig.Errorf("ROBOTELOS_PHONE_FILE: %w", err)
	}
	var authorityStopsAfter time.Duration
	if v := getenv("ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER"); v != "" {
		if authorityStopsAfter, err = time.ParseDuration(v); err != nil || authorityStopsAfter <= 0 {
			return nil, nil, envconfig.Errorf("ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER: %q is no time above zero, such as 15s", v)
		}
	}
	newRoom := func() (phonelab.Room, error) {
		return phonelab.NewRoom(phonelab.RoomConfig{
			Endpoint: getenv("ROBOTELOS_PHONE_ARI"), User: getenv("ROBOTELOS_PHONE_ARI_USER"), Password: getenv("ROBOTELOS_PHONE_ARI_PASSWORD"),
			App: stasisApp, RTPHost: phones.User.Address.Addr(),
		})
	}
	if _, err := newRoom(); err != nil {
		return nil, nil, envconfig.Errorf("ROBOTELOS_PHONE_ARI: %w", err)
	}

	mediaTimeout, err := parseMediaTimeout(getenv("ROBOTELOS_PHONE_MEDIA_TIMEOUT"))
	if err != nil {
		return nil, nil, err
	}
	effective := "off"
	if mediaTimeout > 0 {
		effective = mediaTimeout.String()
	}
	log.Info("phone caller: media timeout", "media_timeout", effective)
	speech := speaches.Client{BaseURL: getenv("ROBOTELOS_PHONE_SPEACHES_URL"), HTTP: &http.Client{Timeout: time.Minute}}
	assistantVoice := voice.TTSOptions{Model: speaches.DefaultTTSModel, Voice: or("ROBOTELOS_PHONE_ASSISTANT_VOICE", "bf_emma")}
	userVoice := voice.TTSOptions{Model: speaches.DefaultTTSModel, Voice: or("ROBOTELOS_PHONE_VOICE", "af_bella")}
	lab := phonelab.NewLab(ctx, phonelab.Config{
		Phones: phones, AllowedURLs: strings.Split(strings.ReplaceAll(getenv("ROBOTELOS_PHONE_ALLOWED_URL"), " ", ""), ","),
		Recordings: getenv("ROBOTELOS_PHONE_RECORDINGS"), UserVoice: userVoice.Voice, AssistantVoice: assistantVoice.Voice,
		STTModel: speaches.DefaultSTTModel, TTSModel: speaches.DefaultTTSModel, TTS: speech,
		Assistant:        phonelab.NewAssistant(speech, speech, voice.STTOptions{Model: speaches.DefaultSTTModel}, assistantVoice, log),
		NewRoom:          newRoom,
		NewPhone:         func(c phonelab.PhoneConfig) phonelab.Telephone { return phonelab.NewPhone(c) },
		OpenConversation: openConversation,
		MediaTimeout:     mediaTimeout,
		Log:              log,

		AuthorityStopsAfter: authorityStopsAfter,
	})
	c := &caller.Caller{Gateway: lab, TTS: speech, TTSOptions: userVoice, NewPerson: lab.NewPerson}
	srv = &http.Server{Addr: or("ROBOTELOS_PHONE_LISTEN", "127.0.0.1:8095"), Handler: c.Handler(getenv("ROBOTELOS_PHONE_TOKEN")), ReadHeaderTimeout: 10 * time.Second}
	return srv, func(ctx context.Context) { c.Close(ctx); lab.Close(ctx) }, nil
}

// parseMediaTimeout reads ROBOTELOS_PHONE_MEDIA_TIMEOUT: empty or "0" is off, otherwise a Go duration that is not negative.
func parseMediaTimeout(value string) (time.Duration, error) {
	if value == "" || value == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, envconfig.Errorf("ROBOTELOS_PHONE_MEDIA_TIMEOUT must be a Go duration with a unit, such as 30s, or 0 for off: %w", err)
	}
	if d < 0 {
		return 0, envconfig.Errorf("ROBOTELOS_PHONE_MEDIA_TIMEOUT must not be negative: %s", value)
	}
	return d, nil
}

// openConversation connects as the person of the request, with the client kind of the voice gateway.
func openConversation(ctx context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
	capabilities := gateway.ClientCapabilities()
	c, err := robotelos.Connect(ctx, robotelos.Options{
		Transport: r.RobotelosTransport, URL: r.RobotelosURL, Token: r.RobotelosToken, ClientName: "phone-caller", Kind: gateway.ClientKind, Capabilities: &capabilities,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("connect to the Robotelos server: %w", err)
	}
	conversation, err := c.Open(ctx, r.ConversationID)
	if err != nil {
		_ = c.Close()
		return nil, nil, fmt.Errorf("open the conversation: %w", err)
	}
	return conversation, c, nil
}
