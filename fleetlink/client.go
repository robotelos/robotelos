// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleetlink is how a fleet agent reaches the control plane's fleet coordinator over more than one
// transport: gRPC, and the coordinator's HTTP/1.1 endpoint (the grpc-gateway mapping of the same services, JSON
// and a stream of JSON lines) for networks that do not carry HTTP/2. Auto tries them in order and keeps to the one
// that works; both give the same answers, which the end-to-end contract test holds them to.
package fleetlink

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ClientOptions says where a fallback transport connects and how it authenticates.
type ClientOptions struct {
	// URL is the coordinator's base URL, for example https://control.example.com:8444. A plain
	// http URL is accepted for a loopback address only, because the credential travels on every request.
	URL string
	// Credential is the fleet's enrollment credential.
	Credential string
	// TLS is the client side of the connection: the CA that signed the coordinator's certificate
	// and, for mutual TLS, the fleet's client certificate (see fleet.ClientTLS).
	TLS *tls.Config
}

// base validates the options and returns the parsed URL.
func (o ClientOptions) base() (*url.URL, error) {
	if o.URL == "" || o.Credential == "" {
		return nil, errors.New("a URL and a credential are required")
	}
	u, err := url.Parse(o.URL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("the URL %q is not a base URL such as https://host:port", o.URL)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopback(u.Host) {
			return nil, errors.New("the credential travels on every request: a plain http URL is allowed only for a loopback address")
		}
	default:
		return nil, fmt.Errorf("the URL scheme must be https (or http on loopback), not %q", u.Scheme)
	}
	u.Path, u.RawQuery = strings.TrimRight(u.Path, "/"), ""
	return u, nil
}

func isLoopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// httpClient is a client for HTTP/1.1 only. The fallbacks exist for networks where HTTP/2 does
// not work, and a WebSocket upgrade is an HTTP/1.1 request.
func (o ClientOptions) httpClient() *http.Client {
	tr := &http.Transport{
		ForceAttemptHTTP2:     false,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 0, // a long poll holds the response open
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       90 * time.Second,
	}
	if o.TLS != nil {
		cfg := o.TLS.Clone()
		cfg.NextProtos = []string{"http/1.1"}
		tr.TLSClientConfig = cfg
	}
	return &http.Client{Transport: tr}
}

// statusFromHTTP maps an HTTP failure of the transport itself to a gRPC status. Only a refusal
// by the coordinator (401, 403) is an answer; anything that means the path does not carry this
// transport is Unavailable, so that the agent tries the next one.
func statusFromHTTP(code int) error {
	switch code {
	case http.StatusUnauthorized:
		return status.Error(codes.Unauthenticated, "the coordinator did not accept the credential or the client certificate")
	case http.StatusForbidden:
		return status.Error(codes.PermissionDenied, "the coordinator refused the client certificate for this credential")
	case http.StatusBadRequest:
		return status.Error(codes.InvalidArgument, "the coordinator did not understand the request")
	default:
		return status.Error(codes.Unavailable, fmt.Sprintf("the coordinator's HTTP endpoint answered %d", code))
	}
}

// unavailable wraps a network failure as Unavailable.
func unavailableErr(op string, err error) error {
	return status.Error(codes.Unavailable, fmt.Sprintf("%s: %v", op, err))
}
