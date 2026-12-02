// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import "net/http"

// ProbeHandler serves the HTTP liveness and readiness endpoints that platform
// probes call. The gRPC service does not serve these, matching how Agent
// Substrate and Google AX expose probes beside their gRPC services.
func ProbeHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return mux
}
