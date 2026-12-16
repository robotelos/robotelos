// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package operatorapp

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/clikit"
)

// parse runs the operator command with args and a start that only records the config, so no manager starts.
func parse(t *testing.T, args ...string) (code int, c config, started bool, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := newCommand(func(got config) error {
		c, started = got, true
		return nil
	})
	code = clikit.Run(context.Background(), cmd, args, &out, &errOut)
	return code, c, started, out.String(), errOut.String()
}

func TestTheDefaultsAreKept(t *testing.T) {
	code, c, started, _, errOut := parse(t, "--namespace", "robotelos")
	want := config{namespace: "robotelos", metricsAddr: ":8080", probeAddr: ":8081", leaderElection: true, leaderID: "runtime-operator.runtime.robotelos.io"}
	if code != 0 || !started || c != want {
		t.Fatalf("code %d started %v config %+v stderr %q, want 0 and %+v", code, started, c, errOut, want)
	}
}

// The Helm chart (deploy/helm/robotelos-data/templates/operator.yaml) and the e2e manifest
// (operator/config/e2e/operator.yaml) start the operator with exactly these arguments. The Kubernetes e2e test does
// not run in CI, so this test is what keeps them working.
func TestTheArgumentsOfTheDeployManifestsParse(t *testing.T) {
	code, c, started, _, errOut := parse(t, "--namespace=robotelos", "--leader-elect=true")
	if code != 0 || !started || c.namespace != "robotelos" || !c.leaderElection {
		t.Fatalf("code %d started %v config %+v stderr %q", code, started, c, errOut)
	}
}

func TestEveryFlagIsRead(t *testing.T) {
	code, c, _, _, errOut := parse(t, "--namespace", "n", "--metrics-bind-address", "0", "--health-probe-bind-address", "127.0.0.1:9", "--leader-elect=false", "--leader-election-id", "lease")
	want := config{namespace: "n", metricsAddr: "0", probeAddr: "127.0.0.1:9", leaderElection: false, leaderID: "lease"}
	if code != 0 || c != want {
		t.Fatalf("code %d config %+v stderr %q, want %+v", code, c, errOut, want)
	}
	if code, c, _, _, _ := parse(t, "--namespace", "n", "--leader-elect"); code != 0 || !c.leaderElection {
		t.Fatalf("--leader-elect alone: code %d leader election %v", code, c.leaderElection)
	}
	// Without leader election the lease name is not needed.
	if code, _, _, _, errOut := parse(t, "--namespace", "n", "--leader-elect=false", "--leader-election-id", ""); code != 0 {
		t.Fatalf("no leader election and no id: code %d stderr %q", code, errOut)
	}
}

func TestAnInvalidConfigIsAUsageMistakeAndEveryProblemIsReported(t *testing.T) {
	code, _, started, out, errOut := parse(t, "--health-probe-bind-address", "nonsense", "--metrics-bind-address", "also bad")
	if code != 2 || started || out != "" {
		t.Fatalf("code %d started %v stdout %q, want 2, no start and nothing on stdout", code, started, out)
	}
	for _, want := range []string{"--namespace is required: the operator is scoped to one namespace", "--health-probe-bind-address", "--metrics-bind-address", "--help"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr does not mention %q: %q", want, errOut)
		}
	}
	if code, _, started, _, errOut := parse(t, "--namespace", "m", "--leader-election-id", ""); code != 2 || started || !strings.Contains(errOut, "--leader-election-id must not be empty") {
		t.Fatalf("leader election without an id: code %d started %v stderr %q", code, started, errOut)
	}
}

func TestAMissingNamespaceExitsTwoOnce(t *testing.T) {
	code, _, started, _, errOut := parse(t)
	if code != 2 || started {
		t.Fatalf("code %d started %v, want 2 and no start", code, started)
	}
	if n := strings.Count(errOut, "--namespace is required"); n != 1 {
		t.Fatalf("the message is printed %d times: %q", n, errOut)
	}
}

func TestFlagMistakesExitTwoWithoutStarting(t *testing.T) {
	for _, args := range [][]string{
		{"--namespace", "n", "--bogus"},
		{"-namespace=n"}, // a long flag with one dash, which the old flag package accepted
		{"--namespace", "n", "extra"},
		{"--namespace", "n", "--leader-elect", "false"}, // the value of a bool flag needs =
		{"--namespace"},
	} {
		code, _, started, out, errOut := parse(t, args...)
		if code != 2 || started || out != "" || !strings.Contains(errOut, "robotelos-operator: ") {
			t.Errorf("args %q: code %d started %v stdout %q stderr %q, want 2 and the error on stderr", args, code, started, out, errOut)
		}
	}
}

func TestHelpExitsZeroWithoutStarting(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		code, _, started, out, errOut := parse(t, flag)
		if code != 0 || started || !strings.Contains(out, "--leader-elect") || errOut != "" {
			t.Errorf("%s: code %d started %v stdout %q stderr %q, want 0 and the flags on stdout", flag, code, started, out, errOut)
		}
	}
}

func TestAFailingStartExitsOne(t *testing.T) {
	var errOut bytes.Buffer
	cmd := newCommand(func(config) error { return errors.New("manager broke") })
	code := clikit.Run(context.Background(), cmd, []string{"--namespace", "n"}, &bytes.Buffer{}, &errOut)
	if code != 1 || errOut.String() != "robotelos-operator: manager broke\n" {
		t.Fatalf("code %d stderr %q, want 1 and the error once", code, errOut.String())
	}
}
