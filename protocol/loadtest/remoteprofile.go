// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// RemoteProfiler fetches pprof profiles from a server in another process, from the diagnostics
// listener of protocol/server/diag. The CPU profile starts with the run and lasts CPUSeconds, so
// set it to about the length of the measured phase; heap and mutex are taken at the end.
type RemoteProfiler struct {
	BaseURL    string // for example http://10.0.0.5:6060
	Dir        string // where cpu.pprof, heap.pprof and mutex.pprof are written
	CPUSeconds int
}

// RemoteRun is a profile fetch in progress.
type RemoteRun struct {
	p      RemoteProfiler
	client *http.Client
	cpu    chan error
}

// Start creates the CPU profile file, which fails the run before it starts when the directory
// cannot be written, and starts fetching the CPU profile in the background.
func (p RemoteProfiler) Start(ctx context.Context) (*RemoteRun, error) {
	if p.CPUSeconds < 1 {
		return nil, errors.New("a remote CPU profile needs at least one second")
	}
	f, err := os.Create(filepath.Join(p.Dir, "cpu.pprof"))
	if err != nil {
		return nil, fmt.Errorf("create profile: %w", err)
	}
	r := &RemoteRun{p: p, client: &http.Client{Timeout: time.Duration(p.CPUSeconds)*time.Second + 30*time.Second}, cpu: make(chan error, 1)}
	go func() {
		err := r.fetch(ctx, fmt.Sprintf("%s/debug/pprof/profile?seconds=%d", p.BaseURL, p.CPUSeconds), f)
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("close cpu profile: %w", cerr)
		}
		r.cpu <- err
	}()
	return r, nil
}

// Finish waits for the CPU profile, then takes the heap and mutex profiles.
func (r *RemoteRun) Finish(ctx context.Context) error {
	var errs []error
	select {
	case err := <-r.cpu:
		errs = append(errs, err)
	case <-ctx.Done():
		return fmt.Errorf("wait for the cpu profile: %w", ctx.Err())
	}
	for _, name := range []string{"heap", "mutex"} {
		errs = append(errs, r.save(ctx, name))
	}
	return errors.Join(errs...)
}

func (r *RemoteRun) save(ctx context.Context, name string) (err error) {
	f, err := os.Create(filepath.Join(r.p.Dir, name+".pprof"))
	if err != nil {
		return fmt.Errorf("create %s profile: %w", name, err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("close %s profile: %w", name, cerr)
		}
	}()
	return r.fetch(ctx, r.p.BaseURL+"/debug/pprof/"+name, f)
}

func (r *RemoteRun) fetch(ctx context.Context, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("build profile request: %w", err)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("read %s: %w", url, err)
	}
	return nil
}
