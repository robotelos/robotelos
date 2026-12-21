//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgtest

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

// fakeStart counts the starts and stops instead of running a container.
type fakeStart struct {
	err           error
	starts, stops int
}

func (f *fakeStart) start(context.Context) (string, func() error, error) {
	f.starts++
	if f.err != nil {
		return "", nil, f.err
	}
	return "postgres://fake", func() error { f.stops++; return nil }, nil
}

func TestAFailedStartFailsEveryCaller(t *testing.T) {
	t.Setenv(envURL, "")
	f := &fakeStart{err: errors.New("no Docker")}
	s := &server{start: f.start}
	s.serve(func() int {
		for caller := 1; caller <= 3; caller++ {
			if u, err := s.baseURL(); !errors.Is(err, f.err) || u != "" {
				t.Errorf("caller %d: %q, %v; want the error of the start", caller, u, err)
			}
		}
		return 0
	})
	if f.starts != 1 {
		t.Fatalf("starts = %d, want 1", f.starts)
	}
}

func TestOneServerIsStartedLazilyAndStoppedAfterTheTests(t *testing.T) {
	t.Setenv(envURL, "")
	f := &fakeStart{}
	s := &server{start: f.start}
	code := s.serve(func() int {
		if f.starts != 0 {
			t.Errorf("started before the first call")
		}
		for range 2 {
			if u, err := s.baseURL(); err != nil || u != "postgres://fake" {
				t.Errorf("%q, %v", u, err)
			}
		}
		if got := os.Getenv(envURL); got != "postgres://fake" {
			t.Errorf("%s for child processes = %q", envURL, got)
		}
		if f.stops != 0 {
			t.Errorf("stopped while the tests run")
		}
		return 7
	})
	if code != 7 || f.starts != 1 || f.stops != 1 {
		t.Fatalf("code %d, starts %d, stops %d; want 7, 1, 1", code, f.starts, f.stops)
	}
}

func TestWithoutRunThereIsAClearError(t *testing.T) {
	t.Setenv(envURL, "")
	f := &fakeStart{}
	_, err := (&server{start: f.start}).baseURL()
	if err == nil || !strings.Contains(err.Error(), "call pgtest.Run from TestMain") || f.starts != 0 {
		t.Fatalf("err = %v, starts = %d", err, f.starts)
	}
}

func TestACallerNamedDatabaseIsUsedAsItIs(t *testing.T) {
	t.Setenv(envURL, "postgres://named")
	f := &fakeStart{}
	if u, err := (&server{start: f.start}).baseURL(); err != nil || u != "postgres://named" || f.starts != 0 {
		t.Fatalf("%q, %v, starts = %d", u, err, f.starts)
	}
}
