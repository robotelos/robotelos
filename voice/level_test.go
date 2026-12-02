// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func capture() (*slog.Logger, *bytes.Buffer) {
	var b bytes.Buffer
	return slog.New(slog.NewTextHandler(&b, nil)), &b
}

func TestTheMeterReportsLoudnessAndSilence(t *testing.T) {
	log, out := capture()
	now := time.Now()
	m := newMeter(now)
	m.add([]int16{0, 100, -16384}, log)
	m.add([]int16{5}, log)
	m.report(now.Add(2*time.Second), log)
	got := out.String()
	for _, want := range []string{"audio is arriving", "frames=2", "samples=4", "peak_percent=50"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
	out.Reset()
	m.report(now.Add(4*time.Second), log) // nothing arrived since: no line, and no warning, as audio was seen
	if out.Len() != 0 {
		t.Errorf("an idle interval after audio must be quiet, got %q", out.String())
	}
}

func TestTheMeterWarnsOnceWhenNoAudioEverArrives(t *testing.T) {
	log, out := capture()
	now := time.Now()
	m := newMeter(now)
	m.report(now.Add(2*time.Second), log)
	if out.Len() != 0 {
		t.Fatalf("too early to warn: %q", out.String())
	}
	m.report(now.Add(6*time.Second), log)
	m.report(now.Add(8*time.Second), log)
	if n := strings.Count(out.String(), "no audio has arrived"); n != 1 {
		t.Fatalf("want one warning, got %d:\n%s", n, out.String())
	}
}
