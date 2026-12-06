// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

var measure = flag.Bool("measure", false, "build the binary and report size and cold start")

// TestMeasure builds with -ldflags="-s -w", reports the size, then starts the
// binary and reports the time from process start to the first 200.
func TestMeasure(t *testing.T) {
	if !*measure {
		t.Skip("pass -measure to run")
	}
	exe := filepath.Join(t.TempDir(), "web-embed.exe")
	if out, err := exec.Command("go", "build", "-ldflags=-s -w", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	st, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("binary size: %d bytes (%.2f MiB)", st.Size(), float64(st.Size())/(1<<20))

	for i := 0; i < 5; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		start := time.Now()
		cmd := exec.Command(exe, "-listen", addr)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var first time.Duration
		for first == 0 && time.Since(start) < 10*time.Second {
			if resp, err := http.Get("http://" + addr + "/"); err == nil {
				resp.Body.Close()
				if resp.StatusCode == 200 {
					first = time.Since(start)
				}
			} else {
				time.Sleep(time.Millisecond)
			}
		}
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		if first == 0 {
			t.Fatal("no 200 within 10s")
		}
		t.Logf("run %d: cold start to first 200: %v", i+1, first)
	}
}
