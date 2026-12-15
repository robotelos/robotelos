// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/rtp"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: rtp-markers READY_FILE")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := verifyAudio(ctx, os.Args[1]); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Both SIP-negotiated PCMU endpoints decoded the other endpoint's marker.")
}

func verifyAudio(ctx context.Context, ready string) error {
	caller, err := endpoint(ctx, 16072, 16074)
	if err != nil {
		return err
	}
	defer caller.Close()
	callee, err := endpoint(ctx, 16074, 16072)
	if err != nil {
		return err
	}
	defer callee.Close()

	atCaller := watchTone(caller, 1050)
	atCallee := watchTone(callee, 650)
	ticks := time.NewTicker(20 * time.Millisecond)
	defer ticks.Stop()
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for SIP ACK: %w", ctx.Err())
		case <-ticks.C:
		}
	}
	media, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	for {
		select {
		case <-media.Done():
			return fmt.Errorf("decoded markers missing (caller=%t callee=%t): %w", atCaller == nil, atCallee == nil, media.Err())
		case <-atCaller:
			atCaller = nil
		case <-atCallee:
			atCallee = nil
		case <-ticks.C:
			if err := caller.Play(tone(650)); err != nil {
				return err
			}
			if err := callee.Play(tone(1050)); err != nil {
				return err
			}
		}
		if atCaller == nil && atCallee == nil {
			return nil
		}
	}
}

func endpoint(ctx context.Context, local, peer uint16) (*rtp.Transport, error) {
	ip := netip.MustParseAddr("127.0.0.1")
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, local)))
	if err != nil {
		return nil, err
	}
	leg, err := rtp.New(conn, netip.AddrPortFrom(ip, peer))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := leg.Join(ctx); err != nil {
		_ = leg.Close()
		return nil, err
	}
	return leg, nil
}

func tone(hz float64) []int16 {
	pcm := make([]int16, voice.TTSRate/50)
	for i := range pcm {
		pcm[i] = int16(10000 * math.Sin(2*math.Pi*hz*float64(i)/voice.TTSRate))
	}
	return pcm
}

func watchTone(leg *rtp.Transport, hz int) <-chan struct{} {
	found := make(chan struct{}, 1)
	matches := 0
	leg.SetAudioHandler(func(samples []int16) {
		// Isolate the last frame when the transport prepends loss-concealment silence.
		samples = samples[len(samples)-voice.STTRate/50:]
		crossings, peak := 0, 0
		for i, value := range samples {
			if i > 0 && value > 0 && samples[i-1] <= 0 {
				crossings++
			}
			peak = max(peak, int(value))
		}
		expected := hz / 50
		if peak < 4000 || crossings < expected-1 || crossings > expected+1 {
			matches = 0
			return
		}
		matches++
		if matches == 3 {
			select {
			case found <- struct{}{}:
			default:
			}
		}
	})
	return found
}
