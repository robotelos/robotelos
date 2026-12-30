// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/wmnsk/milenage"
)

// ErrNetworkAuthentication means the MAC-A in a challenge was wrong: the network could not prove it knows the key. The phone answers
// with neither RES nor AUTS (TS 33.102 6.3.3).
var ErrNetworkAuthentication = errors.New("softphone: the network failed authentication (wrong MAC-A)")

// AKA answers an IMS AKA challenge (TS 33.102 6.3.3): RAND and AUTN from the network.
type AKA interface {
	Authenticate(rand, autn []byte) (AKAResult, error)
}

// AKAResult is the answer to a challenge the network proved. Exactly one field is set: RES when the sequence number was fresh, AUTS
// to ask the network to resynchronise when it was not. The phone overwrites RES once it has used it, so an AKA returns a slice of
// its own each time.
type AKAResult struct {
	RES  []byte
	AUTS []byte
}

const (
	akaKeyLen  = 16
	akaRANDLen = 16
	akaAUTNLen = 16
	sqnLen     = 6
	sqnLimit   = int64(1) << 48
	// indBits is the length of IND, the low part of SQN; SEQ is the rest.
	indBits = 5
	// seqWindow is the largest step of SEQ accepted as fresh (TS 33.102 C.2.2 suggests the limit L = 2^28).
	seqWindow = int64(1) << 28
)

// akaPlaceholder is printed instead of a Milenage, which holds the subscriber keys.
const akaPlaceholder = "softphone.Milenage{redacted}"

// Milenage is the AKA of a USIM with the MILENAGE functions (TS 35.206) and its subscriber keys K and OPc. It is safe for concurrent
// use. It never prints its keys: fmt and log/slog show a placeholder.
//
// The freshness check is a simplification of TS 33.102 Annex C.2 and C.3: the phone keeps one highest SQN instead of an array
// indexed by IND. A challenge is fresh when its SQN is above the stored one and its SEQ (SQN without the five IND bits) is at most
// 2^28 ahead. Challenges that arrive out of order are therefore answered with AUTS, and a challenge seen before is never answered
// twice: there is no cache of RAND or answers.
type Milenage struct {
	k, opc []byte

	mu  sync.Mutex
	sqn int64
}

var _ AKA = (*Milenage)(nil)

// NewMilenage returns the AKA for the 16-byte subscriber key k and the 16-byte OPc. Both are copied. sqn is the highest sequence
// number accepted so far, 0 when there was none; it must be in [0, 2^48).
func NewMilenage(k, opc []byte, sqn int64) (*Milenage, error) {
	if len(k) != akaKeyLen {
		return nil, fmt.Errorf("softphone: K has %d bytes, want %d", len(k), akaKeyLen)
	}
	if len(opc) != akaKeyLen {
		return nil, fmt.Errorf("softphone: OPc has %d bytes, want %d", len(opc), akaKeyLen)
	}
	if sqn < 0 || sqn >= sqnLimit {
		return nil, fmt.Errorf("softphone: SQN %d is outside [0, 2^48)", sqn)
	}
	return &Milenage{k: append([]byte(nil), k...), opc: append([]byte(nil), opc...), sqn: sqn}, nil
}

// Authenticate answers the challenge rand and autn. It returns ErrNetworkAuthentication when MAC-A is wrong, RES when the SQN is
// fresh (and then stores it), and AUTS carrying the stored SQN otherwise, leaving it unchanged.
func (m *Milenage) Authenticate(rand, autn []byte) (AKAResult, error) {
	if len(rand) != akaRANDLen {
		return AKAResult{}, fmt.Errorf("softphone: RAND has %d bytes, want %d", len(rand), akaRANDLen)
	}
	if len(autn) != akaAUTNLen {
		return AKAResult{}, fmt.Errorf("softphone: AUTN has %d bytes, want %d", len(autn), akaAUTNLen)
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	// The library keeps K and OPc by reference and never writes them; c is never printed.
	c := milenage.NewWithOPc(m.k, m.opc, append([]byte(nil), rand...), 0, 0)
	res, _, _, ak, err := c.F2345()
	if err != nil {
		return AKAResult{}, fmt.Errorf("softphone: compute f2 and f5: %w", err)
	}
	sqnBytes := make([]byte, sqnLen)
	for i := range sqnBytes {
		sqnBytes[i] = autn[i] ^ ak[i]
	}
	c.SQN = sqnBytes
	c.AMF = append([]byte(nil), autn[6:8]...)
	mac, err := c.F1()
	if err != nil {
		return AKAResult{}, fmt.Errorf("softphone: compute f1: %w", err)
	}
	if subtle.ConstantTimeCompare(mac, autn[8:16]) != 1 {
		return AKAResult{}, ErrNetworkAuthentication
	}

	sqn := decodeSQN(sqnBytes)
	if sqn > m.sqn && sqn>>indBits-m.sqn>>indBits <= seqWindow {
		m.sqn = sqn
		return AKAResult{RES: append([]byte(nil), res...)}, nil
	}
	c.SQN = encodeSQN(m.sqn)
	c.AMF = []byte{0, 0} // TS 33.102 6.3.3: MAC-S uses a dummy AMF of zeros
	auts, err := c.GenerateAUTS()
	if err != nil {
		return AKAResult{}, fmt.Errorf("softphone: compute AUTS: %w", err)
	}
	return AKAResult{AUTS: auts}, nil
}

// SQN returns the highest sequence number accepted so far.
func (m *Milenage) SQN() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sqn
}

// Format prints a placeholder for every verb, so the keys never reach a log.
func (m *Milenage) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, akaPlaceholder)
}

// LogValue prints a placeholder in log/slog.
func (m *Milenage) LogValue() slog.Value {
	return slog.StringValue(akaPlaceholder)
}

func decodeSQN(b []byte) int64 {
	var full [8]byte
	copy(full[8-sqnLen:], b)
	return int64(binary.BigEndian.Uint64(full[:]))
}

func encodeSQN(sqn int64) []byte {
	var full [8]byte
	binary.BigEndian.PutUint64(full[:], uint64(sqn))
	return full[8-sqnLen:]
}
