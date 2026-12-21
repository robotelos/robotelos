// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package testkit

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

type fakeTB struct {
	helpers  int
	errors   []string
	failNows int
}

func (f *fakeTB) Helper() { f.helpers++ }

func (f *fakeTB) Errorf(format string, args ...any) {
	f.errors = append(f.errors, fmt.Sprintf(format, args...))
}

func (f *fakeTB) FailNow() { f.failNows++ }

func TestWaitForReturnsWhenConditionHolds(t *testing.T) {
	var flag atomic.Bool
	go func() {
		time.Sleep(20 * time.Millisecond)
		flag.Store(true)
	}()
	fake := &fakeTB{}
	WaitFor(fake, 5*time.Second, flag.Load)
	if len(fake.errors) != 0 || fake.failNows != 0 {
		t.Fatalf("errors=%v failNows=%d, want none", fake.errors, fake.failNows)
	}
	if fake.helpers == 0 {
		t.Fatal("Helper was not called")
	}
}

func TestWaitForFailsOnTimeout(t *testing.T) {
	fake := &fakeTB{}
	const timeout = 50 * time.Millisecond
	WaitFor(fake, timeout, func() bool { return false })
	if len(fake.errors) != 1 || fake.failNows != 1 {
		t.Fatalf("errors=%v failNows=%d, want exactly one each", fake.errors, fake.failNows)
	}
	if want := "condition not met within " + timeout.String(); fake.errors[0] != want {
		t.Fatalf("error = %q, want %q", fake.errors[0], want)
	}
}

func TestWaitForUsesMessageOnTimeout(t *testing.T) {
	fake := &fakeTB{}
	WaitFor(fake, 20*time.Millisecond, func() bool { return false }, "queue", " empty")
	if len(fake.errors) != 1 || fake.errors[0] != "queue empty" {
		t.Fatalf("errors=%v, want [queue empty]", fake.errors)
	}
}

func TestWaitForRunsConditionOnCallerGoroutine(t *testing.T) {
	defer func() {
		if r := recover(); r != "from cond" {
			t.Fatalf("recovered %v, want the panic from cond", r)
		}
	}()
	WaitFor(&fakeTB{}, time.Second, func() bool { panic("from cond") })
	t.Fatal("WaitFor returned without panicking")
}
