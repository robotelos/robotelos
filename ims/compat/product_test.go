// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package compat

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

const (
	productPackage = "github.com/robotelos/robotelos/cmd/robotelos-ims-as"
	// buildWait is enough for a build with an empty build cache on a slow machine.
	buildWait = 5 * time.Minute
	// readyWait is for the start of a program that only opens two sockets. A virus scanner can hold a new file for
	// seconds.
	readyWait = 20 * time.Second
	// readyPoll is short, because the program is normally ready at once.
	readyPoll = 20 * time.Millisecond
	// startAttempts is for a free port that another program takes before the product opens it. Twice in a row is
	// already unlikely.
	startAttempts = 3
)

// productPath is the program that TestMain built.
var productPath string

func TestMain(m *testing.M) { os.Exit(buildAndRun(m)) }

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "robotelos-ims-as-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	productPath = filepath.Join(dir, "robotelos-ims-as")
	if runtime.GOOS == "windows" {
		productPath += ".exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), buildWait)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", productPath, productPackage).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build %s: %v\n%s", productPackage, err, output)
		return 1
	}
	return m.Run()
}

// productSources are the files and directories whose change needs a new run. go test notices what a test opens, but not that it
// runs a program built from it, and would repeat an old result.
var productSources = []string{"../app", "../internal/isc", "../../cmd/robotelos-ims-as", "../../internal/version", "../../go.mod"}

// startProduct runs the program as the server of the bench until the test ends.
func startProduct(t *testing.T, b *bench) {
	t.Helper()
	for attempt := 1; ; attempt++ {
		err := tryProduct(t, b)
		if err == nil {
			return
		}
		var exit *exec.ExitError
		if attempt == startAttempts || !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatal(err)
		}
		t.Logf("start %d: %v", attempt, err)
	}
}

// tryProduct starts the program on free ports. If the program ends before it is ready, the error wraps its
// *exec.ExitError.
func tryProduct(t *testing.T, b *bench) error {
	t.Helper()
	free := listenLoopback(t)
	b.server = portOf(free)
	_ = free.Close()
	health := freeTCPAddress(t)

	var output bytes.Buffer // read only after the program has ended
	cmd := exec.CommandContext(t.Context(), productPath)
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.Env = []string{
		"ROBOTELOS_IMS_AS_LISTEN=" + b.server.String(),
		"ROBOTELOS_IMS_AS_HOST=" + ownHost,
		"ROBOTELOS_IMS_AS_PEERS=core.example.com=" + b.address(core),
		"ROBOTELOS_IMS_AS_INSECURE_UDP=true",
		"ROBOTELOS_IMS_AS_HEALTH_LISTEN=" + health,
	}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot")) // sockets need it
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the product: %w", err)
	}
	var exit error
	exited := make(chan struct{})
	go func() {
		exit = cmd.Wait()
		close(exited)
	}()
	stop := func() {
		_ = cmd.Process.Kill() // Windows knows no other signal
		<-exited
	}

	deadline := time.After(readyWait)
	for !isReady(t.Context(), "http://"+health+"/readyz") {
		select {
		case <-exited:
			return fmt.Errorf("the product ended before it was ready: %w\n%s", exit, &output)
		case <-deadline:
			stop()
			return fmt.Errorf("the product was not ready after %s\n%s", readyWait, &output)
		case <-time.After(readyPoll):
		}
	}
	t.Cleanup(func() {
		stop()
		if t.Failed() {
			t.Logf("output of the product:\n%s", &output)
		}
	})
	return nil
}

func freeTCPAddress(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

func isReady(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Second) // a loopback request that hangs is repeated
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// unexpected compares an observation with the deviation that the catalog lists for the case, "" if it lists none. It
// returns "" if the two agree.
func unexpected(observation, deviation string) string {
	switch {
	case observation == deviation:
		return ""
	case observation == "":
		return "passes, but the catalog lists the deviation " + deviation
	case deviation == "":
		return "fails with " + observation
	default:
		return "fails with " + observation + ", but the catalog lists " + deviation
	}
}

// TestProduct runs every case against the program. A failure that the catalog does not list fails the test, and so does
// a listed one that does not occur any more.
func TestProduct(t *testing.T) {
	for _, path := range productSources {
		source, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_ = source.Close()
	}
	deviations := loadCatalog(t).Deviations
	b := newBench(t)
	startProduct(t, b)
	for _, c := range cases {
		observation, err := runCase(t.Context(), b, c)
		if err != nil {
			t.Fatalf("broken test: %v", err)
		}
		listed := ""
		if i := slices.IndexFunc(deviations, func(d telephony.Deviation) bool { return d.Case == c.id }); i >= 0 {
			listed = deviations[i].Observation
		}
		if problem := unexpected(observation, listed); problem != "" {
			t.Errorf("%s %s", c.id, problem)
			continue
		}
		t.Logf("%s: %s", c.id, cmp.Or(observation, "pass"))
	}
	if err := closingExchange(t.Context(), b, cases[len(cases)-1].id); err != nil {
		t.Errorf("closing exchange: %v", err)
	}
}

func TestOnlyTheListedFailureIsExpected(t *testing.T) {
	for _, test := range []struct {
		observation, deviation string
		expected               bool
	}{
		{"", "", true},
		{"500-at-core", "500-at-core", true},
		{"500-at-core", "", false},
		{"500-at-core", "483-at-core", false},
		{"", "500-at-core", false},
	} {
		if got := unexpected(test.observation, test.deviation); (got == "") != test.expected {
			t.Errorf("observation %q with deviation %q: %q", test.observation, test.deviation, got)
		}
	}
}
