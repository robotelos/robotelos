// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// Two lines of /proc/net/tcp of the lab, read on 2026-12-17 while SIPp v3.8.0 ran with -i 172.22.0.18 -p 5099 -t t1.
const (
	tcpHead = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	tcpLine = "   4: 120016AC:13EB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 4171062 1 " +
		"00000000ff586d11 100 0 0 10 0\n"
)

func TestTheListenersOfAnAddressAreFound(t *testing.T) {
	const phone = "172.22.0.18:5099"
	change := func(old, replacement string) string { return strings.Replace(tcpLine, old, replacement, 1) }
	for _, c := range []struct {
		name, table, address string
		found                bool
	}{
		{"the phone", tcpLine, phone, true},
		{"all addresses", change("120016AC", "00000000"), phone, true},
		{"all IPv6 addresses", change("120016AC", strings.Repeat("0", 32)), phone, true},
		{"the address in the form of IPv6", change("120016AC", "0000000000000000FFFF0000120016AC"), phone, true},
		{"another port", tcpLine, "172.22.0.18:5098", false},
		{"another address", tcpLine, "172.22.0.19:5099", false},
		{"a connection", change(" 0A ", " 01 "), phone, false},
		{"nothing", "", phone, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var want []string
			if c.found {
				want = []string{"4171062"}
			}
			if found := listenerInodes(tcpHead+c.table, netip.MustParseAddrPort(c.address)); !slices.Equal(found, want) {
				t.Errorf("sockets = %q, want %q", found, want)
			}
		})
	}
}

func TestTheSocketsOfAProcessAreFound(t *testing.T) {
	links := []string{"/dev/null", "pipe:[12]", "socket:[4171062]", "socket:[4171063]", "anon_inode:[eventpoll]"}
	if found := socketInodes(links); !slices.Equal(found, []string{"4171062", "4171063"}) {
		t.Errorf("sockets = %q", found)
	}
}

func TestThePhoneIsReadyWhenItListensItself(t *testing.T) {
	const looksBeforeAnythingHappens = 3
	exited := errors.New("exit status 255")
	for _, c := range []struct {
		name      string
		listening []string
		ended     error
		problem   string
	}{
		{name: "the phone", listening: []string{"7"}},
		{name: "nobody", problem: "did not listen on 172.22.0.18:5099 within 5s"},
		{name: "another process", listening: []string{"99"}, problem: "another process listens on 172.22.0.18:5099"},
		{name: "the phone ended", ended: exited, problem: "did not listen on 172.22.0.18:5099: exit status 255"},
		{name: "another process and the phone ended", listening: []string{"99"}, ended: exited, problem: "exit status 255"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				looks := 0
				listening := func() []string {
					looks++
					if looks <= looksBeforeAnythingHappens {
						return nil
					}
					return c.listening
				}
				ended := func() error {
					if looks <= looksBeforeAnythingHappens {
						return nil
					}
					return c.ended
				}
				err := waitForListener("172.22.0.18:5099", listening, func() []string { return []string{"5", "7"} }, ended)
				if c.problem != "" {
					wantProblem(t, err, phoneNotReady, c.problem)
				} else if err != nil || looks != looksBeforeAnythingHappens+1 {
					t.Errorf("error = %v after %d looks", err, looks)
				}
			})
		})
	}
}
