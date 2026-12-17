// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tone(n int, v int16) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func readWAV(t *testing.T, path string) (channels int, samples []int16) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rate := binary.LittleEndian.Uint32(b[24:]); rate != 8000 {
		t.Errorf("%s: %d Hz", path, rate)
	}
	for data := b[44:]; len(data) > 0; data = data[2:] {
		samples = append(samples, int16(binary.LittleEndian.Uint16(data)))
	}
	return int(binary.LittleEndian.Uint16(b[22:])), samples
}

func TestARecordingIsPlacedByTimeOfArrival(t *testing.T) {
	zero := time.Now()
	r := newRecording(zero)
	at := func(ms int) time.Time { return zero.Add(time.Duration(ms) * time.Millisecond) }
	r.add(otherSaid, at(0), tone(160, 100))
	r.add(otherSaid, at(27), tone(160, 200)) // 7 ms late: no hole
	r.add(otherSaid, at(39), tone(160, 300))
	r.add(otherSaid, at(1000), tone(160, 400)) // a real gap
	r.add(otherHeard, at(1000), tone(160, 5000))
	r.add(userSaid, at(1000), tone(160, 32000))
	r.add(userHeard, at(20), tone(160, 7))

	dir := filepath.Join(t.TempDir(), "call-1")
	if err := r.save(dir, callReport{ID: "call-1"}); err != nil {
		t.Fatal(err)
	}
	channels, call := readWAV(t, filepath.Join(dir, "call.wav"))
	if channels != 1 || len(call) != 8160 || call[0] != 100 || call[160] != 200 || call[320] != 300 || call[480] != 0 || call[8000] != 5400 {
		t.Errorf("call.wav: %d channels, %d samples", channels, len(call))
	}
	channels, user := readWAV(t, filepath.Join(dir, "alice.wav"))
	if channels != 2 || user[2*8000] != 32000 || user[2*160+1] != 7 || user[2*160] != 0 {
		t.Errorf("alice.wav: %d channels, left is what the phone sent and right what it received", channels)
	}
	if channels, _ = readWAV(t, filepath.Join(dir, "bob.wav")); channels != 2 {
		t.Errorf("bob.wav: %d channels", channels)
	}
}

func TestARecordingEndsAtItsLimitAndTheMixClips(t *testing.T) {
	zero := time.Now()
	r := newRecording(zero)
	r.add(userSaid, zero.Add(maxRecording-10*time.Millisecond), tone(160, 1))
	r.add(userSaid, zero.Add(maxRecording), tone(160, 1))
	if n := len(r.tracks[userSaid]); n != int(maxRecording/time.Second)*phoneRate || !r.truncated {
		t.Errorf("%d samples, truncated %v", n, r.truncated)
	}
	if got := mix([]int16{30000, -30000, 1}, []int16{30000, -30000}); got[0] != 32767 || got[1] != -32768 || got[2] != 1 {
		t.Errorf("mix %v", got)
	}
}

func TestTheReportIsWrittenLast(t *testing.T) {
	r := newRecording(time.Now())
	dir := filepath.Join(t.TempDir(), "call-2")
	// A file that cannot be written: its name is taken by a directory.
	if err := os.MkdirAll(filepath.Join(dir, "bob.wav"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := r.save(dir, callReport{ID: "call-2"}); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(filepath.Join(dir, "call.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("call.json exists although a file is missing: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "bob.wav")); err != nil {
		t.Fatal(err)
	}
	if err := r.save(dir, callReport{ID: "call-2", Steps: []step{{"dialing", 3}}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "call.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got callReport
	if err := json.Unmarshal(b, &got); err != nil || got.ID != "call-2" || len(got.Files) != 3 || got.SampleRate != 8000 || !strings.Contains(string(b), `"at_ms": 3`) {
		t.Errorf("call.json %s: %v", b, err)
	}
}
