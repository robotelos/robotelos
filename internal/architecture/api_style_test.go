// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

var httpBody = regexp.MustCompile(`body:\s*"([^"]*)"`)

// TestEveryRESTBodyIsTheWholeRequest keeps the REST shape of the Control API uniform. A request that
// carries a resource is sent as the resource's own fields next to its spec, such as {"name": "support",
// "spec": {...}}, whichever service it belongs to. A method that sends only one field as its body
// (body: "spec") makes a client learn a second form, and it is easy to send the wrong one.
func TestEveryRESTBodyIsTheWholeRequest(t *testing.T) {
	root := repo.Path(t, "api", "proto")
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".proto") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		for _, m := range httpBody.FindAllStringSubmatch(string(raw), -1) {
			checked++
			if m[1] != "*" {
				t.Errorf("%s: body %q: use body: \"*\", so that every request of the Control API has the same shape", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no body annotation found: the test does not look where the API is")
	}
}
