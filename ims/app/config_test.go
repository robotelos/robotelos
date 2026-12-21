// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/ims/internal/isc"
)

func valid() map[string]string {
	return map[string]string{
		envListen: "192.0.2.50:5090", envHost: "as.ims.example", envPeers: "scscf.ims.example=192.0.2.10:6060", envInsecureUDP: "true",
	}
}

func lookup(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestSettings(t *testing.T) {
	cfg, problems := loadConfig(lookup(valid()))
	want := config{
		sip: isc.Config{
			Host: "as.ims.example", Listen: netip.MustParseAddrPort("192.0.2.50:5090"),
			Peers: []isc.Peer{{Name: "scscf.ims.example", Addr: netip.MustParseAddrPort("192.0.2.10:6060")}},
		},
		healthListen: "127.0.0.1:8091", drain: 30 * time.Second,
	}
	if len(problems) != 0 || !reflect.DeepEqual(cfg, want) {
		t.Errorf("defaults: %+v, %q\nwant %+v", cfg, problems, want)
	}
	cfg, problems = loadConfig(lookup(map[string]string{
		envListen: " [::]:5060 ", envHost: "2001:db8::50", envInsecureUDP: " 1 ", envHealthListen: ":9000", envDrain: " 10m ",
		envPeers: " a=192.0.2.10:6060 , 192.0.2.11=[::ffff:192.0.2.11]:6060,b=[2001:db8::1]:5060",
	}))
	want = config{
		sip: isc.Config{
			Host: "2001:db8::50", Listen: netip.MustParseAddrPort("[::]:5060"),
			Peers: []isc.Peer{
				{Name: "a", Addr: netip.MustParseAddrPort("192.0.2.10:6060")},
				{Name: "192.0.2.11", Addr: netip.MustParseAddrPort("192.0.2.11:6060")},
				{Name: "b", Addr: netip.MustParseAddrPort("[2001:db8::1]:5060")},
			},
		},
		healthListen: ":9000", drain: 10 * time.Minute,
	}
	if len(problems) != 0 || !reflect.DeepEqual(cfg, want) {
		t.Errorf("all set: %+v, %q\nwant %+v", cfg, problems, want)
	}
	for _, drain := range []string{"0", "0s"} {
		env := valid()
		env[envDrain] = drain
		if cfg, problems = loadConfig(lookup(env)); len(problems) != 0 || cfg.drain != 0 {
			t.Errorf("drain %q: %v, %q", drain, cfg.drain, problems)
		}
	}
}

func TestInvalidSettings(t *testing.T) {
	for name, values := range map[string][]string{
		envListen:       {"", " ", "5090", ":5090", "192.0.2.50", "192.0.2.50:0", "as.example:5090", "192.0.2.50:70000"},
		envHost:         {"", "as.example:5090", "[2001:db8::1]", "sip:as.example", "as example", "-as.example", "as..example", "192.0.2.300", "0.0.0.0", "fe80::1%eth0", strings.Repeat("a.", 127) + "aa"},
		envPeers:        {"", ",", "192.0.2.10:6060", "a=", "=192.0.2.10:6060", "a=core.example:6060", "a=192.0.2.10", "a=192.0.2.10:0", "a=0.0.0.0:6060", "a:1=192.0.2.10:6060", "a=192.0.2.10:6060,", "a=192.0.2.10:6060,b=192.0.2.10:6061", "a=192.0.2.10:6060,b=[::ffff:192.0.2.10]:6061"},
		envInsecureUDP:  {"", "false", "0", "yes", "TRUE1"},
		envHealthListen: {"8091", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:x", "127.0.0.1:70000"},
		envDrain:        {"30", "-1s", "10m1s", "soon"},
	} {
		for _, value := range values {
			env := valid()
			env[name] = value
			_, problems := loadConfig(lookup(env))
			if len(problems) != 1 || !strings.HasPrefix(problems[0], name+" ") {
				t.Errorf("%s=%q: problems %q, want one that names the setting", name, value, problems)
			}
		}
	}
}

func TestAllProblemsAreReportedTogether(t *testing.T) {
	_, problems := loadConfig(lookup(map[string]string{envHealthListen: "x", envDrain: "x"}))
	all := strings.Join(problems, "\n")
	for _, name := range []string{envListen, envHost, envPeers, envInsecureUDP, envHealthListen, envDrain} {
		if !strings.Contains(all, name) {
			t.Errorf("no problem names %s: %q", name, problems)
		}
	}
}
