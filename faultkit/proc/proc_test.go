// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proc_test

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proc"
)

const modeEnv = "FAULTKIT_PROC_TEST_MODE"

// TestHelperWorker is the child. It echoes each stdin line as "ECHO <line>".
func TestHelperWorker(t *testing.T) {
	if os.Getenv(modeEnv) == "" {
		t.Skip("helper process only")
	}
	fmt.Println("READY")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		fmt.Println("ECHO " + sc.Text())
	}
	select {} // stdin closed: wait to be killed
}

func TestWorkerTalksAndIsKilled(t *testing.T) {
	w := proc.Start(t, proc.Options{TestRun: "TestHelperWorker", Env: []string{modeEnv + "=echo"}})
	w.Expect(t, "READY", 30*time.Second)
	if err := w.Send("hello"); err != nil {
		t.Fatal(err)
	}
	w.Expect(t, "ECHO hello", 10*time.Second)
	if w.Pid() <= 0 {
		t.Fatalf("pid %d", w.Pid())
	}
	if err := w.Kill(); err != nil {
		t.Fatal(err)
	}
}

func TestStoppedWorkerAnswersOnlyAfterItContinues(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGSTOP on Windows")
	}
	w := proc.Start(t, proc.Options{TestRun: "TestHelperWorker", Env: []string{modeEnv + "=echo"}})
	w.Expect(t, "READY", 30*time.Second)
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := w.Send("while frozen"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // a frozen process says nothing
	if err := w.Continue(); err != nil {
		t.Fatal(err)
	}
	w.Expect(t, "ECHO while frozen", 10*time.Second)
}
