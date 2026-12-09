//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package k8s is the Test SDK's access to the local kind cluster that scripts/k8s-e2e.sh
// prepares. It drives the cluster with kubectl, as the Argo CD end-to-end suite does, so the
// platform module needs no Kubernetes client library, and it runs the fleet agent as a host
// process. Tests skip unless ROBOTELOS_K8S_CONTEXT names a kind context, and the package refuses
// any other context: a test must never touch a developer's real cluster.
package k8s

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Namespace is the namespace the operator manages in the end-to-end cluster.
const Namespace = "robotelos"

// StubRuntimeImage is the image loaded into the cluster by scripts/k8s-e2e.sh.
const StubRuntimeImage = "robotelos-stub-runtime:e2e"

// Cluster is the kind cluster, addressed by an explicit kubectl context.
type Cluster struct {
	T       testing.TB
	Context string
	// Kubeconfig is a private file that holds only this cluster, for processes that read
	// KUBECONFIG instead of taking a context flag.
	Kubeconfig string
}

// Require returns the cluster named by ROBOTELOS_K8S_CONTEXT, or skips the test when it is not configured.
func Require(tb testing.TB) *Cluster {
	tb.Helper()
	return requireContext(tb, "ROBOTELOS_K8S_CONTEXT")
}

// RequireNamed returns the cluster named by ROBOTELOS_K8S_CONTEXT_<NAME> (NONPROD or PROD for the two
// clusters of the journey), or skips the test when it is not configured.
func RequireNamed(tb testing.TB, name string) *Cluster {
	tb.Helper()
	return requireContext(tb, "ROBOTELOS_K8S_CONTEXT_"+name)
}

func requireContext(tb testing.TB, variable string) *Cluster {
	tb.Helper()
	ctxName := os.Getenv(variable)
	if ctxName == "" {
		tb.Skipf("%s is not set; run scripts/k8s-e2e.sh up (make test-k8s-e2e)", variable)
	}
	if !strings.HasPrefix(ctxName, "kind-") {
		tb.Fatalf("%s=%q is not a kind context; the end-to-end tests change and delete resources and run only on kind", variable, ctxName)
	}
	c := &Cluster{T: tb, Context: ctxName}
	out, err := c.run(nil, "config", "view", "--minify", "--flatten", "--context", ctxName)
	if err != nil {
		tb.Fatalf("the kind context %q is not usable: %v", ctxName, err)
	}
	c.Kubeconfig = filepath.Join(tb.TempDir(), "kubeconfig")
	if err := os.WriteFile(c.Kubeconfig, []byte(out), 0o600); err != nil {
		tb.Fatal(err)
	}
	if _, err := c.Kubectl("get", "crd", "agentruntimepools.runtime.robotelos.io"); err != nil {
		tb.Fatalf("the operator is not installed in %s (scripts/k8s-e2e.sh up): %v", ctxName, err)
	}
	return c
}

func (c *Cluster) run(stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "kubectl", args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Kubectl runs kubectl against the cluster and returns its standard output.
func (c *Cluster) Kubectl(args ...string) (string, error) {
	return c.run(nil, append([]string{"--context", c.Context}, args...)...)
}

// JSON reads one resource as a decoded object; found is false when it does not exist.
func (c *Cluster) JSON(kind, name string) (obj map[string]any, found bool) {
	c.T.Helper()
	out, err := c.Kubectl("-n", Namespace, "get", kind, name, "-o", "json", "--ignore-not-found")
	if err != nil {
		c.T.Fatalf("get %s/%s: %v", kind, name, err)
	}
	if strings.TrimSpace(out) == "" {
		return nil, false
	}
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		c.T.Fatalf("decode %s/%s: %v", kind, name, err)
	}
	return obj, true
}

// Path reads a nested value (for example "status", "readyReplicas") and reports whether it is set.
func Path(obj map[string]any, path ...string) (any, bool) {
	var cur any = obj
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// Number reads a nested numeric value, or 0 when it is not set.
func Number(obj map[string]any, path ...string) int {
	v, _ := Path(obj, path...)
	f, _ := v.(float64)
	return int(f)
}

// Eventually polls until check returns true, in the manner of the Argo CD fixtures: short
// intervals first, then a steady one, and a failure that names what it waited for.
func (c *Cluster) Eventually(timeout time.Duration, what string, check func() bool) {
	c.T.Helper()
	deadline := time.Now().Add(timeout)
	for wait := 50 * time.Millisecond; ; {
		if check() {
			return
		}
		if time.Now().After(deadline) {
			c.T.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(wait)
		if wait < time.Second {
			wait *= 2
		}
	}
}

// DeletePool removes a pool resource and waits until its children are gone, so that tests start
// clean. It is registered as cleanup by tests that create pools by hand.
func (c *Cluster) DeletePool(name string) {
	c.T.Helper()
	_, _ = c.Kubectl("-n", Namespace, "delete", "agentruntimepool", name, "--ignore-not-found", "--wait=true", "--timeout=60s")
}

// FleetAgent is the fleet agent binary running on the host against the cluster.
type FleetAgent struct {
	cmd  *exec.Cmd
	done chan struct{}
	mu   sync.Mutex
	log  bytes.Buffer
}

var (
	buildOnce sync.Once
	buildPath string
	buildErr  error
)

// BuildFleetAgent compiles operator/cmd/fleet-agent once per test run.
func BuildFleetAgent(tb testing.TB) string {
	tb.Helper()
	buildOnce.Do(func() {
		root, err := repoRoot()
		if err != nil {
			buildErr = err
			return
		}
		dir, err := os.MkdirTemp("", "robotelos-fleet-agent-") //nolint:usetesting // shared by every test of the run
		if err != nil {
			buildErr = err
			return
		}
		buildPath = filepath.Join(dir, "fleet-agent")
		cmd := exec.CommandContext(context.Background(), "go", "-C", filepath.Join(root, "operator"), "build", "-o", buildPath, "./cmd/fleet-agent")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("build fleet-agent: %w\n%s", err, out)
		}
	})
	if buildErr != nil {
		tb.Fatal(buildErr)
	}
	return buildPath
}

func repoRoot() (string, error) {
	out, err := exec.CommandContext(context.Background(), "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("find the repository root: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// AgentConfig says where a started fleet agent talks to and keeps its files.
type AgentConfig struct {
	Coordinator string // host:port of the control plane's gRPC fleet coordinator (empty for a WebSocket or SSE only agent)
	// Transport is auto, grpc, ws or sse, and URL the base URL of the fallback endpoints; both are
	// optional. Without them the agent speaks gRPC to Coordinator.
	Transport  string
	URL        string
	Credential string
	ReleaseDir string
	CacheDir   string
	// DataDatabaseURL, when set, makes the agent activate releases in that data database instead of
	// in ReleaseDir (ADR 0013).
	DataDatabaseURL string
	// RevokerDatabaseURL, when set, is the data database as a login that is a member of
	// robotelos_secret_revoker only; the agent then writes the secret revocations of its snapshot
	// there. Without it the agent reports every revocation UNRESOLVED.
	RevokerDatabaseURL string
	// CAFile, CertFile and KeyFile turn on TLS with a client certificate. Without them the agent
	// connects in plain text, which its configuration allows only to a loopback coordinator.
	CAFile, CertFile, KeyFile string
}

// StartFleetAgent runs the fleet agent as a host process. It is stopped by cleanup, and by Stop.
func (c *Cluster) StartFleetAgent(cfg AgentConfig) *FleetAgent {
	c.T.Helper()
	bin := BuildFleetAgent(c.T)
	credFile := filepath.Join(c.T.TempDir(), "credential")
	if err := os.WriteFile(credFile, []byte(cfg.Credential), 0o600); err != nil {
		c.T.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = append(os.Environ(),
		"KUBECONFIG="+c.Kubeconfig,
		"ROBOTELOS_FLEET_CREDENTIAL_FILE="+credFile,
		"ROBOTELOS_FLEET_CACHE_DIR="+cfg.CacheDir, "ROBOTELOS_FLEET_NAMESPACE="+Namespace)
	if cfg.Coordinator != "" {
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_ADDR="+cfg.Coordinator)
	}
	if cfg.Transport != "" {
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_TRANSPORT="+cfg.Transport)
	}
	if cfg.URL != "" {
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_URL="+cfg.URL)
	}
	if cfg.DataDatabaseURL != "" {
		dbFile := filepath.Join(c.T.TempDir(), "data-database-url")
		if err := os.WriteFile(dbFile, []byte(cfg.DataDatabaseURL), 0o600); err != nil {
			c.T.Fatal(err)
		}
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE="+dbFile)
	} else {
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_RELEASE_DIR="+cfg.ReleaseDir)
	}
	if cfg.RevokerDatabaseURL != "" {
		revokerFile := filepath.Join(c.T.TempDir(), "revoker-database-url")
		if err := os.WriteFile(revokerFile, []byte(cfg.RevokerDatabaseURL), 0o600); err != nil {
			c.T.Fatal(err)
		}
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE="+revokerFile)
	}
	if cfg.CAFile == "" {
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_INSECURE=true")
	} else {
		cmd.Env = append(cmd.Env, "ROBOTELOS_FLEET_CA_FILE="+cfg.CAFile, "ROBOTELOS_FLEET_CERT_FILE="+cfg.CertFile, "ROBOTELOS_FLEET_KEY_FILE="+cfg.KeyFile)
	}
	a := &FleetAgent{cmd: cmd, done: make(chan struct{})}
	w := &lockedWriter{a: a}
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		cancel()
		c.T.Fatalf("start fleet-agent: %v", err)
	}
	go func() { _ = cmd.Wait(); close(a.done) }()
	stop := func() { cancel(); <-a.done }
	c.T.Cleanup(func() {
		stop()
		if c.T.Failed() {
			c.T.Logf("fleet-agent log:\n%s", a.Log())
		}
	})
	return a
}

// Stop ends the agent and waits for it to exit.
func (a *FleetAgent) Stop() {
	_ = a.cmd.Process.Kill()
	<-a.done
}

// Log returns what the agent has written so far.
func (a *FleetAgent) Log() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.log.String()
}

type lockedWriter struct{ a *FleetAgent }

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.a.mu.Lock()
	defer w.a.mu.Unlock()
	return w.a.log.Write(p)
}
