// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// pprofServer answers like the profiler: a gzip body per profile. It records what was asked.
func pprofServer(t *testing.T, seen *[]string, cpuSeconds *atomic.Value) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.Path)
		if r.URL.Path == "/debug/pprof/profile" && cpuSeconds != nil {
			cpuSeconds.Store(r.URL.Query().Get("seconds"))
		}
		if !strings.HasPrefix(r.URL.Path, "/debug/pprof/") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte{0x1f, 0x8b, 0x08, 0x00, 'x'})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The CPU profile is asked for at the start, with the seconds that were configured, and heap
// and mutex at the end; each lands as a file in the directory.
func TestRemoteProfilerWritesTheThreeProfiles(t *testing.T) {
	var seen []string
	var secs atomic.Value
	srv := pprofServer(t, &seen, &secs)
	dir := t.TempDir()
	p := RemoteProfiler{BaseURL: srv.URL, Dir: dir, CPUSeconds: 3}

	run, err := p.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cpu.pprof", "heap.pprof", "mutex.pprof"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
			t.Errorf("%s: %v, %d bytes", name, err, len(b))
		}
	}
	if secs.Load() != "3" {
		t.Errorf("cpu profile asked for %v seconds, want 3", secs.Load())
	}
	want := map[string]bool{"/debug/pprof/profile": true, "/debug/pprof/heap": true, "/debug/pprof/mutex": true}
	for _, path := range seen {
		delete(want, path)
	}
	if len(want) != 0 {
		t.Errorf("not asked for: %v (asked: %v)", want, seen)
	}
}

// A profiler that is not there is an error the run can report, not a silent gap in the files.
func TestRemoteProfilerReportsAFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler()) // a server without the diagnostics listener
	t.Cleanup(srv.Close)
	p := RemoteProfiler{BaseURL: srv.URL, Dir: t.TempDir(), CPUSeconds: 1}
	run, err := p.Start(t.Context())
	if err == nil {
		err = run.Finish(t.Context())
	}
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("a missing profiler was not reported: %v", err)
	}
}

func TestRemoteProfilerNeedsADirectoryItCanWrite(t *testing.T) {
	var seen []string
	srv := pprofServer(t, &seen, nil)
	p := RemoteProfiler{BaseURL: srv.URL, Dir: filepath.Join(t.TempDir(), "no", "such", "dir"), CPUSeconds: 1}
	if _, err := p.Start(t.Context()); err == nil {
		t.Fatal("an unwritable directory must fail at the start, before the measurement")
	}
	if p := (RemoteProfiler{BaseURL: srv.URL, Dir: t.TempDir()}); p.CPUSeconds != 0 {
		t.Fatal("zero is the zero value")
	}
	if _, err := (RemoteProfiler{BaseURL: srv.URL, Dir: t.TempDir()}).Start(t.Context()); err == nil {
		t.Fatal("a CPU profile of zero seconds is not a profile")
	}
}

// Each profile that fails is reported on its own: a good heap profile must not hide a missing
// CPU profile.
func TestRemoteProfilerReportsEachFailureOnItsOwn(t *testing.T) {
	for _, broken := range []string{"profile", "heap", "mutex"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/"+broken) {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte{0x1f, 0x8b})
		}))
		p := RemoteProfiler{BaseURL: srv.URL, Dir: t.TempDir(), CPUSeconds: 1}
		run, err := p.Start(t.Context())
		if err == nil {
			err = run.Finish(t.Context())
		}
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "/"+broken) || !strings.Contains(err.Error(), "500") {
			t.Errorf("%s failing: %v", broken, err)
		}
	}
}
