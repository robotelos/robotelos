// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package devstack

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// fileAllAccess is FILE_ALL_ACCESS: full control. A specific right, not GENERIC_ALL, so that a directory keeps one entry that applies to
// itself and is inherited (Windows splits a generic right into two entries).
const fileAllAccess windows.ACCESS_MASK = 0x1F01FF

// restrictFile replaces the access list of a file with one entry, full control for the user of this process, and switches inheritance
// from the parent off. The file mode bits do not protect anything on Windows.
func restrictFile(path string) error { return ownerOnly(path, windows.NO_INHERITANCE) }

// restrictDir does the same for a directory; the entry is inherited by the files and directories created inside it.
func restrictDir(path string) error {
	return ownerOnly(path, windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT)
}

func ownerOnly(path string, inheritance uint32) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("restrict access to %s: read the current user: %w", path, err)
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: fileAllAccess,
		AccessMode:        windows.SET_ACCESS,
		Inheritance:       inheritance,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
		},
	}}, nil)
	if err != nil {
		return fmt.Errorf("restrict access to %s: build the access list: %w", path, err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("restrict access to %s: %w", path, err)
	}
	return nil
}
