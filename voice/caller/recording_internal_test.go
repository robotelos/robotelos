// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

type quietGateway struct{}

func (quietGateway) Start(context.Context, gateway.StartRequest) (gateway.StartResponse, error) {
	return gateway.StartResponse{ID: "s", LiveKitURL: "ws://x", UserToken: "p"}, nil
}
func (quietGateway) Stop(context.Context, string) error { return nil }

type quietPerson struct{}

func (quietPerson) Join(context.Context, string, string) error { return nil }
func (quietPerson) Speak(context.Context, []int16) error       { return nil }
func (quietPerson) AwaitAgentSpeaking(context.Context, time.Duration) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (quietPerson) ListenForAgent(context.Context, time.Time, time.Duration) (AgentSpeech, bool, error) {
	return AgentSpeech{}, false, nil
}
func (quietPerson) AgentStretches() []AgentSpeech { return nil }
func (quietPerson) Leave() error                  { return nil }

type quietTTS struct{}

func (quietTTS) Synthesize(_ context.Context, _ string, _ voice.TTSOptions, emit func([]int16) error) error {
	return emit(make([]int16, voice.TTSRate/10))
}

func recordingCaller() *Caller {
	return &Caller{Gateway: quietGateway{}, TTS: quietTTS{}, NewPerson: func() Person { return quietPerson{} }, RecordingAllowed: true}
}

func recordedCall(t *testing.T, c *Caller) *Call {
	t.Helper()
	k, err := c.Start(t.Context(), StartRequest{ConversationID: "c", RobotelosToken: "t", Record: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Say(t.Context(), "hi", "", 0); err != nil {
		t.Fatal(err)
	}
	return k
}

func TestASaveFailureDoesNotFailTheHangupAndLeavesNoFiles(t *testing.T) {
	c := recordingCaller()
	t.Cleanup(func() { c.Close(context.Background()) })
	// A regular file where the directory of the process belongs: the directory of the call cannot be created.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.recRoot = blocker
	k := recordedCall(t, c)
	if err := k.Hangup(t.Context()); err != nil {
		t.Fatalf("Hangup = %v, want nil: a recording that cannot be saved must not fail the hang-up", err)
	}
	info, ok := c.recordingInfo(k.ID)
	if !ok || info.Error == "" || len(info.Tracks) != 0 {
		t.Fatalf("info = %+v, %v; want the error and no tracks", info, ok)
	}
	if _, err := os.Stat(filepath.Join(blocker, k.ID)); err == nil {
		t.Error("partial files were left")
	}
}

func TestAPartialSaveIsRemoved(t *testing.T) {
	c := recordingCaller()
	t.Cleanup(func() { c.Close(context.Background()) })
	k := recordedCall(t, c)
	root, err := c.recordingRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, k.ID)
	// quietPerson has no sink, so person.wav is written first; a directory where timeline.json goes then makes the save fail late.
	if err := os.MkdirAll(filepath.Join(dir, "timeline.json", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := k.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	info, ok := c.recordingInfo(k.ID)
	if !ok || info.Error == "" || len(info.Tracks) != 0 {
		t.Fatalf("info = %+v, %v", info, ok)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the directory of the failed recording is still there")
	}
}

func TestCloseRemovesTheProcessDirectoryAndAnotherCallerGetsItsOwn(t *testing.T) {
	a, b := recordingCaller(), recordingCaller()
	ka, kb := recordedCall(t, a), recordedCall(t, b)
	if err := ka.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := kb.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	ra, rb := a.recRoot, b.recRoot
	if ra == "" || rb == "" || ra == rb {
		t.Fatalf("directories %q and %q must exist and differ", ra, rb)
	}
	if fi, err := os.Stat(filepath.Join(ra, ka.ID)); err != nil || !fi.IsDir() {
		t.Fatalf("the call directory of a is missing: %v", err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Errorf("call directory mode %v, want 0700", fi.Mode().Perm())
	}
	a.Close(t.Context())
	if _, err := os.Stat(ra); !os.IsNotExist(err) {
		t.Errorf("Close left %s: %v", ra, err)
	}
	if _, err := os.Stat(rb); err != nil {
		t.Errorf("closing a removed the directory of b: %v", err)
	}
	b.Close(t.Context())
	if _, err := os.Stat(rb); !os.IsNotExist(err) {
		t.Errorf("Close left %s", rb)
	}
	if !strings.HasPrefix(filepath.Base(ra), "voice-caller-recording-") {
		t.Errorf("directory name %q", ra)
	}
}

func TestNoDirectoryIsMadeUntilACallIsRecorded(t *testing.T) {
	c := recordingCaller()
	k, err := c.Start(t.Context(), StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.recRoot != "" {
		t.Errorf("a directory %q was made for a call that was not recorded", c.recRoot)
	}
}
