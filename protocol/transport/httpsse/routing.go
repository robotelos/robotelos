// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/server/auth"
)

// OwnerRPCPath is the single-hop destination for peer gateway RPCs.
const OwnerRPCPath = "/v1/rpc/owner"

var (
	dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	ordinal  = regexp.MustCompile(`^(0|[1-9]\d{0,9})$`)
)

// ReplicaRouting directs an RPC to the gateway that owns its stream. Peer DNS
// names must identify individual gateway pods within one trusted network.
type ReplicaRouting struct {
	owner, prefix, domain, port string
	transport                   http.RoundTripper
	inFlight                    chan struct{}
}

// NewReplicaRouting validates the local StatefulSet pod name and independent
// peer service DNS domain. The connection ID can select only a pod ordinal
// within that workload. A nil result disables routing when both names are empty.
func NewReplicaRouting(owner, domain string, port uint16) (*ReplicaRouting, error) {
	if owner == "" && domain == "" {
		return nil, nil
	}
	dash := strings.LastIndexByte(owner, '-')
	if !dnsLabel.MatchString(owner) || dash <= 0 || !ordinal.MatchString(owner[dash+1:]) {
		return nil, errors.New("SSE routing requires a pod name ending in a StatefulSet ordinal")
	}
	if len(domain) > 189 || len(strings.Split(domain, ".")) < 3 || port == 0 {
		return nil, errors.New("SSE routing requires a peer DNS domain and nonzero port")
	}
	for label := range strings.SplitSeq(domain, ".") {
		if !dnsLabel.MatchString(label) {
			return nil, errors.New("SSE routing has an invalid peer DNS domain")
		}
	}
	return &ReplicaRouting{
		owner: owner, prefix: owner[:dash+1], domain: domain, port: strconv.Itoa(int(port)),
		inFlight: make(chan struct{}, 128),
		transport: &http.Transport{
			DialContext:  (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
			MaxIdleConns: 64, MaxIdleConnsPerHost: 8, IdleConnTimeout: 30 * time.Second,
		},
	}, nil
}

// destination accepts only IDs shaped like the locally generated IDs. The
// configured peer domain and port are never taken from an HTTP request.
func (routing *ReplicaRouting) destination(id string) (string, bool) {
	owner, nonce, ok := strings.Cut(id, ".")
	n, valid := strings.CutPrefix(nonce, "cn_")
	if !ok || !valid || len(n) != 32 || !strings.HasPrefix(owner, routing.prefix) ||
		len(owner) > 63 || !ordinal.MatchString(strings.TrimPrefix(owner, routing.prefix)) {
		return "", false
	}
	var raw [16]byte
	if _, err := hex.Decode(raw[:], []byte(n)); err != nil {
		return "", false
	}
	return owner, true
}

func (routing *ReplicaRouting) relay(w http.ResponseWriter, r *http.Request, owner string, body []byte) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	target := url.URL{Scheme: "http", Host: net.JoinHostPort(owner+"."+routing.domain+".", routing.port), Path: OwnerRPCPath}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, "invalid gateway route", http.StatusInternalServerError)
		return
	}
	for _, name := range []string{"Authorization", auth.IdentityHeader, "Content-Type", ConnectionHeader, "Traceparent", "Tracestate"} {
		if value := r.Header.Get(name); value != "" {
			req.Header.Set(name, value)
		}
	}
	resp, err := routing.transport.RoundTrip(req)
	if err != nil {
		http.Error(w, "connection owner unavailable", http.StatusServiceUnavailable)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if value := resp.Header.Get("Content-Type"); value != "" {
		w.Header().Set("Content-Type", value)
	}
	writer := http.NewResponseController(w)
	_ = writer.SetWriteDeadline(time.Now().Add(DefaultWriteTimeout))
	defer func() { _ = writer.SetWriteDeadline(time.Time{}) }()
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
