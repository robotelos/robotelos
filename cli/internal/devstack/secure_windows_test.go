// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package devstack

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

type aceInfo struct {
	sid       string
	mask      windows.ACCESS_MASK
	allow     bool
	inherited bool
}

type aclInfo struct {
	protected bool
	entries   []aceInfo
}

// readACL reads the access control list of a file or directory back from Windows.
func readACL(t *testing.T, path string) aclInfo {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("read the access list of %s: %v", path, err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	out := aclInfo{protected: control&windows.SE_DACL_PROTECTED != 0}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatal(err)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		out.entries = append(out.entries, aceInfo{
			sid: sid.String(), mask: ace.Mask, allow: ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE,
			inherited: ace.Header.AceFlags&windows.INHERITED_ACE != 0,
		})
	}
	return out
}

func currentUserSID(t *testing.T) string {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Sid.String()
}

// fileAllAccess is FILE_ALL_ACCESS, full control.
const fileAllAccessMask windows.ACCESS_MASK = 0x1F01FF

// assertOwnerOnly checks that the list is protected (nothing inherited from the parent) and has one entry: full control for this user.
func assertOwnerOnly(t *testing.T, path string) {
	t.Helper()
	got := readACL(t, path)
	me := currentUserSID(t)
	if !got.protected {
		t.Errorf("%s: the access list must be protected from inheritance", path)
	}
	if len(got.entries) != 1 {
		t.Fatalf("%s: want exactly one entry, got %+v", path, got.entries)
	}
	e := got.entries[0]
	if e.sid != me || !e.allow || e.mask != fileAllAccessMask || e.inherited {
		t.Errorf("%s: want full control for %s only, got %+v", path, me, e)
	}
}

func TestWriteSecretLeavesOnlyTheCurrentUserOnTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "secret")
	if err := writeSecret(path, []byte("value")); err != nil {
		t.Fatal(err)
	}
	assertOwnerOnly(t, path)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "value" {
		t.Fatalf("the owner must still read the file: %q %v", raw, err)
	}
	// A second write keeps the list and replaces the content.
	if err := writeSecret(path, []byte("v2")); err != nil {
		t.Fatal(err)
	}
	assertOwnerOnly(t, path)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "v2" {
		t.Fatalf("content: %q %v", raw, err)
	}
}

func TestTheControlPlaneFilesAndDirectoriesAreOwnerOnlyOnWindows(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	waitStack(t, record)
	for _, f := range []string{"config/control-plane.env", "config/data-plane.env", "credentials/credential-key", "state.json", "config", "credentials", "secret-store"} {
		assertOwnerOnly(t, filepath.Join(o.StateDir, filepath.FromSlash(f)))
	}
	// What the control plane creates in the secret store inherits the one entry.
	inside := filepath.Join(o.StateDir, "secret-store", "sealed")
	if err := os.WriteFile(inside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readACL(t, inside)
	me := currentUserSID(t)
	if len(got.entries) != 1 || got.entries[0].sid != me || got.entries[0].mask != fileAllAccessMask {
		t.Fatalf("a file in the secret store must carry only the current user's entry: %+v", got.entries)
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}
