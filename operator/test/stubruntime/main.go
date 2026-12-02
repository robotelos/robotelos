// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command stubruntime stands in for a runtime worker in the Kubernetes end-to-end tests. It
// serves what the operator's pod template expects (/healthz and /readyz on 8081, and a TCP
// listener on the runtime port 9090) and does nothing else, so the tests need no engine image.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

func main() {
	if err := run(":8081", ":9090"); err != nil {
		log.Fatal(err)
	}
}

func run(probeAddr, runtimeAddr string) error {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux.HandleFunc("/healthz", ok)
	mux.HandleFunc("/readyz", ok)
	var listen net.ListenConfig
	l, err := listen.Listen(context.Background(), "tcp", runtimeAddr)
	if err != nil {
		return fmt.Errorf("listen for runtime traffic: %w", err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	srv := &http.Server{Addr: probeAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		return fmt.Errorf("serve runtime probes: %w", err)
	}
	return nil
}
