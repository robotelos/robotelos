// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package observeingress is the signed door through which a source outside tells Robotelos that something changed (ADR 0052
// decision 3, robotelos/robotelos#834). A source has a secret per account. It signs each delivery with HMAC-SHA256 over the
// timestamp, the source, the account, its delivery id and the body; the ingress checks the signature against the secrets of that
// source and account, refuses a timestamp outside the window, and puts the event in the engine's inbox with the account the secret
// belongs to. A delivery id that arrives again is stored once. Nothing here decides or wakes: the engine records the event and
// wakes the runs that watch its key, and a run still decides from its own read (decision 2).
package observeingress

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Path is the route prefix: POST /v1/observations/{source}/{account}.
const Path = "/v1/observations/"

// The headers of a delivery.
const (
	HeaderTimestamp = "Robotelos-Timestamp" // unix seconds
	HeaderDelivery  = "Robotelos-Delivery"  // the source's id of this delivery
	HeaderSignature = "Robotelos-Signature" // "v1=<hex>", several separated by commas while a secret rotates
)

// Window is how far a timestamp may lie from the clock of the ingress, either way.
const Window = 5 * time.Minute

// MaxBody bounds a delivery's body: a key, a version and a value of at most engine.MaxObservationValue.
const MaxBody = engine.MaxObservationValue + 1024

// Keys gives the secrets with which a source signs for an account; none when the pair is unknown.
type Keys interface {
	Secrets(source, account string) ([][]byte, error)
}

// Receiver stores a verified delivery: engine.Receive on the gateway's database role.
type Receiver func(ctx context.Context, d engine.Delivery) (stored bool, err error)

// Handler serves POST {Path}{source}/{account}. now is the clock; nil is time.Now.
func Handler(keys Keys, receive Receiver, now func() time.Time, logger *slog.Logger) http.Handler {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+Path+"{source}/{account}", func(w http.ResponseWriter, r *http.Request) {
		source, account := r.PathValue("source"), r.PathValue("account")
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
		if err != nil {
			answer(w, http.StatusRequestEntityTooLarge, "the body is too large")
			return
		}
		delivery, stamp := r.Header.Get(HeaderDelivery), r.Header.Get(HeaderTimestamp)
		ts, err := strconv.ParseInt(stamp, 10, 64)
		if delivery == "" || err != nil {
			answer(w, http.StatusBadRequest, "a delivery needs the headers "+HeaderDelivery+" and "+HeaderTimestamp)
			return
		}
		// One answer for every failure of trust, so that a caller learns nothing about which sources and accounts exist.
		if d := now().Sub(time.Unix(ts, 0)); d > Window || d < -Window {
			answer(w, http.StatusUnauthorized, "the delivery is not signed by a known source")
			return
		}
		secrets, err := keys.Secrets(source, account)
		if err != nil {
			logger.Error("observation ingress cannot read its keys", "error", err)
			answer(w, http.StatusServiceUnavailable, "the ingress cannot check signatures now")
			return
		}
		if !signedBy(secrets, r.Header.Get(HeaderSignature), stamp, source, account, delivery, body) {
			answer(w, http.StatusUnauthorized, "the delivery is not signed by a known source")
			return
		}
		var in struct {
			Key     string          `json:"key"`
			Version *int64          `json:"version"`
			Value   json.RawMessage `json:"value"`
		}
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || in.Version == nil {
			answer(w, http.StatusBadRequest, "the body is {\"key\": ..., \"version\": ..., \"value\": {...}}")
			return
		}
		stored, err := receive(r.Context(), engine.Delivery{
			AccountID: account, Key: in.Key, Version: *in.Version, Value: in.Value, Source: source, ID: delivery,
		})
		switch {
		case errors.Is(err, engine.ErrBadObservation):
			answer(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "engine: "))
		case err != nil:
			logger.Error("observation ingress cannot store a delivery", "source", source, "error", err)
			answer(w, http.StatusServiceUnavailable, "the delivery was not stored: send it again")
		case !stored:
			answer(w, http.StatusOK, "duplicate")
		default:
			answer(w, http.StatusAccepted, "accepted")
		}
	})
	return mux
}

// Sign is the signature a source sends for a delivery: "v1=" and the hex HMAC-SHA256.
func Sign(secret []byte, timestamp, source, account, delivery string, body []byte) string {
	return "v1=" + hex.EncodeToString(mac(secret, timestamp, source, account, delivery, body))
}

func mac(secret []byte, timestamp, source, account, delivery string, body []byte) []byte {
	h := hmac.New(sha256.New, secret)
	_, _ = fmt.Fprintf(h, "v1:%s:%s:%s:%s:", timestamp, source, account, delivery)
	_, _ = h.Write(body)
	return h.Sum(nil)
}

// signedBy says that one of the signatures in the header was made with one of the secrets.
func signedBy(secrets [][]byte, header, timestamp, source, account, delivery string, body []byte) bool {
	for sig := range strings.SplitSeq(header, ",") {
		hexSig, ok := strings.CutPrefix(strings.TrimSpace(sig), "v1=")
		if !ok {
			continue
		}
		got, err := hex.DecodeString(hexSig)
		if err != nil {
			continue
		}
		for _, s := range secrets {
			if hmac.Equal(got, mac(s, timestamp, source, account, delivery, body)) {
				return true
			}
		}
	}
	return false
}

func answer(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}
