// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone_test

import (
	"context"
	"log"
	"net/netip"
	"time"

	"github.com/robotelos/robotelos/voice/softphone"
)

// ears hears the far end. It embeds NopListener, so it implements only what it needs.
type ears struct{ softphone.NopListener }

func (ears) Audio(_ time.Time, pcm []int16) { _ = pcm } // 20 ms at 8 kHz; hand it on quickly
func (ears) Ended(err error)                { log.Printf("the call ended: %v", err) }

// A phone that was registered elsewhere places a call, talks, presses keys and hangs up.
func Example() {
	phone, err := softphone.New(softphone.Config{
		Bind:         netip.MustParseAddrPort("192.0.2.10:5060"), // the registered contact
		Proxy:        netip.MustParseAddrPort("192.0.2.1:5060"),  // the P-CSCF
		Identity:     "sip:alice@ims.example",
		Route:        []string{"<sip:orig@pcscf.ims.example;lr>"}, // the Service-Route of the registration
		MediaTimeout: 5 * time.Second,
		Listener:     ears{},
	})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	call, err := phone.Dial(ctx, "sip:room@ims.example")
	if err != nil {
		log.Fatal(err) // nothing is left to clean up
	}
	// Live audio: one frame of 20 ms at a time. Write never waits; it fails when the buffer is full.
	if err := call.Write(make([]int16, softphone.FrameSamples)); err != nil {
		log.Print(err)
	}
	// A whole utterance: Play returns when the last of it was sent.
	if err := call.Play(ctx, make([]int16, softphone.SampleRate)); err != nil {
		log.Print(err)
	}
	if err := call.SendDTMF(ctx, "1#"); err != nil {
		log.Print(err)
	}
	if err := call.Hangup(ctx); err != nil {
		log.Printf("the call did not end cleanly: %v", err)
	}
}
