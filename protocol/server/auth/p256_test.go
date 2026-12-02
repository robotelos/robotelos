// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"math/big"
	"testing"
)

func encodeCoord(n *big.Int) string {
	b := make([]byte, 32)
	n.FillBytes(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestP256KeyAcceptsAPointOnTheCurve(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := priv.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		t.Fatal(err)
	}
	x := base64.RawURLEncoding.EncodeToString(raw[1:33])
	y := base64.RawURLEncoding.EncodeToString(raw[33:])
	pub, err := p256Key(x, y)
	if err != nil {
		t.Fatalf("a point on the curve must be accepted: %v", err)
	}
	got, err := pub.Bytes()
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("the key must carry the same point")
	}
}

func TestP256KeyRejectsAPointOffTheCurve(t *testing.T) {
	if _, err := p256Key(encodeCoord(big.NewInt(1)), encodeCoord(big.NewInt(1))); err == nil {
		t.Fatal("a point that is not on P-256 must be rejected")
	}
}

func TestP256KeyRejectsOversizedCoordinates(t *testing.T) {
	long := base64.RawURLEncoding.EncodeToString(make([]byte, 33))
	if _, err := p256Key(long, long); err == nil {
		t.Fatal("a coordinate longer than 32 bytes must be rejected")
	}
}
