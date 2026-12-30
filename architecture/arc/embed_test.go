// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcstandard

import (
	"bytes"
	"os"
	"testing"
)

func TestTheShippedLicenceTextIsTheRepositorysOne(t *testing.T) {
	shipped, err := Files.ReadFile("_system/LICENSE-CC-BY-SA-4.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile("../../LICENSES/CC-BY-SA-4.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(shipped, original) {
		t.Fatal("the shipped licence text differs from LICENSES/CC-BY-SA-4.0.txt")
	}
}
