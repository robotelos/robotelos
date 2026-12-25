// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"fmt"
	"strings"
	"testing"
)

// audioOffer is the offer of a call without options, byte for byte, with the audio port given.
func audioOffer(port int) string {
	return fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=Robotelos softphone\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\n"+
		"m=audio %d RTP/AVP 0 8 101\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:8 PCMA/8000\r\na=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-16\r\n"+
		"a=ptime:20\r\na=sendrecv\r\na=rtcp-mux\r\n", port)
}

// offeredPort returns the audio port of an offer.
func offeredPort(t *testing.T, sdp string) (port int) {
	t.Helper()
	_, line, _ := strings.Cut(sdp, "\r\nm=audio ")
	if _, err := fmt.Sscan(line, &port); err != nil {
		t.Fatalf("no audio port in %q: %v", sdp, err)
	}
	return port
}

func TestTheOfferWithoutOptionsIsUnchanged(t *testing.T) {
	p := newSIPPeer(t)
	phone, _ := testPhone(t, p)
	dial(t, phone)
	body := p.await("INVITE", 1)[0].body
	if want := audioOffer(offeredPort(t, body)); body != want {
		t.Errorf("offer %q, want %q", body, want)
	}
}
