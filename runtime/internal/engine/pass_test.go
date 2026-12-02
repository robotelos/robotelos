// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"
)

// heldDB is a database whose connection attempt stays open until the test releases it and then fails:
// a pass that is stuck, and afterwards a pass that ends with an error.
type heldDB struct{ entered, release chan struct{} }

func (h heldDB) Connect(context.Context) (driver.Conn, error) {
	h.entered <- struct{}{}
	<-h.release
	return nil, errors.New("the database is down")
}

func (heldDB) Driver() driver.Driver { return nil }

func TestAPassIsReportedWhileItRunsAndIsFinishedAfterAnError(t *testing.T) {
	held := heldDB{entered: make(chan struct{}), release: make(chan struct{})}
	db := sql.OpenDB(held)
	defer func() { _ = db.Close() }()
	e := &Engine{cfg: Config{DB: db, Owner: "test", Lease: time.Second}}

	if d, running := e.PassRunningFor(); running || d != 0 {
		t.Fatalf("before any pass = %v, %v; want none running", d, running)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.RunOnce(t.Context())
		done <- err
	}()
	<-held.entered
	first, running := e.PassRunningFor()
	if !running {
		t.Fatal("a pass that is in the database is not reported as running")
	}
	deadline := time.Now().Add(5 * time.Second)
	for d := first; d <= first; d, _ = e.PassRunningFor() {
		if time.Now().After(deadline) {
			t.Fatal("the duration of the running pass does not grow")
		}
		time.Sleep(time.Millisecond)
	}
	close(held.release)
	if err := <-done; err == nil {
		t.Fatal("the pass must fail: the database is down")
	}
	if d, running := e.PassRunningFor(); running || d != 0 {
		t.Errorf("after a failed pass = %v, %v; want none running", d, running)
	}
}
