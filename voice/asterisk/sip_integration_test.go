// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/mediatest"
)

// labDialog is a loopback-only SIP test endpoint for the workflow's PJSIP
// profile. It has no production call-control role.
type labDialog struct {
	signaling                         *net.UDPConn
	from, to, target, contact, callID string
}

func dialLab(t *testing.T, ctx context.Context, endpoint netip.AddrPort, extension, user string, hz int, ssrc uint32) markerEndpoint {
	t.Helper()
	signaling, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(endpoint))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = signaling.Close() })
	local := signaling.LocalAddr().(*net.UDPAddr).AddrPort()
	media, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = media.Close() })
	mediaAddr := media.LocalAddr().(*net.UDPAddr).AddrPort()
	d := labDialog{
		signaling: signaling, callID: rand.Text() + "@robotelos-lab",
		target:  "sip:" + extension + "@" + endpoint.String(),
		contact: "<sip:" + user + "@" + local.String() + ">",
		from:    "<sip:" + user + "@" + local.String() + ">;tag=" + rand.Text(),
		to:      "<sip:" + extension + "@" + endpoint.String() + ">",
	}
	sdp := fmt.Sprintf("v=0\r\no=- %d %d IN IP4 %s\r\ns=Robotelos lab\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\na=ptime:20\r\na=sendrecv\r\n",
		ssrc, ssrc, mediaAddr.Addr(), mediaAddr.Addr(), mediaAddr.Port())
	if err := d.send("INVITE", 1, sdp); err != nil {
		t.Fatal(err)
	}
	headers, answer := d.final(t)
	to, contact := sipHeader(headers, "To"), sipHeader(headers, "Contact")
	if !strings.Contains(to, ";tag=") {
		t.Fatal("SIP answer without a dialog tag")
	}
	d.to = to
	if value, ok := strings.CutPrefix(contact, "<"); ok {
		d.target, _, _ = strings.Cut(value, ">")
	} else if target, _, ok := strings.Cut(contact, ";"); ok {
		d.target = target
	} else if contact != "" {
		d.target = contact
	}
	if err := d.send("ACK", 1, ""); err != nil {
		t.Fatal(err)
	}
	peer, err := sdpPeer(answer)
	if err != nil {
		t.Fatal(err)
	}
	party := mediatest.Start(ctx, media, peer, hz, ssrc, media)
	t.Cleanup(func() {
		party.Stop()
		if err := d.send("BYE", 2, ""); err != nil {
			t.Errorf("end SIP dialog: %v", err)
		}
	})
	return markerEndpoint{Endpoint: party}
}

func (d labDialog) send(method string, seq int, body string) error {
	local := d.signaling.LocalAddr().(*net.UDPAddr).AddrPort()
	contentType := ""
	if body != "" {
		contentType = "Content-Type: application/sdp\r\n"
	}
	message := fmt.Sprintf("%s %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;rport;branch=z9hG4bK%s\r\nMax-Forwards: 70\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nContact: %s\r\n%sContent-Length: %d\r\n\r\n%s",
		method, d.target, local, rand.Text(), d.from, d.to, d.callID, seq, method, d.contact, contentType, len(body), body)
	_, err := d.signaling.Write([]byte(message))
	if err != nil {
		return fmt.Errorf("send SIP %s: %w", method, err)
	}
	return nil
}

func (d labDialog) final(t *testing.T) (string, string) {
	t.Helper()
	if err := d.signaling.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var buf [4096]byte
	for {
		n, err := d.signaling.Read(buf[:])
		if err != nil {
			t.Fatal(err)
		}
		head, body, _ := strings.Cut(string(buf[:n]), "\r\n\r\n")
		line, _, _ := strings.Cut(head, "\r\n")
		if strings.HasPrefix(line, "SIP/2.0 1") {
			continue
		}
		if !strings.HasPrefix(line, "SIP/2.0 200 ") || sipHeader(head, "Call-ID") != d.callID {
			t.Fatalf("unexpected SIP INVITE answer: %s", line)
		}
		return head, body
	}
}

func sipHeader(headers, name string) string {
	for line := range strings.SplitSeq(headers, "\r\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(key, name) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func sdpPeer(sdp string) (netip.AddrPort, error) {
	var ip netip.Addr
	var port uint64
	for line := range strings.SplitSeq(sdp, "\r\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "c=IN" && fields[1] == "IP4" {
			ip, _ = netip.ParseAddr(fields[2])
		}
		if len(fields) >= 4 && fields[0] == "m=audio" && fields[2] == "RTP/AVP" && fields[3] == "0" {
			port, _ = strconv.ParseUint(fields[1], 10, 16)
		}
	}
	peer := netip.AddrPortFrom(ip, uint16(port))
	if !validPeer(peer) {
		return netip.AddrPort{}, fmt.Errorf("SIP answer has no usable PCMU RTP endpoint")
	}
	return peer, nil
}
