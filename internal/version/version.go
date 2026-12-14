// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package version reports which build of a Robotelos binary is running.
//
// A release build stamps the package variables with the linker:
//
//	go build -ldflags "-X github.com/robotelos/robotelos/internal/version.Version=1.2.3 \
//	  -X github.com/robotelos/robotelos/internal/version.Commit=<sha> \
//	  -X github.com/robotelos/robotelos/internal/version.TreeState=clean \
//	  -X github.com/robotelos/robotelos/internal/version.Date=<RFC 3339>"
//
// Without stamps the values come from the build information Go embeds (module
// version, vcs.revision, vcs.modified, vcs.time). The version is "dev" when
// there is none; "" and "(devel)" count as none. A leading "v" is removed.
// The package imports the standard library only.
package version

import (
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"runtime/debug"
	"strings"
)

// Set by the linker (-ldflags -X). Empty means "not stamped".
var (
	Version   string
	Commit    string
	TreeState string
	Date      string
)

// Info describes one build.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	TreeState string `json:"treeState"`
	Date      string `json:"buildDate"`
	GoVersion string `json:"goVersion"`
	Platform  string `json:"platform"`
}

// Get returns the build information. Linker stamps win over the embedded build
// information, which wins over "dev".
func Get() Info { return get(debug.ReadBuildInfo) }

func get(read func() (*debug.BuildInfo, bool)) Info {
	info := Info{
		Version:   Version,
		Commit:    Commit,
		TreeState: TreeState,
		Date:      Date,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}
	if bi, ok := read(); ok && bi != nil {
		if info.Version == "" && bi.Main.Version != "(devel)" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = s.Value
				}
			case "vcs.modified":
				if info.TreeState == "" {
					switch s.Value {
					case "true":
						info.TreeState = "dirty"
					case "false":
						info.TreeState = "clean"
					}
				}
			case "vcs.time":
				if info.Date == "" {
					info.Date = s.Value
				}
			}
		}
	}
	info.Version = strings.TrimPrefix(info.Version, "v")
	if info.Version == "" {
		info.Version = "dev"
	}
	return info
}

// String renders one line: "<name> <version> (commit <short>, [dirty, ]built <date>, <go version>)".
func (i Info) String(name string) string {
	commit := i.Commit
	if commit == "" {
		commit = "unknown"
	} else if len(commit) > 7 {
		commit = commit[:7]
	}
	date := i.Date
	if date == "" {
		date = "unknown"
	}
	tree := ""
	if i.TreeState == "dirty" {
		tree = "dirty, "
	}
	return fmt.Sprintf("%s %s (commit %s, %sbuilt %s, %s)", name, i.Version, commit, tree, date, i.GoVersion)
}

// HandleFlag prints the version line and returns true when args is exactly
// ["--version"]. Binaries call it first in main, before they read any
// configuration. A failed write to w is ignored: main has nowhere left to
// report it, and the caller still exits as for a handled flag.
func HandleFlag(name string, args []string, w io.Writer) bool {
	if len(args) != 1 || args[0] != "--version" {
		return false
	}
	_, _ = io.WriteString(w, Get().String(name)+"\n")
	return true
}

// ServerMain is the main of a server that takes no arguments and is configured by environment
// variables (issue 337). It returns the exit status:
//
//   - no arguments: start is called and its status returned;
//   - exactly "--version": the version line goes to stdout (as HandleFlag), 0;
//   - exactly "-h" or "--help": a line saying that name takes no arguments, then envDoc (where
//     the variables are documented), to stdout, 0;
//   - anything else: one line naming the first argument to stderr, 2.
//
// start is not called unless there are no arguments, so a typo or a help request never starts
// the server. Failed writes are ignored, as in HandleFlag.
func ServerMain(name, envDoc string, args []string, stdout, stderr io.Writer, start func() int) int {
	if len(args) == 0 {
		return start()
	}
	if HandleFlag(name, args, stdout) {
		return 0
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprintf(stdout, "%s takes no arguments; it is configured by environment variables.\n%s\n", name, envDoc)
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q; %s takes no arguments, it is configured by environment variables. Run '%s --help' for where they are documented.\n",
		name, args[0], name, name)
	return 2
}

// Attrs returns the attributes of a startup log line: version and commit.
func Attrs() []any {
	i := Get()
	commit := i.Commit
	if commit == "" {
		commit = "unknown"
	}
	return []any{slog.String("version", i.Version), slog.String("commit", commit)}
}
