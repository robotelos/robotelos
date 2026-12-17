//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// The scenario files of SIPp say what each phone does. They are in scripts/testdata/ims-lab.
const scenarios = "/opt/robotelos-tests/testdata/ims-lab"

// scenario names the files of the two phones of a call.
type scenario struct{ caller, callee string }

var (
	busy          = scenario{"uac.xml", "uas.xml"}
	callerHangsUp = scenario{"uac-answered-ends.xml", "uas-answered-waits.xml"}
	calleeHangsUp = scenario{"uac-answered-waits.xml", "uas-answered-ends.xml"}
	callerCancels = scenario{"uac-cancel.xml", "uas-cancel.xml"}
	answers503    = scenario{"uac-5xx.xml", "uas-5xx.xml"}
	answersLate   = scenario{"uac-late-answer.xml", "uas-late-answer.xml"}
)

// phone is one running SIPp. It plays one scenario once.
type phone struct {
	*process
	trace string // the file with its messages
}

// startPhone starts SIPp. name is the start of the names of its files in the directory of the run. Its screen shows only
// statistics and is not kept.
func (l *liveLab) startPhone(ctx context.Context, name, scenarioFile string, port int, more ...string) (*phone, error) {
	trace := l.file(name + "-messages.log")
	arguments := append([]string{
		"-sf", scenarioFile, "-i", l.runnerIP, "-p", strconv.Itoa(port), "-m", "1",
		"-nostdin", "-timeout", "45", "-timeout_error",
		"-trace_msg", "-message_file", trace, "-trace_err", "-error_file", l.file(name + "-errors.log"),
	}, more...)
	stderr, err := os.Create(l.file(name + "-stderr.log"))
	if err != nil {
		return nil, fmt.Errorf("create the log of SIPp: %w", err)
	}
	defer func() { _ = stderr.Close() }() // SIPp has its own handle
	cmd := exec.CommandContext(ctx, "sipp", arguments...)
	cmd.Stderr = stderr
	started, err := startProcess("SIPp", cmd)
	if err != nil {
		return nil, err
	}
	return &phone{started, trace}, nil
}

func (p *phone) messages() ([]message, error) {
	trace, err := os.ReadFile(p.trace)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // SIPp writes the file with its first message
	}
	if err != nil {
		return nil, fmt.Errorf("open the trace of SIPp: %w", err)
	}
	return readTrace(string(trace))
}

// dial places one call between two subscribers and returns what the phones and the server saw. The directory of the run
// keeps the counters, also those of a call that failed.
func (c caseRun) dial(caller, callee string, phones scenario) (call, error) {
	before, err := settledCounters(c.ctx, readCounters)
	if err != nil {
		return call{}, err
	}
	placed, failure := live.placeCall(c.ctx, c.id, live.subscribers[caller], live.subscribers[callee], phones)
	after, err := settledCounters(c.ctx, readCounters)
	if err != nil {
		err = fmt.Errorf("after the call with the %v: %w", placed, err)
	}
	placed.before, placed.after = before, after
	live.calls[c.id] = placed
	evidence := os.WriteFile(live.file(c.id+"-counters.txt"), []byte(describeCounters(before, after)), 0o644)
	return placed, errors.Join(err, failure, evidence)
}

// placeCall lets the two phones play their scenarios and reads their traces afterwards.
func (l *liveLab) placeCall(ctx context.Context, name string, from, to subscriber, phones scenario) (call, error) {
	running, err := l.startCall(ctx, name, from, to, phones)
	if err != nil {
		return call{}, err
	}
	defer running.kill()
	failure := running.end()
	placed, err := running.soFar()
	if err != nil {
		return placed, errors.Join(err, failure)
	}
	if failure != nil {
		return placed, placed.notCompleted(failure)
	}
	return placed, nil
}

// runningCall is a call whose phones still play their scenarios.
type runningCall struct {
	token          string
	caller, callee *phone
}

func (l *liveLab) startCall(ctx context.Context, name string, from, to subscriber, phones scenario) (*runningCall, error) {
	callee, err := l.startCallee(ctx, name+"-callee", from, to, phones.callee)
	if err != nil {
		return nil, err
	}
	token := newToken()
	caller, err := l.startPhone(ctx, name+"-caller", filepath.Join(scenarios, phones.caller), from.port,
		append(l.people(from, to), "-cid_str", token+"-%u@%s", "-key", "service_route", from.route, l.pcscf())...)
	if err != nil {
		callee.kill()
		return nil, err
	}
	return &runningCall{token: token, caller: caller, callee: callee}, nil
}

// soFar is what the phones have written until now.
func (r *runningCall) soFar() (call, error) {
	caller, callerErr := r.caller.messages()
	callee, calleeErr := r.callee.messages()
	return call{token: r.token, caller: caller, callee: callee}, errors.Join(callerErr, calleeErr)
}

// end waits until both phones have played their scenarios. Afterwards their traces are complete.
func (r *runningCall) end() error {
	failure := bothEnd(r.caller, r.callee)
	r.caller.endNow()
	r.callee.endNow()
	return failure
}

func (r *runningCall) kill() {
	r.caller.kill()
	r.callee.kill()
}

// startCallee returns when the phone of the callee listens. The P-CSCF sends large requests over TCP, so it uses TCP (t1).
func (l *liveLab) startCallee(ctx context.Context, name string, from, to subscriber, scenarioFile string) (*phone, error) {
	address, err := netip.ParseAddrPort(net.JoinHostPort(l.runnerIP, strconv.Itoa(to.port)))
	if err != nil {
		return nil, fmt.Errorf("address of the callee: %w", err)
	}
	if len(listeners(address)) > 0 {
		return nil, problem(phoneNotReady, "the callee needs %s, but another process listens there", address)
	}
	callee, err := l.startPhone(ctx, name, filepath.Join(scenarios, scenarioFile), to.port, append(l.people(from, to), "-t", "t1")...)
	if err != nil {
		return nil, err
	}
	listening := func() []string { return listeners(address) }
	if err := waitForListener(address.String(), listening, callee.sockets, callee.exited); err != nil {
		callee.kill()
		return nil, err
	}
	return callee, nil
}

// people names the two subscribers for the scenario files.
func (l *liveLab) people(from, to subscriber) []string {
	return []string{"-key", "from_impu", from.imsi + "@" + l.domain, "-key", "to_impu", to.imsi + "@" + l.domain}
}

// pcscf is the address of the core for the phones.
func (l *liveLab) pcscf() string { return net.JoinHostPort(l.pcscfIP, "5060") }

// bothEnd waits until both phones have played their scenario. SIPp ends with an error when another message comes.
func bothEnd(caller, callee *phone) error {
	if err := caller.wait(50 * time.Second); err != nil {
		return fmt.Errorf("at the caller %w", err)
	}
	if err := callee.wait(10 * time.Second); err != nil {
		return fmt.Errorf("at the callee %w", err)
	}
	return nil
}

func newToken() string {
	token := make([]byte, 8)
	_, _ = rand.Read(token) // it never fails
	return hex.EncodeToString(token)
}

// listeners returns the sockets of any process that listen on the address.
func listeners(address netip.AddrPort) []string {
	table, _ := os.ReadFile("/proc/net/tcp")
	table6, _ := os.ReadFile("/proc/net/tcp6")
	return listenerInodes(string(table)+string(table6), address)
}

// sockets returns the sockets of this process.
func (p *process) sockets() []string {
	files, _ := filepath.Glob(fmt.Sprintf("/proc/%d/fd/*", p.cmd.Process.Pid))
	var links []string
	for _, file := range files {
		if link, err := os.Readlink(file); err == nil { // it can be closed meanwhile
			links = append(links, link)
		}
	}
	return socketInodes(links)
}
