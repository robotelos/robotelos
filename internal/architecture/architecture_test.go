// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package architecture enforces the dependency boundaries between the top-level
// packages of the platform module. They used to be separate Go modules, which
// made an illegal import a build error; in one module this test does that job.
package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const modulePath = "github.com/robotelos/robotelos/"

// forbidden lists, per top-level directory, the top-level directories its
// packages (including tests) must not import.
var forbidden = map[string][]string{
	// Generated wire contracts depend on nothing of ours.
	"api": {"agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// SDKs for third parties do not import either service.
	"agent-sdk": {"runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// Runtime talks to the Harness only through the versioned API.
	"runtime": {"harness"},
	// The MCP server deployment unit reaches the platform through the versioned Control API only. This table bans only the harness; Depguard enforces the rest for non-test files.
	"mcpserver": {"harness"},
	// The evaluation kit (robotelos/robotelos#690, step 7) drives the platform from outside; it never imports the Harness.
	"evalkit": {"harness"},
	// The CLI (robotelos/robotelos#690, step 6b) is a management client deployment unit; it never imports the Harness.
	"cli": {"harness"},
	// Harness does not import Runtime persistence or provider adapters.
	"harness": {"runtime", "mcpserver", "evalkit", "cli"},
	// The fleet agent and its protocol are public so that an operator module can use them;
	// they depend on the standard library and the generated wire contracts only.
	"fleet": {"agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// The Platform API client and its read model are shared by the console, the CLI and an MCP
	// server, so they depend on the generated API and the standard library only.
	"platform": {"agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// The fleet transports (WebSocket and HTTP+SSE fallbacks) are used by the fleet agent, a separate
	// module, and must not pull in the conversation server or any other part of the platform.
	"fleetlink": {"agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// The release store is shared by the fleet agent (a separate module) and the engine's admission.
	"releasestore": {"agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// The usage store is shared by the fleet agent (a separate module) and the data plane's model seam.
	"usagestore": {"agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol", "fleet", "fleetlink", "releasestore"},
	// The metering SDK is the contract of tenant usage and billing and the OpenMeter adapter behind it: the standard library only,
	// so that the control plane, the data plane and an operator module can all use it.
	"metering": {"api", "agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol", "fleet", "fleetlink", "releasestore", "usagestore", "platform", "voice", "operator"},
	// The secret revoker is shared by the fleet agent (a separate module) and fleetsecrets. It writes a revocation and holds no
	// store, KeyProvider or decryption, so it depends on no package of this module (see also secretrevoke_test.go).
	"secretrevoke": {"api", "agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol", "fleet", "fleetlink", "releasestore", "operator", "internal", "platform", "client"},
	// The fault-injection toolkit knows nothing of the platform (and see the
	// standard-library test below).
	"faultkit": {"api", "agent-sdk", "runtime", "mcpserver", "evalkit", "cli", "harness", "protocol"},
	// The conversation protocol is independent of execution for now.
	"protocol": {"runtime", "mcpserver", "evalkit", "cli", "harness", "agent-sdk", "api"},
}

func TestTopLevelPackagesRespectDependencyDirection(t *testing.T) {
	root := repo.Path(t)
	fset := token.NewFileSet()
	checked := 0
	for dir, banned := range forbidden {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return fmt.Errorf("parse %s: %w", path, err)
			}
			checked++
			for _, imp := range f.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil || !strings.HasPrefix(p, modulePath) {
					continue
				}
				top, _, _ := strings.Cut(strings.TrimPrefix(p, modulePath), "/")
				for _, b := range banned {
					if top == b {
						t.Errorf("%s imports %s: %s must not depend on %s", filepath.ToSlash(path), p, dir, b)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	if checked < 50 {
		t.Fatalf("only %d Go files were checked; the test is not looking at the repository", checked)
	}
}

// faultkit is generic: standard library only, so people who do not use Robotelos can
// take it too. Any import whose first path element has a dot is a third-party
// package; only its tests may use goleak.
func TestFaultkitUsesOnlyTheStandardLibrary(t *testing.T) {
	root := repo.Path(t, "faultkit")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			first, _, _ := strings.Cut(p, "/")
			testOnly := strings.HasSuffix(path, "_test.go") && p == "go.uber.org/goleak"
			if strings.Contains(first, ".") && !strings.HasPrefix(p, modulePath+"faultkit") && !testOnly {
				t.Errorf("%s imports %s: faultkit may use only the standard library", filepath.ToSlash(path), p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk faultkit: %v", err)
	}
	if checked == 0 {
		t.Fatal("no faultkit files were checked")
	}
}
