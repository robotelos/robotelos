// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
)

// profiles are the pprof files a run writes. With a server in this process the profile covers the
// generator and the server together: read the server's share by focusing on its packages
// (go tool pprof -focus=protocol/server).
type profiles struct {
	cpuPath, mutexPath, memPath string
	cpu, mutex, mem             *os.File
}

// startProfiles creates every file first, so that a path that cannot be written fails the run
// before it starts and not after the measurement was taken, and then starts profiling.
func startProfiles(cpuPath, mutexPath, memPath string) (*profiles, error) {
	p := &profiles{cpuPath: cpuPath, mutexPath: mutexPath, memPath: memPath}
	var err error
	for _, f := range []struct {
		path string
		into **os.File
	}{{cpuPath, &p.cpu}, {mutexPath, &p.mutex}, {memPath, &p.mem}} {
		if f.path == "" {
			continue
		}
		if *f.into, err = os.Create(f.path); err != nil {
			p.closeFiles()
			return nil, fmt.Errorf("create profile: %w", err)
		}
	}
	if p.cpu != nil {
		if err := pprof.StartCPUProfile(p.cpu); err != nil {
			p.closeFiles()
			return nil, fmt.Errorf("start cpu profile: %w", err)
		}
	}
	if p.mutex != nil {
		runtime.SetMutexProfileFraction(5)
	}
	return p, nil
}

func (p *profiles) closeFiles() {
	for _, f := range []*os.File{p.cpu, p.mutex, p.mem} {
		if f != nil {
			_ = f.Close()
		}
	}
}

// stop ends the profiling and writes the files.
func (p *profiles) stop() error {
	var errs []error
	if p.cpu != nil {
		pprof.StopCPUProfile()
	}
	if p.mutex != nil {
		if err := pprof.Lookup("mutex").WriteTo(p.mutex, 0); err != nil {
			errs = append(errs, fmt.Errorf("write mutex profile: %w", err))
		}
		runtime.SetMutexProfileFraction(0)
	}
	if p.mem != nil {
		runtime.GC() // a heap profile shows the live objects as of the last collection
		if err := pprof.WriteHeapProfile(p.mem); err != nil {
			errs = append(errs, fmt.Errorf("write heap profile: %w", err))
		}
	}
	for _, f := range []*os.File{p.cpu, p.mutex, p.mem} {
		if f != nil {
			if err := f.Close(); err != nil {
				errs = append(errs, fmt.Errorf("close profile: %w", err))
			}
		}
	}
	return errors.Join(errs...)
}
