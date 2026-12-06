// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package repo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeMod(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindRootFromNestedDirectory(t *testing.T) {
	root := t.TempDir()
	writeMod(t, root, "module github.com/robotelos/robotelos\r\n\r\ngo 1.27.0\r\n")
	nested := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := findRoot(nested)
	if err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("findRoot = %q, want %q", got, root)
	}
}

func TestFindRootFailsOutsideAnyModule(t *testing.T) {
	if _, err := findRoot(t.TempDir()); err == nil {
		t.Fatal("expected an error outside any module")
	}
}

func TestFindRootIgnoresAnotherModule(t *testing.T) {
	root := t.TempDir()
	writeMod(t, root, "// comment\nmodule github.com/robotelos/robotelos\n\ngo 1.27.0\n")
	inner := filepath.Join(root, "nested")
	writeMod(t, inner, "module example.com/other\n\ngo 1.27.0\n")
	got, err := findRoot(filepath.Join(inner, "pkg"))
	if err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("findRoot = %q, want %q", got, root)
	}
	other := t.TempDir()
	writeMod(t, other, "module example.com/other\n")
	if _, err := findRoot(other); err == nil {
		t.Fatal("expected an error for a foreign module only")
	}
}

func TestRootIsTheRepository(t *testing.T) {
	root, err := Root()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "internal", "repo", "repo.go")); err != nil {
		t.Fatalf("root %q does not hold this package: %v", root, err)
	}
}

func TestPathJoins(t *testing.T) {
	root, err := Root()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "db", "migrations")
	if got := Path(t, "db", "migrations"); got != want {
		t.Fatalf("Path = %q, want %q", got, want)
	}
	if got := Path(t); got != root {
		t.Fatalf("Path() = %q, want %q", got, root)
	}
}

func TestPathStaysCorrectAfterChdir(t *testing.T) {
	before := Path(t, "go.mod")
	t.Chdir(t.TempDir())
	if got := Path(t, "go.mod"); got != before {
		t.Fatalf("Path after Chdir = %q, want %q", got, before)
	}
}

func TestFindRootReadsAModuleLineWithACommentOrQuotes(t *testing.T) {
	for name, line := range map[string]string{
		"trailing comment": "module github.com/robotelos/robotelos // the repository",
		"quoted path":      `module "github.com/robotelos/robotelos"`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeMod(t, root, line+"\n\ngo 1.27.0\n")
			got, err := findRoot(root)
			if err != nil {
				t.Fatalf("findRoot: %v", err)
			}
			if got != root {
				t.Fatalf("root = %q, want %q", got, root)
			}
		})
	}
}

// fatalTB records a Fatalf and stops the caller the way a real test does.
type fatalTB struct {
	testing.TB
	msg string
}

func (f *fatalTB) Helper() {}

func (f *fatalTB) Fatalf(format string, args ...any) {
	f.msg = fmt.Sprintf(format, args...)
	panic(f)
}

func TestPathFailsTheTestWhenTheRootIsUnknown(t *testing.T) {
	savedDir, savedErr := startDir, startErr
	t.Cleanup(func() {
		startDir, startErr = savedDir, savedErr
		once, rootPath, rootErr = sync.Once{}, "", nil
	})
	startDir, startErr = "", errors.New("no working directory")
	once, rootPath, rootErr = sync.Once{}, "", nil

	tb := &fatalTB{TB: t}
	func() {
		defer func() {
			if r := recover(); r != tb {
				t.Fatalf("recovered %v, want the Fatalf of the fake test", r)
			}
		}()
		Path(tb, "db")
	}()
	if !strings.Contains(tb.msg, "no working directory") {
		t.Fatalf("Fatalf message = %q, want the cause", tb.msg)
	}
}

func TestFindRootReportsAGoModThatCannotBeRead(t *testing.T) {
	root := t.TempDir()
	// A directory named go.mod cannot be read as a file: the error must surface, not be skipped.
	if err := os.MkdirAll(filepath.Join(root, "go.mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := findRoot(root); err == nil {
		t.Fatal("findRoot succeeded although go.mod is a directory")
	}
}
