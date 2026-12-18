// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	packet "github.com/pion/rtp"

	"github.com/robotelos/robotelos/voice/rtp"
)

// echo answers each audio packet of a phone with a silent frame of its own, so that the phones keep receiving media, until silent is
// set. It ends when the socket of the far end is closed.
func echo(f *farEnd, silent *atomic.Bool) {
	buf := make([]byte, 2048)
	payload := make([]byte, 160)
	for i := range payload {
		payload[i] = rtp.EncodePCMU(0)
	}
	type stream struct{ seq uint16 }
	streams := map[netip.AddrPort]*stream{}
	for {
		_, from, err := f.media.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || silent.Load() {
			continue
		}
		s := streams[from]
		if s == nil {
			s = &stream{}
			streams[from] = s
		}
		s.seq++
		pkt := packet.Packet{Payload: payload}
		pkt.Version, pkt.SequenceNumber, pkt.Timestamp, pkt.SSRC = 2, s.seq, uint32(s.seq)*160, 9
		if data, err := pkt.Marshal(); err == nil {
			_, _ = f.media.WriteToUDPAddrPort(data, from)
		}
	}
}

// phoneLab is a lab whose two phones are real ones that call f, with the media limit set.
func phoneLab(t *testing.T, w *world, f *farEnd, limit time.Duration) *Lab {
	t.Helper()
	lab, _ := testLab(t, w)
	lab.cfg.MediaTimeout = limit
	line := func(who string) Line {
		return Line{Identity: "sip:" + who + "@ims.example", Address: netip.MustParseAddrPort("127.0.0.1:0")}
	}
	lab.cfg.Phones = File{Proxy: f.sip.LocalAddr().(*net.UDPAddr).AddrPort(), Room: "sip:room@ims.example", User: line("user"), Other: line("other")}
	lab.cfg.NewPhone = func(c PhoneConfig) Telephone {
		w.mu.Lock()
		w.phones[c.Line.Identity] = c
		w.mu.Unlock()
		return NewPhone(c)
	}
	t.Cleanup(func() { lab.Close(t.Context()) })
	return lab
}

func TestTheMediaLimitReachesEveryPhone(t *testing.T) {
	w := &world{}
	f := newFarEnd(t, "")
	var silent atomic.Bool
	go echo(f, &silent)
	const limit = 300 * time.Millisecond
	lab := phoneLab(t, w, f, limit)
	began := time.Now()
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatalf("a call with media survives its setup: %v", err)
	}
	if took := time.Since(began); took < limit {
		t.Fatalf("the setup took %v, not longer than the limit of %v: the test proves nothing", took, limit)
	}
	w.mu.Lock()
	for who, c := range w.phones {
		if c.MediaTimeout != limit {
			t.Errorf("the phone %s has the limit %v, want %v", who, c.MediaTimeout, limit)
		}
	}
	n := len(w.phones)
	w.mu.Unlock()
	if n != 2 {
		t.Errorf("%d phones, want 2", n)
	}
	if byes := f.count("BYE"); byes != 0 {
		t.Errorf("%d BYE while media flowed", byes)
	}
	if err := lab.Stop(t.Context(), s.ID); err != nil {
		t.Errorf("stop of a call with media: %v", err)
	}
}

func TestAPhoneEndsACallWhoseFarEndWentSilent(t *testing.T) {
	w := &world{}
	f := newFarEnd(t, "")
	var silent atomic.Bool
	go echo(f, &silent)
	lab := phoneLab(t, w, f, 300*time.Millisecond)
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	silent.Store(true)
	eventually(t, "both phones sent BYE themselves", func() bool { return f.count("BYE") == 2 })
	err = lab.Stop(t.Context(), s.ID)
	if !errors.Is(err, ErrMediaInactive) {
		t.Fatalf("stop: %v, want the inactivity", err)
	}
	if n := f.count("BYE"); n != 2 {
		t.Errorf("%d BYE, want only the two of the phones", n)
	}
	inOrder(t, w.steps(), "assistant starts", "assistant stops", "remove assistant", "close room")
	checkSaved(t, lab, s.ID, "media", "permission ended", "absence confirmed")
	if lab.find(s.ID) != nil {
		t.Error("the call still has the line")
	}

	// The line is free, and a far end that sends media keeps the next call.
	silent.Store(false)
	next, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatalf("the next call: %v", err)
	}
	if err := lab.Stop(t.Context(), next.ID); err != nil {
		t.Errorf("stop of the next call: %v", err)
	}
}

func TestASilentFarEndEndsTheSetup(t *testing.T) {
	w := &world{}
	f := newFarEnd(t, "")
	var silent atomic.Bool
	silent.Store(true)
	go echo(f, &silent)
	lab := phoneLab(t, w, f, 100*time.Millisecond)
	_, err := lab.StartShared(t.Context(), sharedRequest())
	if !errors.Is(err, ErrMediaInactive) {
		t.Fatalf("start: %v, want the inactivity", err)
	}
	if n := f.count("BYE"); n < 1 {
		t.Error("no phone sent BYE")
	}
	if steps := w.steps(); count(steps, "assistant starts") != 0 || count(steps, "close room") != 1 {
		t.Errorf("steps %v", steps)
	}
	ids, err := os.ReadDir(lab.cfg.Recordings)
	if err != nil || len(ids) != 1 {
		t.Fatalf("recordings %v %v", ids, err)
	}
	checkSaved(t, lab, ids[0].Name(), "media")
	if lab.find(ids[0].Name()) != nil {
		t.Error("the call still has the line")
	}
}

// checkSaved checks the call.json and the sound of a call whose phones are real.
func checkSaved(t *testing.T, lab *Lab, id, problem string, steps ...string) {
	t.Helper()
	dir := filepath.Join(lab.cfg.Recordings, id)
	b, err := os.ReadFile(filepath.Join(dir, "call.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r callReport
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Error, problem) || r.SIPCallIDs["user"] == "" || r.SIPCallIDs["other"] == "" {
		t.Errorf("report %s", b)
	}
	var names []string
	for _, s := range r.Steps {
		names = append(names, s.Step)
	}
	inOrder(t, names, append(steps, "hung up")...)
	files, err := filepath.Glob(filepath.Join(dir, "*.wav"))
	if err != nil || len(files) == 0 {
		t.Errorf("no sound saved: %v", err)
	}
}
