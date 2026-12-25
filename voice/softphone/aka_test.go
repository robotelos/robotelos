// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"bytes"
	"crypto/aes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// Test set 1 of 3GPP TS 35.208 (MILENAGE conformance test data), section 4.3.
const (
	set1K      = "465b5ce8b199b49faa5f0a2ee238a6bc"
	set1OPc    = "cd63cb71954a9f4e48a5994e37a02baf"
	set1RAND   = "23553cbe9637a89d218ae64dae47bf35"
	set1SQN    = "ff9bb4d0b607"
	set1AMF    = "b9b9"
	set1MACA   = "4a9ffac354dfafb3"
	set1MACS   = "01cfaf9ec4e871e9" // f1* with AMF b9b9
	set1RES    = "a54211d5e3ba50bf"
	set1AK     = "aa689c648370"
	set1AKStar = "451e8beca43b"
)

func hx(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return b
}

func sqnBytes(sqn int64) []byte {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(sqn))
	return b[2:]
}

func sqnValue(b []byte) int64 {
	var full [8]byte
	copy(full[2:], b)
	return int64(binary.BigEndian.Uint64(full[:]))
}

func xorBytes(a, b []byte) []byte {
	out := make([]byte, len(a))
	for i := range a {
		out[i] = a[i] ^ b[i]
	}
	return out
}

// refMilenage is the MILENAGE of TS 35.206 written from the specification with crypto/aes, independent of the library the phone
// uses. It gives the expected values the test set does not list, such as MAC-S with AMF 0000.
type refMilenage struct {
	t            *testing.T
	k, opc, rand []byte
}

func (r refMilenage) encrypt(in []byte) []byte {
	r.t.Helper()
	block, err := aes.NewCipher(r.k)
	if err != nil {
		r.t.Fatalf("aes: %v", err)
	}
	out := make([]byte, 16)
	block.Encrypt(out, in)
	return out
}

// rotate turns x left by n bytes (TS 35.206 rot(x, 8n)).
func rotate(x []byte, n int) []byte {
	out := make([]byte, 16)
	for i := range out {
		out[i] = x[(i+n)%16]
	}
	return out
}

func (r refMilenage) temp() []byte { return r.encrypt(xorBytes(r.rand, r.opc)) }

// f1 returns OUT1: MAC-A is its first half, MAC-S its second.
func (r refMilenage) f1(sqn, amf []byte) []byte {
	in1 := append(append(append(append([]byte{}, sqn...), amf...), sqn...), amf...)
	return xorBytes(r.encrypt(xorBytes(r.temp(), rotate(xorBytes(in1, r.opc), 8))), r.opc) // r1 = 64, c1 = 0
}

// f2f5 returns OUT2: AK is bytes 0 to 5, RES bytes 8 to 15.
func (r refMilenage) f2f5() []byte {
	in := xorBytes(r.temp(), r.opc) // r2 = 0
	in[15] ^= 1                     // c2
	return xorBytes(r.encrypt(in), r.opc)
}

// f5Star returns AK*, the first six bytes of OUT5.
func (r refMilenage) f5Star() []byte {
	in := rotate(xorBytes(r.temp(), r.opc), 12) // r5 = 96
	in[15] ^= 8                                 // c5
	return xorBytes(r.encrypt(in), r.opc)[:6]
}

// autn builds the challenge the network sends for sqn and amf.
func (r refMilenage) autn(sqn int64, amf []byte) []byte {
	ak := r.f2f5()[:6]
	out := append(xorBytes(sqnBytes(sqn), ak), amf...)
	return append(out, r.f1(sqnBytes(sqn), amf)[:8]...)
}

func set1(t *testing.T) refMilenage {
	t.Helper()
	return refMilenage{t: t, k: hx(t, set1K), opc: hx(t, set1OPc), rand: hx(t, set1RAND)}
}

func TestTheReferenceMilenageMatchesTestSet1(t *testing.T) {
	r := set1(t)
	out1 := r.f1(hx(t, set1SQN), hx(t, set1AMF))
	out2 := r.f2f5()
	for name, c := range map[string][2][]byte{
		"MAC-A": {out1[:8], hx(t, set1MACA)}, "MAC-S": {out1[8:], hx(t, set1MACS)},
		"RES": {out2[8:], hx(t, set1RES)}, "AK": {out2[:6], hx(t, set1AK)}, "AK*": {r.f5Star(), hx(t, set1AKStar)},
	} {
		if !bytes.Equal(c[0], c[1]) {
			t.Errorf("%s = %x, want %x", name, c[0], c[1])
		}
	}
}

func newSet1(t *testing.T, stored int64) *Milenage {
	t.Helper()
	m, err := NewMilenage(hx(t, set1K), hx(t, set1OPc), stored)
	if err != nil {
		t.Fatalf("NewMilenage: %v", err)
	}
	return m
}

// checkAUTS checks that auts carries want as SQNms, concealed with AK*, and a MAC-S computed with AMF 0000.
func checkAUTS(t *testing.T, r refMilenage, auts []byte, want int64) {
	t.Helper()
	if len(auts) != 14 {
		t.Fatalf("AUTS has %d bytes, want 14", len(auts))
	}
	if got := sqnValue(xorBytes(auts[:6], r.f5Star())); got != want {
		t.Errorf("SQNms in AUTS = %012x, want %012x", got, want)
	}
	if macS := r.f1(sqnBytes(want), []byte{0, 0})[8:]; !bytes.Equal(auts[6:], macS) {
		t.Errorf("MAC-S in AUTS = %x, want %x (f1* with AMF 0000)", auts[6:], macS)
	}
}

var _ AKA = (*Milenage)(nil)

func TestMilenageAnswersAFreshChallengeOfTestSet1(t *testing.T) {
	r := set1(t)
	stored := sqnValue(hx(t, set1SQN)) - 1
	m := newSet1(t, stored)
	autn := append(append(xorBytes(hx(t, set1SQN), hx(t, set1AK)), hx(t, set1AMF)...), hx(t, set1MACA)...)
	got, err := m.Authenticate(r.rand, autn)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if !bytes.Equal(got.RES, hx(t, set1RES)) || got.AUTS != nil {
		t.Errorf("result RES %x AUTS %x, want RES %s only", got.RES, got.AUTS, set1RES)
	}
	if m.SQN() != stored+1 {
		t.Errorf("SQN() = %012x, want %s", m.SQN(), set1SQN)
	}
}

func TestMilenageAnswersARepeatedChallengeWithAUTS(t *testing.T) {
	r := set1(t)
	m := newSet1(t, sqnValue(hx(t, set1SQN))-1)
	autn := r.autn(sqnValue(hx(t, set1SQN)), hx(t, set1AMF))
	if first, err := m.Authenticate(r.rand, autn); err != nil || first.RES == nil {
		t.Fatalf("first answer %+v, %v; want RES", first, err)
	}
	second, err := m.Authenticate(r.rand, autn)
	if err != nil {
		t.Fatalf("second Authenticate: %v", err)
	}
	if second.RES != nil {
		t.Errorf("a repeated challenge was answered with RES %x", second.RES)
	}
	checkAUTS(t, r, second.AUTS, sqnValue(hx(t, set1SQN)))
	if m.SQN() != sqnValue(hx(t, set1SQN)) {
		t.Errorf("SQN() = %012x after AUTS, want unchanged", m.SQN())
	}
}

func TestMilenageAnswersAStaleOrFarAheadChallengeWithAUTS(t *testing.T) {
	r := set1(t)
	window := int64(1) << 28 << 5 // SEQ is SQN without its five IND bits
	for _, c := range []struct {
		name          string
		stored, sqn   int64
		wantRES       bool
		wantSQNStored int64
	}{
		{"equal", 0x100, 0x100, false, 0x100},
		{"older", 0x100, 0xff, false, 0x100},
		{"same SEQ, higher IND", 0x100, 0x101, true, 0x101},
		{"at the window limit", 0, window, true, window},
		{"past the window limit", 0, window + 32, false, 0},
		{"the test set from no SQN yet", 0, sqnValue(hx(t, set1SQN)), false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newSet1(t, c.stored)
			got, err := m.Authenticate(r.rand, r.autn(c.sqn, hx(t, set1AMF)))
			if err != nil {
				t.Fatalf("Authenticate: %v", err)
			}
			if c.wantRES {
				if !bytes.Equal(got.RES, r.f2f5()[8:]) || got.AUTS != nil {
					t.Errorf("result RES %x AUTS %x, want RES only", got.RES, got.AUTS)
				}
			} else {
				if got.RES != nil {
					t.Errorf("answered with RES %x, want AUTS", got.RES)
				}
				checkAUTS(t, r, got.AUTS, c.stored)
			}
			if m.SQN() != c.wantSQNStored {
				t.Errorf("SQN() = %x, want %x", m.SQN(), c.wantSQNStored)
			}
		})
	}
}

func TestMilenageRefusesAChallengeWithAWrongMAC(t *testing.T) {
	r := set1(t)
	stored := sqnValue(hx(t, set1SQN)) - 1
	for _, flip := range []int{0, 5, 6, 15} { // SQN xor AK, AMF, MAC-A
		m := newSet1(t, stored)
		autn := r.autn(stored+1, hx(t, set1AMF))
		autn[flip] ^= 0x01
		got, err := m.Authenticate(r.rand, autn)
		if !errors.Is(err, ErrNetworkAuthentication) {
			t.Errorf("byte %d flipped: error %v, want ErrNetworkAuthentication", flip, err)
		}
		if got.RES != nil || got.AUTS != nil || m.SQN() != stored {
			t.Errorf("byte %d flipped: result %+v SQN %x, want nothing and SQN unchanged", flip, got, m.SQN())
		}
	}
	// A wrong MAC on a stale SQN is still a MAC failure, never AUTS.
	m := newSet1(t, stored)
	autn := r.autn(stored, hx(t, set1AMF))
	autn[15] ^= 0x80
	if _, err := m.Authenticate(r.rand, autn); !errors.Is(err, ErrNetworkAuthentication) {
		t.Errorf("stale SQN with wrong MAC: %v, want ErrNetworkAuthentication", err)
	}
}

func TestMilenageRefusesWrongLengths(t *testing.T) {
	r := set1(t)
	m := newSet1(t, 0)
	autn := r.autn(1, []byte{0, 0})
	for name, c := range map[string][2][]byte{
		"RAND 15": {r.rand[:15], autn}, "RAND 17": {append(append([]byte{}, r.rand...), 0), autn},
		"AUTN 15": {r.rand, autn[:15]}, "AUTN 17": {r.rand, append(append([]byte{}, autn...), 0)}, "nil": {nil, nil},
	} {
		got, err := m.Authenticate(c[0], c[1])
		if err == nil || errors.Is(err, ErrNetworkAuthentication) || got.RES != nil || got.AUTS != nil {
			t.Errorf("%s: result %+v error %v, want a length error", name, got, err)
		}
	}
	if m.SQN() != 0 {
		t.Errorf("SQN() = %x after refused input", m.SQN())
	}
}

func TestNewMilenageChecksItsInputAndCopiesTheKeys(t *testing.T) {
	k, opc := hx(t, set1K), hx(t, set1OPc)
	for name, c := range map[string]struct {
		k, opc []byte
		sqn    int64
	}{
		"K 15": {k[:15], opc, 0}, "OPc 17": {k, append(append([]byte{}, opc...), 0), 0}, "nil K": {nil, opc, 0},
		"negative SQN": {k, opc, -1}, "SQN 2^48": {k, opc, 1 << 48},
	} {
		if m, err := NewMilenage(c.k, c.opc, c.sqn); err == nil {
			t.Errorf("%s: got %v, want an error", name, m)
		}
	}
	m, err := NewMilenage(k, opc, 1<<48-1)
	if err != nil || m.SQN() != 1<<48-1 {
		t.Fatalf("largest SQN: %v, %v", m, err)
	}
	// The caller wiping its slices must not change the keys the phone holds.
	k2, opc2 := hx(t, set1K), hx(t, set1OPc)
	m2, err := NewMilenage(k2, opc2, sqnValue(hx(t, set1SQN))-1)
	if err != nil {
		t.Fatal(err)
	}
	clear(k2)
	clear(opc2)
	got, err := m2.Authenticate(set1(t).rand, set1(t).autn(sqnValue(hx(t, set1SQN)), hx(t, set1AMF)))
	if err != nil || !bytes.Equal(got.RES, hx(t, set1RES)) {
		t.Errorf("after clearing the caller's keys: %+v, %v; want RES %s", got, err, set1RES)
	}
}

func TestMilenageAnswersOneOfConcurrentEqualChallenges(t *testing.T) {
	r := set1(t)
	m := newSet1(t, sqnValue(hx(t, set1SQN))-1)
	autn := r.autn(sqnValue(hx(t, set1SQN)), hx(t, set1AMF))
	var wg sync.WaitGroup
	var mu sync.Mutex
	res, auts := 0, 0
	for range 16 {
		wg.Go(func() {
			got, err := m.Authenticate(r.rand, autn)
			_ = m.SQN()
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				t.Errorf("Authenticate: %v", err)
			case got.RES != nil:
				res++
			case got.AUTS != nil:
				auts++
			}
		})
	}
	wg.Wait()
	if res != 1 || auts != 15 {
		t.Errorf("%d RES and %d AUTS, want 1 and 15", res, auts)
	}
}

func TestMilenageNeverPrintsItsKeys(t *testing.T) {
	m := newSet1(t, 7)
	var secrets []string
	for _, s := range []string{set1K, set1OPc} {
		raw := hx(t, s)
		secrets = append(secrets, s, strings.ToUpper(s), base64.StdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw),
			string(raw), fmt.Sprintf("%d", raw), fmt.Sprintf("%#v", raw))
	}
	var printed []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%X", "%q", "%d"} {
		printed = append(printed, fmt.Sprintf(verb, m), fmt.Sprintf(verb, struct{ AKA *Milenage }{m}))
	}
	printed = append(printed, fmt.Sprint(m), fmt.Sprintln(m))
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("aka", "milenage", m, slog.Any("any", m))
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("aka", "milenage", m, slog.Group("g", slog.Any("any", m)))
	printed = append(printed, buf.String())
	for _, p := range printed {
		if !strings.Contains(p, "redacted") {
			t.Errorf("printed %q, want the placeholder", p)
		}
		for _, s := range secrets {
			if strings.Contains(p, s) {
				t.Errorf("printed %q contains a key as %q", p, s)
			}
		}
	}
}
