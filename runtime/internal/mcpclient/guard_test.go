// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"errors"
	"net/netip"
	"testing"
)

func TestTheDefaultPolicyRefusesEveryAddressThatIsNotPublic(t *testing.T) {
	policy := Policy{}
	for _, raw := range []string{
		"127.0.0.1", "127.8.9.10", "::1", "0.0.0.0", "::", "10.0.0.1", "172.16.5.4", "172.31.255.255", "192.168.1.1",
		"169.254.169.254", "169.254.0.1", "fe80::1", "fd00::1", "fc00::1", "100.64.0.1", "100.127.255.255", "224.0.0.1", "ff02::1",
		"192.0.0.8", "198.18.0.1", "240.0.0.1", "255.255.255.255", "0.1.2.3",
		// An IPv4 address inside an IPv6 one is the IPv4 address.
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254",
	} {
		if err := policy.CheckIP(netip.MustParseAddr(raw)); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s = %v, want ErrBlockedAddress", raw, err)
		}
	}
}

func TestTheDefaultPolicyAllowsPublicAddresses(t *testing.T) {
	for _, raw := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111", "2001:4860:4860::8888", "::ffff:8.8.8.8"} {
		if err := (Policy{}).CheckIP(netip.MustParseAddr(raw)); err != nil {
			t.Errorf("%s = %v, want it allowed", raw, err)
		}
	}
}

func TestAnAllowedRangeOpensOnlyThatRange(t *testing.T) {
	policy, err := ParsePolicy(false, "127.0.0.0/8, 10.1.0.0/16, ::1")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"127.0.0.1", "10.1.2.3", "::1"} {
		if err := policy.CheckIP(netip.MustParseAddr(raw)); err != nil {
			t.Errorf("%s = %v, want it allowed", raw, err)
		}
	}
	for _, raw := range []string{"10.2.0.1", "192.168.0.1", "169.254.169.254", "::2"} {
		if err := policy.CheckIP(netip.MustParseAddr(raw)); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s = %v, want it still blocked", raw, err)
		}
	}
}

func TestLocalhostInTheAllowListMeansTheLoopback(t *testing.T) {
	policy, err := ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"127.0.0.1", "::1"} {
		if err := policy.CheckIP(netip.MustParseAddr(raw)); err != nil {
			t.Errorf("%s = %v", raw, err)
		}
	}
	if err := policy.CheckIP(netip.MustParseAddr("10.0.0.1")); err == nil {
		t.Error("localhost opened the private range")
	}
}

func TestAnAllowListThatCannotBeReadIsRefusedAtStartup(t *testing.T) {
	for _, bad := range []string{"not-an-address", "10.0.0.0/33", "300.1.1.1", "10.0.0.0/8,,x"} {
		if _, err := ParsePolicy(false, bad); err == nil {
			t.Errorf("ParsePolicy(%q) = nil, want an error", bad)
		}
	}
	if _, err := ParsePolicy(false, ""); err != nil {
		t.Errorf("an empty list is the default policy: %v", err)
	}
	if _, err := ParsePolicy(false, " 10.0.0.1 , 192.168.0.0/24 "); err != nil {
		t.Errorf("blanks around entries: %v", err)
	}
}

func TestCheckURLAcceptsOnlyWhatMayBeCalled(t *testing.T) {
	policy := Policy{}
	for _, ok := range []string{"https://mcp.example.com/mcp", "https://mcp.example.com:8443/mcp?x=1", "https://8.8.8.8/mcp", "https://[2606:4700:4700::1111]/mcp"} {
		if err := policy.CheckURL(ok); err != nil {
			t.Errorf("%s = %v, want it accepted", ok, err)
		}
	}
	for name, bad := range map[string]string{
		"plain http":         "http://mcp.example.com/mcp",
		"no scheme":          "mcp.example.com/mcp",
		"a file":             "file:///etc/passwd",
		"ftp":                "ftp://mcp.example.com/",
		"empty host":         "https:///mcp",
		"credentials":        "https://user:pass@mcp.example.com/mcp",
		"loopback literal":   "https://127.0.0.1/mcp",
		"private literal":    "https://10.0.0.5/mcp",
		"metadata literal":   "https://169.254.169.254/latest/meta-data",
		"v6 loopback":        "https://[::1]/mcp",
		"mapped v4 loopback": "https://[::ffff:127.0.0.1]/mcp",
		"not a url":          "https://exa mple.com",
		"port zero":          "https://mcp.example.com:0/mcp",
		"too long":           "https://mcp.example.com/" + string(make([]byte, 3000)),
	} {
		if err := policy.CheckURL(bad); err == nil {
			t.Errorf("%s: %q accepted", name, bad)
		}
	}
}

func TestPlainHTTPNeedsTheOperatorSwitch(t *testing.T) {
	if err := (Policy{AllowHTTP: true}).CheckURL("http://mcp.example.com/mcp"); err != nil {
		t.Errorf("http with the switch on = %v", err)
	}
	// The switch opens the scheme, not the addresses.
	if err := (Policy{AllowHTTP: true}).CheckURL("http://127.0.0.1/mcp"); !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("http to the loopback = %v, want ErrBlockedAddress", err)
	}
}
