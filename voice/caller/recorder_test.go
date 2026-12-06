// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type wavFile struct {
	channels int
	rate     int
	bits     int
	samples  []int16 // interleaved
}

// readWAV parses a 16-bit PCM RIFF file and checks that its sizes are consistent.
func readWAV(t *testing.T, path string) wavFile {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" || string(b[12:16]) != "fmt " || string(b[36:40]) != "data" {
		t.Fatalf("%s: not a canonical WAV header", path)
	}
	if got := int(binary.LittleEndian.Uint32(b[4:8])); got != len(b)-8 {
		t.Fatalf("%s: RIFF size %d, want %d", path, got, len(b)-8)
	}
	n := int(binary.LittleEndian.Uint32(b[40:44]))
	if n != len(b)-44 {
		t.Fatalf("%s: data size %d, want %d", path, n, len(b)-44)
	}
	if binary.LittleEndian.Uint16(b[20:22]) != 1 {
		t.Fatalf("%s: not PCM", path)
	}
	w := wavFile{
		channels: int(binary.LittleEndian.Uint16(b[22:24])),
		rate:     int(binary.LittleEndian.Uint32(b[24:28])),
		bits:     int(binary.LittleEndian.Uint16(b[34:36])),
	}
	if byteRate := int(binary.LittleEndian.Uint32(b[28:32])); byteRate != w.rate*w.channels*2 {
		t.Fatalf("%s: byte rate %d", path, byteRate)
	}
	if align := int(binary.LittleEndian.Uint16(b[32:34])); align != w.channels*2 {
		t.Fatalf("%s: block align %d", path, align)
	}
	for i := 44; i+1 < len(b); i += 2 {
		w.samples = append(w.samples, int16(binary.LittleEndian.Uint16(b[i:])))
	}
	return w
}

func channel(w wavFile, c int) []int16 {
	var out []int16
	for i := c; i < len(w.samples); i += w.channels {
		out = append(out, w.samples[i])
	}
	return out
}

func constant(n int, v int16) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func firstNonZero(s []int16) int {
	for i, v := range s {
		if v != 0 {
			return i
		}
	}
	return -1
}

func save(t *testing.T, r *Recorder) (string, Result) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "out")
	res, err := r.SaveTo(dir)
	if err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	return dir, res
}

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func TestRecorderFormatsAndChannels(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddPerson(t0, constant(24000, 1000)) // 1 s
	r.AddAgent(t0, constant(16000, -2000)) // 1 s
	dir, res := save(t, r)

	p := readWAV(t, filepath.Join(dir, "person.wav"))
	a := readWAV(t, filepath.Join(dir, "agent.wav"))
	m := readWAV(t, filepath.Join(dir, "mix.wav"))
	if p.channels != 1 || p.rate != 24000 || p.bits != 16 || len(p.samples) != 24000 {
		t.Fatalf("person: %+v", p.channels)
	}
	if a.channels != 1 || a.rate != 16000 || a.bits != 16 || len(a.samples) != 16000 {
		t.Fatalf("agent format wrong: ch=%d rate=%d n=%d", a.channels, a.rate, len(a.samples))
	}
	if m.channels != 2 || m.rate != 16000 || m.bits != 16 || len(m.samples) != 2*16000 {
		t.Fatalf("mix format wrong: ch=%d rate=%d n=%d", m.channels, m.rate, len(m.samples))
	}
	left, right := channel(m, 0), channel(m, 1)
	if left[8000] != 1000 || right[8000] != -2000 {
		t.Fatalf("channels: left %d right %d, want person left 1000 and agent right -2000", left[8000], right[8000])
	}
	if res.Truncated || res.Duration != time.Second {
		t.Fatalf("result = %+v", res)
	}
}

func TestRecorderGapIsSilence(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddAgent(t0, constant(16000, 5))                   // 0 to 1 s
	r.AddAgent(t0.Add(2*time.Second), constant(1600, 7)) // gap 1 to 2 s
	dir, res := save(t, r)
	a := readWAV(t, filepath.Join(dir, "agent.wav"))
	if len(a.samples) != 3*16000+1600-16000 {
		t.Fatalf("length %d", len(a.samples))
	}
	for i := 16000; i < 32000; i++ {
		if a.samples[i] != 0 {
			t.Fatalf("sample %d = %d, want silence", i, a.samples[i])
		}
	}
	if a.samples[15999] != 5 || a.samples[32000] != 7 {
		t.Fatal("audio around the gap is misplaced")
	}
	if res.Duration != 2100*time.Millisecond {
		t.Fatalf("duration %v", res.Duration)
	}
}

func TestRecorderTruncates(t *testing.T) {
	r := NewRecorder(t0, 0)
	for i := range 130 {
		r.AddAgent(t0.Add(time.Duration(i)*time.Second), constant(16000, 3))
	}
	r.AddPerson(t0, constant(24000*125, 4))
	dir, res := save(t, r)
	if !res.Truncated || res.Duration != MaxRecording {
		t.Fatalf("result = %+v", res)
	}
	if n := len(readWAV(t, filepath.Join(dir, "agent.wav")).samples); n != 120*16000 {
		t.Fatalf("agent samples %d", n)
	}
	if n := len(readWAV(t, filepath.Join(dir, "person.wav")).samples); n != 120*24000 {
		t.Fatalf("person samples %d", n)
	}
	if n := len(readWAV(t, filepath.Join(dir, "mix.wav")).samples); n != 2*120*16000 {
		t.Fatalf("mix samples %d", n)
	}
}

func TestRecorderCustomCapAndChunkBeyondCap(t *testing.T) {
	r := NewRecorder(t0, 2*time.Second)
	r.AddAgent(t0.Add(5*time.Second), constant(100, 1)) // wholly beyond the cap
	dir, res := save(t, r)
	if !res.Truncated || res.Duration != 0 {
		t.Fatalf("result = %+v", res)
	}
	if n := len(readWAV(t, filepath.Join(dir, "agent.wav")).samples); n != 0 {
		t.Fatalf("agent samples %d", n)
	}
}

func TestRecorderExactlyAtCapIsNotTruncated(t *testing.T) {
	r := NewRecorder(t0, time.Second)
	r.AddAgent(t0, constant(16000, 1))
	_, res := save(t, r)
	if res.Truncated {
		t.Fatal("exactly the cap must not count as truncated")
	}
}

func TestRecorderEmpty(t *testing.T) {
	r := NewRecorder(t0, 0)
	dir, res := save(t, r)
	if res.Truncated || res.Duration != 0 {
		t.Fatalf("result = %+v", res)
	}
	for name, want := range map[string]struct{ ch, rate int }{
		"person.wav": {1, 24000}, "agent.wav": {1, 16000}, "mix.wav": {2, 16000},
	} {
		w := readWAV(t, filepath.Join(dir, name))
		if len(w.samples) != 0 || w.channels != want.ch || w.rate != want.rate {
			t.Fatalf("%s: %+v", name, w)
		}
	}
}

func TestRecorderOutOfOrderIsAppended(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddAgent(t0.Add(time.Second), constant(16000, 1)) // 1 s to 2 s
	r.AddAgent(t0, constant(8000, 2))                   // arrives late, offset 0: lands after the end
	dir, _ := save(t, r)
	a := readWAV(t, filepath.Join(dir, "agent.wav"))
	if len(a.samples) != 16000+16000+8000 {
		t.Fatalf("length %d", len(a.samples))
	}
	if a.samples[16000] != 1 || a.samples[32000] != 2 || a.samples[39999] != 2 {
		t.Fatal("late chunk was not appended in arrival order")
	}
}

func TestRecorderOverlapIsContiguous(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddAgent(t0, constant(16000, 1))
	r.AddAgent(t0.Add(500*time.Millisecond), constant(16000, 2)) // overlaps: appended
	dir, _ := save(t, r)
	a := readWAV(t, filepath.Join(dir, "agent.wav"))
	if len(a.samples) != 32000 || a.samples[15999] != 1 || a.samples[16000] != 2 {
		t.Fatalf("length %d", len(a.samples))
	}
}

func TestRecorderBeforeStartClampsToZero(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddAgent(t0.Add(-3*time.Second), constant(100, 9))
	dir, _ := save(t, r)
	a := readWAV(t, filepath.Join(dir, "agent.wav"))
	if len(a.samples) != 100 || a.samples[0] != 9 {
		t.Fatalf("samples %d", len(a.samples))
	}
}

func TestRecorderEmptyChunkIsNoOp(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddAgent(t0.Add(10*time.Second), nil)
	r.AddPerson(t0.Add(10*time.Second), []int16{})
	dir, res := save(t, r)
	if res.Duration != 0 || res.Truncated {
		t.Fatalf("result = %+v", res)
	}
	if n := len(readWAV(t, filepath.Join(dir, "agent.wav")).samples); n != 0 {
		t.Fatalf("agent samples %d", n)
	}
}

func TestRecorderConcurrentAdds(t *testing.T) {
	r := NewRecorder(t0, 0)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 50 {
				at := t0.Add(time.Duration(g*50+i) * 10 * time.Millisecond)
				r.AddPerson(at, constant(240, 1))
				r.AddAgent(at, constant(160, 1))
			}
		})
	}
	wg.Wait()
	dir, _ := save(t, r)
	if n := len(readWAV(t, filepath.Join(dir, "agent.wav")).samples); n < 400*160 {
		t.Fatalf("agent samples %d, want at least %d", n, 400*160)
	}
}

func TestRecorderMixLengthIsLongerSide(t *testing.T) {
	r := NewRecorder(t0, 0)
	r.AddPerson(t0, constant(24000*3, 1)) // 3 s
	r.AddAgent(t0, constant(16000, 1))    // 1 s
	dir, _ := save(t, r)
	if n := len(readWAV(t, filepath.Join(dir, "mix.wav")).samples); n != 2*3*16000 {
		t.Fatalf("mix samples %d", n)
	}

	r = NewRecorder(t0, 0)
	r.AddPerson(t0, constant(24000, 1))
	r.AddAgent(t0, constant(16000*4, 1))
	dir, res := save(t, r)
	if n := len(readWAV(t, filepath.Join(dir, "mix.wav")).samples); n != 2*4*16000 {
		t.Fatalf("mix samples %d", n)
	}
	if res.Duration != 4*time.Second {
		t.Fatalf("duration %v", res.Duration)
	}
}

func TestRecorderPersonResamplingKeepsAlignment(t *testing.T) {
	r := NewRecorder(t0, 0)
	// Several chunks before the burst, with odd lengths, so a per-chunk resampling would drift.
	r.AddPerson(t0, make([]int16, 1001))
	r.AddPerson(t0.Add(2*time.Second), constant(12000, 8000)) // burst of 0.5 s at t = 2 s
	dir, _ := save(t, r)
	m := readWAV(t, filepath.Join(dir, "mix.wav"))
	left := channel(m, 0)
	got := firstNonZero(left)
	if d := got - 2*16000; d < -1 || d > 1 {
		t.Fatalf("burst starts at sample %d of 16 kHz, want 32000 within one", got)
	}
	last := len(left) - 1
	for left[last] == 0 {
		last--
	}
	if d := last + 1 - (2*16000 + 8000); d < -2 || d > 2 {
		t.Fatalf("burst ends at %d, want near %d", last+1, 2*16000+8000)
	}
	p := readWAV(t, filepath.Join(dir, "person.wav"))
	if firstNonZero(p.samples) != 2*24000 {
		t.Fatalf("person burst at %d", firstNonZero(p.samples))
	}
}

func TestRecorderSaveToFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRecorder(t0, 0).SaveTo(filepath.Join(file, "sub")); err == nil {
		t.Fatal("want an error when the directory cannot be created")
	}
}

func TestRecorderOverlapNearCapIsTrimmedAndTruncated(t *testing.T) {
	r := NewRecorder(t0, time.Second)
	r.AddAgent(t0, constant(8000, 1))
	// Arrives "early", so it is appended after the first chunk; only half of it fits.
	r.AddAgent(t0, constant(16000, 2))
	dir, res := save(t, r)
	if !res.Truncated {
		t.Fatal("a chunk cut at the cap must count as truncated")
	}
	got := readWAV(t, filepath.Join(dir, "agent.wav")).samples
	if len(got) != 16000 {
		t.Fatalf("agent samples %d, want exactly the cap of 16000", len(got))
	}
	if got[7999] != 1 || got[8000] != 2 || got[15999] != 2 {
		t.Fatalf("chunks not appended in arrival order: %d %d %d", got[7999], got[8000], got[15999])
	}
}

func TestRecorderLimitAboveMaxRecordingIsClamped(t *testing.T) {
	r := NewRecorder(t0, time.Hour)
	r.AddAgent(t0, constant(16000*130, 1))
	dir, res := save(t, r)
	if !res.Truncated || res.Duration != MaxRecording {
		t.Fatalf("result = %+v", res)
	}
	if n := len(readWAV(t, filepath.Join(dir, "agent.wav")).samples); n != 120*16000 {
		t.Fatalf("agent samples %d, want the 120 s cap", n)
	}
}

func TestRecorderMixInterpolatesThePersonTrack(t *testing.T) {
	r := NewRecorder(t0, 0)
	ramp := make([]int16, 24)
	for i := range ramp {
		ramp[i] = int16(i * 30)
	}
	r.AddPerson(t0, ramp)
	dir, _ := save(t, r)
	left := channel(readWAV(t, filepath.Join(dir, "mix.wav")), 0)
	// 24 kHz to 16 kHz: output sample 1 lies half way between input samples 1 and 2.
	if left[0] != 0 || left[1] != 45 || left[2] != 90 {
		t.Fatalf("left = %v, want 0 45 90 ...", left[:3])
	}
}
