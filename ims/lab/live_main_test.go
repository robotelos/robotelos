//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// live is the prepared lab: its subscribers are registered. All calls use it.
var live *liveLab

// liveLab knows the addresses of the lab, its subscribers and the directory of this run.
type liveLab struct {
	directory                           string
	domain                              string
	runnerIP, pyhssIP, pcscfIP, scscfIP string
	subscribers                         map[string]subscriber
	calls                               map[string]call // the calls of this run by their case
	results                             *results
}

func (l *liveLab) file(name string) string { return filepath.Join(l.directory, name) }

// TestMain prepares the lab once for all calls. That uses the lab up, so every run needs a fresh one.
func TestMain(m *testing.M) {
	flag.Parse()
	if err := runTests(m); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func runTests(m *testing.M) error {
	var err error
	if live, err = openLab(); err != nil {
		return err
	}
	fmt.Println(live.results.describe())
	if err := live.prepare(context.Background()); err != nil {
		return fmt.Errorf("prepare the lab: %w", err)
	}
	if status := m.Run(); status != 0 {
		return errors.New("see the messages above, and the files in " + live.directory)
	}
	if len(live.results.seen) == 0 {
		return errors.New("no call was placed, so nothing is proved: is the name after -run right?")
	}
	fmt.Println(live.results.describe())
	return nil
}

// openLab reads the settings of the container, and starts the result file before anything can fail.
func openLab() (*liveLab, error) {
	l := &liveLab{subscribers: make(map[string]subscriber), calls: make(map[string]call)}
	var mcc, mnc string
	for name, value := range map[string]*string{
		"IMS_LAB_RUN": &l.directory, "RUNNER_IP": &l.runnerIP, "PYHSS_IP": &l.pyhssIP, "PCSCF_IP": &l.pcscfIP,
		"SCSCF_IP": &l.scscfIP, "MCC": &mcc, "MNC": &mnc,
	} {
		if *value = os.Getenv(name); *value == "" {
			return nil, errors.New(name + " is not set: these tests run in the lab, with 'ims-lab-test go' (deploy/ims-lab/README.md)")
		}
	}
	l.domain = "ims.mnc" + strings.Repeat("0", max(0, 3-len(mnc))) + mnc + ".mcc" + mcc + ".3gppnetwork.org"
	for i, p := range profiles {
		l.subscribers[p.name] = newSubscriber(p, mcc+mnc, i)
	}
	program, err := os.ReadFile(serverProgram)
	if err != nil {
		return nil, fmt.Errorf("read the Application Server: %w", err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(program))
	fmt.Println("Application Server under test: SHA-256", digest)
	l.results, err = openResults(l.directory, os.Getenv("ROBOTELOS_COMMIT"), digest, "/opt/ims-lab")
	return l, err
}
