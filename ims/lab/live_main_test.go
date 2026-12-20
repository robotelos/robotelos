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
	"strings"
	"testing"
)

// live is the prepared lab: its subscribers are registered. All calls use it.
var live *labUnderTest

// labUnderTest is the lab with what the tests of this run have found.
type labUnderTest struct {
	*liveLab
	calls   map[string]call // the calls of this run by their case
	results *results
	ran     map[string]bool // the tests that used the lab
}

// completeRun are the tests of a run without -run. Each of them must run.
var completeRun = []string{"TestCalls", "TestRegistrationThroughTheICSCF", "TestRegistrationEventOverUDP"}

// usedBy notes that this test used the lab.
func (l *labUnderTest) usedBy(test string) {
	name, _, _ := strings.Cut(test, "/")
	l.ran[name] = true
}

// TestMain prepares the lab once for all calls. That uses the lab up, so every run needs a fresh one.
func TestMain(m *testing.M) {
	flag.Parse()
	if err := runTests(m); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func runTests(m *testing.M) error {
	only := flag.Lookup("test.run").Value
	complete := only.String() == ""
	if complete { // without this the tests of the checks run too
		if err := only.Set("^(" + strings.Join(completeRun, "|") + ")$"); err != nil {
			return fmt.Errorf("choose the tests: %w", err)
		}
	}
	var err error
	if live, err = openLabUnderTest(); err != nil {
		return err
	}
	fmt.Println(live.results.describe())
	if err := live.prepare(context.Background()); err != nil {
		return fmt.Errorf("prepare the lab: %w", err)
	}
	if status := m.Run(); status != 0 {
		return errors.New("see the messages above, and the files in " + live.directory)
	}
	if len(live.ran) == 0 {
		return errors.New("no test used the lab, so nothing is proved: is the name after -run right?")
	}
	for _, name := range completeRun {
		if complete && !live.ran[name] {
			return errors.New("a complete run needs " + name + ", and it did not run: has the test another name now?")
		}
	}
	if missing := live.results.missingCases(); complete && len(missing) > 0 {
		return fmt.Errorf("a complete run needs every case, and these did not run: %s", strings.Join(missing, ", "))
	}
	fmt.Println(live.results.describe())
	return nil
}

// openLabUnderTest starts the result file before anything can fail.
func openLabUnderTest() (*labUnderTest, error) {
	l, err := openLab(profiles)
	if err != nil {
		return nil, err
	}
	program, err := os.ReadFile(serverProgram)
	if err != nil {
		return nil, fmt.Errorf("read the Application Server: %w", err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(program))
	fmt.Println("Application Server under test: SHA-256", digest)
	results, err := openResults(l.directory, os.Getenv("ROBOTELOS_COMMIT"), digest, "/opt/ims-lab")
	return &labUnderTest{liveLab: l, calls: make(map[string]call), results: results, ran: make(map[string]bool)}, err
}
