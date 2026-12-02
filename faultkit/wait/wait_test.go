// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package wait_test

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
)

// failRecorder is a testing.TB that records Fatalf instead of ending the test.
type failRecorder struct {
	testing.TB
	msg atomic.Value
}

func (f *failRecorder) Helper() {}
func (f *failRecorder) Fatalf(format string, args ...any) {
	f.msg.Store(fmt.Sprintf(format, args...))
	panic(f) // stops the wait, as Fatalf stops a test
}

func (f *failRecorder) failed(run func()) (msg string, failed bool) {
	defer func() {
		if r := recover(); r == f {
			msg, failed = f.msg.Load().(string), true
		} else if r != nil {
			panic(r)
		}
	}()
	run()
	return "", false
}

func TestEventuallyReturnsWhenTheConditionHolds(t *testing.T) {
	var n atomic.Int32
	wait.Eventually(t, "the third poll", time.Second, func() bool { return n.Add(1) >= 3 })
}

func TestEventuallyFailsWithTheReason(t *testing.T) {
	f := &failRecorder{TB: t}
	msg, failed := f.failed(func() { wait.Eventually(f, "the moon to fall", 30*time.Millisecond, func() bool { return false }) })
	if !failed || msg == "" || !contains(msg, "the moon to fall") {
		t.Fatalf("want a failure naming what was awaited, got failed=%v %q", failed, msg)
	}
}

func TestConsistentlyHoldsForTheWholeWindow(t *testing.T) {
	start := time.Now()
	wait.Consistently(t, "always true", 40*time.Millisecond, func() bool { return true })
	if time.Since(start) < 40*time.Millisecond {
		t.Fatal("Consistently returned before its window ended")
	}
}

func TestConsistentlyFailsAsSoonAsTheConditionBreaks(t *testing.T) {
	f := &failRecorder{TB: t}
	var n atomic.Int32
	msg, failed := f.failed(func() { wait.Consistently(f, "a single reply", time.Second, func() bool { return n.Add(1) < 3 }) })
	if !failed || !contains(msg, "a single reply") {
		t.Fatalf("want a failure naming the broken condition, got failed=%v %q", failed, msg)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
