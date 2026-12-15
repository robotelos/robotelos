// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The lab relay exercises ISC service-chain return on an isolated UDP network.
package main

import (
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/emiago/sipgo/sip"
)

type relay struct {
	localHost string
	localPort int
	peer      netip.AddrPort
	peerHost  string
}

func (r relay) forward(message sip.Message) error {
	switch msg := message.(type) {
	case *sip.Request:
		routes := msg.GetHeaders("Route")
		if len(routes) < 2 {
			return errors.New("expected AS and S-CSCF routes")
		}
		self, ok := routes[0].(*sip.RouteHeader)
		if !ok || !looseUDPRoute(self.Address, r.localHost, r.localPort, false) {
			return errors.New("first route must address this AS")
		}
		next, ok := routes[1].(*sip.RouteHeader)
		if !ok || (!looseUDPRoute(next.Address, r.peerHost, int(r.peer.Port()), true) &&
			!looseUDPRoute(next.Address, r.peer.Addr().String(), int(r.peer.Port()), false)) {
			return errors.New("second route must address the trusted S-CSCF")
		}
		via := msg.Via()
		if via == nil {
			return errors.New("missing incoming Via")
		}
		branch, ok := via.Params.Get("branch")
		if !ok || !strings.HasPrefix(branch, "z9hG4bK") {
			return errors.New("missing incoming Via branch")
		}
		hops := msg.MaxForwards()
		if hops == nil || *hops == 0 {
			return errors.New("missing or exhausted Max-Forwards")
		}
		*hops--
		msg.RemoveHeader("Route")
		// The inbound branch is stable across retransmissions and CANCEL.
		id := sha256.Sum256([]byte(net.JoinHostPort(r.localHost, strconv.Itoa(r.localPort)) + "|" + via.SentBy() + "|" + branch))
		params := sip.NewParams()
		params.Add("branch", fmt.Sprintf("z9hG4bK%x", id[:16]))
		msg.PrependHeader(&sip.ViaHeader{
			ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: "UDP",
			Host: r.localHost, Port: r.localPort, Params: params,
		})
	case *sip.Response:
		via := msg.Via()
		if via == nil || !strings.EqualFold(via.Host, r.localHost) || via.Port != r.localPort ||
			len(msg.GetHeaders("Via")) < 2 {
			return errors.New("response has no matching AS Via")
		}
		msg.RemoveHeader("Via")
	}
	return nil
}

func looseUDPRoute(uri sip.Uri, host string, port int, serviceHost bool) bool {
	actualPort := uri.Port
	if actualPort == 0 {
		actualPort = 5060
		if serviceHost {
			// The configured peer supplies the SIP service port for this host.
			actualPort = port
		}
	}
	_, loose := uri.UriParams.Get("lr")
	transport, explicitTransport := uri.UriParams.Get("transport")
	_, maddr := uri.UriParams.Get("maddr")
	return host != "" && uri.Scheme == "sip" && strings.EqualFold(uri.Host, host) && actualPort == port && loose &&
		(!explicitTransport || strings.EqualFold(transport, "udp")) && !maddr
}

func main() {
	listen := flag.String("listen", "0.0.0.0:5090", "local UDP bind address")
	local := flag.String("via-host", "robotelos-ims-as", "advertised AS host")
	peer := flag.String("peer", "", "trusted S-CSCF address including port")
	peerHost := flag.String("peer-host", "", "S-CSCF hostname used in ISC Route")
	flag.Parse()
	peerAddr, err := netip.ParseAddrPort(*peer)
	if err != nil || peerAddr.Port() == 0 || *local == "" {
		log.Fatal("a trusted S-CSCF IP and port and an AS host are required")
	}
	bind, err := netip.ParseAddrPort(*listen)
	if err != nil || bind.Port() == 0 {
		log.Fatal("a local UDP IP and port are required")
	}
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(bind))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	r := relay{localHost: *local, localPort: int(bind.Port()), peer: peerAddr, peerHost: *peerHost}
	log.Print("ISC relay ready")
	buffer := make([]byte, 65535)
	for {
		n, source, err := conn.ReadFromUDPAddrPort(buffer)
		if err != nil {
			log.Fatal(err)
		}
		if source.Addr().Unmap() != peerAddr.Addr().Unmap() {
			continue
		}
		message, err := sip.ParseMessage(buffer[:n])
		if err != nil {
			log.Print("ISC dropped malformed SIP")
			continue
		}
		if err := r.forward(message); err != nil {
			log.Printf("ISC dropped message: %v", err)
			continue
		}
		if _, err := conn.WriteToUDPAddrPort([]byte(message.String()), peerAddr); err != nil {
			log.Printf("ISC relay write failed: %v", err)
			continue
		}
		if request, ok := message.(*sip.Request); ok && request.IsInvite() {
			sessionCase := "unknown"
			if header := request.GetHeader("P-Served-User"); header != nil {
				var served sip.Uri
				params := sip.NewParams()
				if _, err := sip.ParseAddressValue(header.Value(), &served, &params); err == nil {
					switch value, _ := params.Get("sescase"); value {
					case "orig", "term":
						sessionCase = value
					}
				}
			}
			log.Printf("ISC INVITE returned to S-CSCF (%s)", sessionCase)
		}
	}
}
