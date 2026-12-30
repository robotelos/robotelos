// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"testing"
)

const (
	wantRate    = 8000
	wantSeconds = 5
	frame       = 160 // 20 ms
)

func TestRunRejectsArgumentCount(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for name, args := range map[string][]string{
		"none": nil,
		"two":  {filepath.Join(dir, "a.sln"), filepath.Join(dir, "b.sln")},
	} {
		if err := run(args); err == nil {
			t.Errorf("%s arguments: no error", name)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("files created: %v", entries)
	}
}

func TestRunWritesTone(t *testing.T) {
	s := writeTone(t)

	if s[0] != 0 {
		t.Errorf("sample 0 = %d, want 0", s[0])
	}
	// 400 Hz at 8 kHz has a period of 20 samples.
	for i := 0; i+20 < len(s); i++ {
		if s[i] != s[i+20] {
			t.Fatalf("sample %d = %d, sample %d = %d, want equal", i, s[i], i+20, s[i+20])
		}
	}
	peak := 0
	for _, v := range s {
		peak = max(peak, int(v), -int(v))
	}
	if peak < 1399 || peak > 1401 {
		t.Errorf("peak = %d, want 1400 +/- 1", peak)
	}
	tone := magnitude(t, s[:frame], 400)
	// The marker tones of voice/mediatest.
	for _, hz := range []float64{350, 550, 900} {
		if other := magnitude(t, s[:frame], hz); tone < 100*other {
			t.Errorf("magnitude at 400 Hz = %.1f, at %.0f Hz = %.1f, want at least 100 times", tone, hz, other)
		}
	}
}

func TestRunReportsWriteError(t *testing.T) {
	err := run([]string{filepath.Join(t.TempDir(), "missing", "tone.sln")})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want fs.ErrNotExist", err)
	}
}

// writeTone runs the command and returns the samples of the file it wrote.
func writeTone(t *testing.T) []int16 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tone.sln")
	if err := run([]string{path}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 * wantRate * wantSeconds; len(raw) != want {
		t.Fatalf("size = %d bytes, want %d", len(raw), want)
	}
	s := make([]int16, len(raw)/2)
	for i := range s {
		s[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
	}
	return s
}

// magnitude is that of the single DFT bin at hz.
func magnitude(t *testing.T, s []int16, hz float64) float64 {
	t.Helper()
	var sum complex128
	for i, v := range s {
		sum += complex(float64(v), 0) * cmplx.Rect(1, -2*math.Pi*hz*float64(i)/wantRate)
	}
	return cmplx.Abs(sum)
}
