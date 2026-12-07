// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"os"
	"path/filepath"
	"testing"
)

// A state made before the engine was part of the stack has no password for it: it gets one, and keeps every other secret, so that the data
// and the token of a stack that exists stay as they are.
func TestAStateWithoutAnEnginePasswordGetsOneAndKeepsTheRest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"postgres_password":"aa","app_password":"bb","worker_password":"cc","token":"dd"}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.PostgresPassword != "aa" || st.AppPassword != "bb" || st.WorkerPassword != "cc" || st.Token != "dd" {
		t.Errorf("an existing secret was changed: %+v", st)
	}
	if len(st.EnginePassword) < 32 || !hexRe.MatchString(st.EnginePassword) {
		t.Errorf("the engine password: %q", st.EnginePassword)
	}
	again, err := LoadOrCreateState(dir)
	if err != nil || again != st {
		t.Errorf("the new password must be kept: %+v %v", again, err)
	}
	fresh, err := LoadOrCreateState(filepath.Join(t.TempDir(), "new"))
	if err != nil || fresh.EnginePassword == "" || fresh.EnginePassword == fresh.AppPassword {
		t.Errorf("a new state has its own engine password: %+v %v", fresh, err)
	}
}
