// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
	harness "github.com/robotelos/robotelos/harness/internal"
	"github.com/robotelos/robotelos/harness/operations"
	"github.com/robotelos/robotelos/harness/wasmhost"
)

// Transport 1: the runtime called directly in the same process.
func TestConformanceInProcess(t *testing.T) {
	Run(t, harness.NewRuntime(operations.Default()))
}

// Transport 2: the harness binary as its own process, reached over TCP with
// gRPC and probed over HTTP. This is the process a plain pod runs.
func TestConformanceProcessOverGRPC(t *testing.T) {
	binary := buildGo(t, "github.com/robotelos/robotelos/harness/cmd/harness", nil)
	grpcAddr, probeAddr := freeAddr(t), freeAddr(t)

	cmd := exec.CommandContext(t.Context(), binary)
	cmd.Env = append(os.Environ(), "HARNESS_GRPC_ADDR="+grpcAddr, "HARNESS_HTTP_ADDR="+probeAddr)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	waitReady(t, "http://"+probeAddr+"/readyz")

	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	Run(t, harness.NewClientFromRPC(harnessv1.NewHarnessClient(conn)))
}

// Transport 3: the same runtime compiled to WASI, run under wazero, and reached
// over stdin and stdout with the same protobuf messages.
func TestConformanceWASI(t *testing.T) {
	module := buildGo(t, "github.com/robotelos/robotelos/harness/cmd/harness-wasm", []string{"GOOS=wasip1", "GOARCH=wasm"})
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	transport, err := wasmhost.New(context.Background(), wasm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close(context.Background()) })
	Run(t, harness.NewClientFromRPC(transport))
}

var (
	buildMu    sync.Mutex
	buildCache = map[string]string{}
)

// buildGo compiles a package once per test binary and returns the output path.
func buildGo(t *testing.T, pkg string, extraEnv []string) string {
	t.Helper()
	buildMu.Lock()
	defer buildMu.Unlock()
	if out, ok := buildCache[pkg+fmt.Sprint(extraEnv)]; ok {
		return out
	}
	dir := t.TempDir()
	out := filepath.Join(dir, filepath.Base(pkg))
	targetOS := runtime.GOOS
	for _, entry := range extraEnv {
		if value, ok := strings.CutPrefix(entry, "GOOS="); ok {
			targetOS = value
		}
	}
	switch targetOS {
	case "windows":
		out += ".exe"
	case "wasip1":
		out += ".wasm"
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", out, pkg)
	cmd.Env = append(os.Environ(), extraEnv...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, output)
	}
	buildCache[pkg+fmt.Sprint(extraEnv)] = out
	return out
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s not ready", url)
}

var _ execution.Harness = (*harness.Client)(nil)
