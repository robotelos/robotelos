// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpegress

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// The zero value and an empty setting call nothing: not a public address either.
func TestNoTargetRefusesEveryURL(t *testing.T) {
	empty, err := Parse("  ", false, "")
	if err != nil {
		t.Fatalf("an empty setting: %v", err)
	}
	for name, r := range map[string]Rules{"zero value": {}, "empty setting": empty} {
		for _, raw := range []string{"https://mcp.example.com", "https://mcp.example.com/mcp", "https://93.184.216.34", "http://127.0.0.1:8080"} {
			if err := r.CheckURL(raw); !errors.Is(err, ErrRefused) {
				t.Errorf("%s: %s = %v, want refused", name, raw, err)
			}
		}
		if !r.Empty() {
			t.Errorf("%s: Empty() = false", name)
		}
	}
}

func TestAListedOriginIsCalledWithAnyPath(t *testing.T) {
	r, err := Parse("https://mcp.example.com, https://tools.example.org:8443/", false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"https://mcp.example.com", "https://mcp.example.com/", "https://mcp.example.com/mcp?session=1",
		"https://mcp.example.com:443/sse", "HTTPS://MCP.Example.COM/mcp", "https://tools.example.org:8443/messages",
	} {
		if err := r.CheckURL(raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if r.Empty() {
		t.Error("Empty() = true with two targets")
	}
}

func TestAnOriginThatIsNotListedIsRefused(t *testing.T) {
	r, err := Parse("https://mcp.example.com,https://tools.example.org:8443", false, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"another host":                  "https://other.example.com/mcp",
		"a suffix look-alike":           "https://mcp.example.com.evil.test/mcp",
		"a prefix look-alike":           "https://evilmcp.example.com/mcp",
		"a subdomain":                   "https://a.mcp.example.com/mcp",
		"the parent domain":             "https://example.com/mcp",
		"another port":                  "https://mcp.example.com:8443/mcp",
		"the default port of the other": "https://tools.example.org/mcp",
		"plain http":                    "http://mcp.example.com/mcp",
		"plain http on 443":             "http://mcp.example.com:443/mcp",
		"another scheme":                "wss://mcp.example.com/mcp",
		"a trailing dot":                "https://mcp.example.com./mcp",
		"credentials":                   "https://user:pw@mcp.example.com/mcp",
		"a user alone":                  "https://user@mcp.example.com/mcp",
		"a non-ASCII host":              "https://mcp.exаmple.com/mcp",
		"an escaped non-ASCII host":     "https://mcp.ex%D0%B0mple.com/mcp",
		"an opaque URL":                 "https:mcp.example.com",
		"no host":                       "https:///mcp",
		"an empty port":                 "https://mcp.example.com:/mcp",
		"port 0":                        "https://mcp.example.com:0/mcp",
		"not a URL":                     "https://mcp.example.com:x/mcp",
	} {
		if err := r.CheckURL(raw); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %s = %v, want refused", name, raw, err)
		}
	}
	if err := r.Check(nil); !errors.Is(err, ErrRefused) {
		t.Errorf("a nil URL = %v, want refused", err)
	}
}

// A URL built in code, not parsed, is judged the same way: upper case is normalised, a trailing dot is not.
func TestCheckJudgesABuiltURL(t *testing.T) {
	r, err := Parse("https://mcp.example.com", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(&url.URL{Scheme: "HTTPS", Host: "MCP.example.com", Path: "/mcp"}); err != nil {
		t.Errorf("upper case scheme and host: %v", err)
	}
	for name, u := range map[string]*url.URL{
		"a trailing dot": {Scheme: "https", Host: "mcp.example.com.", Path: "/mcp"},
		"credentials":    {Scheme: "https", Host: "mcp.example.com", User: url.User("u"), Path: "/mcp"},
		"opaque":         {Scheme: "https", Opaque: "mcp.example.com"},
	} {
		if err := r.Check(u); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
}

func TestPlainHTTPIsATargetOnlyWhenAllowed(t *testing.T) {
	if _, err := Parse("http://mcp.internal:8080", false, ""); err == nil {
		t.Error("an http target without allowHTTP is accepted")
	}
	r, err := Parse("http://mcp.internal:8080,https://mcp.example.com", true, "")
	if err != nil {
		t.Fatal(err)
	}
	if !r.AllowHTTP() {
		t.Error("AllowHTTP() = false")
	}
	if err := r.CheckURL("http://mcp.internal:8080/mcp"); err != nil {
		t.Errorf("the listed http origin: %v", err)
	}
	for _, raw := range []string{"https://mcp.internal:8080/mcp", "http://mcp.internal/mcp", "http://mcp.example.com/mcp"} {
		if err := r.CheckURL(raw); !errors.Is(err, ErrRefused) {
			t.Errorf("%s = %v, want refused: the scheme and the port are part of the origin", raw, err)
		}
	}
}

func TestIPLiteralTargetsAreNormalised(t *testing.T) {
	r, err := Parse("https://[2001:DB8::1]:8443,https://10.0.0.7", false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"https://[2001:db8:0::1]:8443/mcp", "https://10.0.0.7:443/mcp"} {
		if err := r.CheckURL(raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{"https://[2001:db8::2]:8443/mcp", "https://10.0.0.8/mcp", "https://[fe80::1%25eth0]/mcp"} {
		if err := r.CheckURL(raw); !errors.Is(err, ErrRefused) {
			t.Errorf("%s = %v, want refused", raw, err)
		}
	}
}

func TestATargetThatIsNotAnOriginIsRefused(t *testing.T) {
	for name, targets := range map[string]string{
		"a path":                "https://mcp.example.com/mcp",
		"a query":               "https://mcp.example.com/?a=1",
		"an empty query":        "https://mcp.example.com?",
		"a fragment":            "https://mcp.example.com/#x",
		"an empty fragment":     "https://mcp.example.com#",
		"credentials":           "https://u:p@mcp.example.com",
		"a wildcard":            "https://*.example.com",
		"an empty entry":        "https://mcp.example.com,,https://b.example.com",
		"a trailing comma":      "https://mcp.example.com,",
		"a trailing dot":        "https://mcp.example.com.",
		"a non-ASCII host":      "https://mcp.exаmple.com",
		"an empty label":        "https://mcp..example.com",
		"an underscore":         "https://mcp_1.example.com",
		"port 0":                "https://mcp.example.com:0",
		"a port too large":      "https://mcp.example.com:65536",
		"an empty port":         "https://mcp.example.com:",
		"another scheme":        "ftp://mcp.example.com",
		"no scheme":             "mcp.example.com",
		"no host":               "https://",
		"an opaque URL":         "https:mcp.example.com",
		"a zone":                "https://[fe80::1%25eth0]",
		"not a URL":             "https://[::1",
		"a host without scheme": "//mcp.example.com",
	} {
		if _, err := Parse(targets, false, ""); err == nil {
			t.Errorf("%s: %q is accepted", name, targets)
		}
	}
}

func TestRangesAreCheckedAndCarriedAsText(t *testing.T) {
	r, err := Parse("https://mcp.internal", false, " 10.0.0.0/8, 192.168.1.5 ,localhost,fd00::/8")
	if err != nil {
		t.Fatal(err)
	}
	if r.Ranges() != "10.0.0.0/8,192.168.1.5,localhost,fd00::/8" {
		t.Errorf("Ranges() = %q", r.Ranges())
	}
	for name, ranges := range map[string]string{
		"an empty entry":      "10.0.0.0/8,,192.168.0.0/16",
		"a name":              "mcp.internal",
		"a bad prefix":        "10.0.0.0/33",
		"a bad address":       "10.0.0.256",
		"a trailing comma":    "10.0.0.0/8,",
		"a range with a zone": "fe80::1%eth0",
	} {
		if _, err := Parse("https://mcp.internal", false, ranges); err == nil {
			t.Errorf("%s: %q is accepted", name, ranges)
		}
	}
}

// Ranges and plain http open something only for a listed target: without one they are a mistake.
func TestRangesOrHTTPWithoutATargetAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		http   bool
		ranges string
	}{"ranges": {false, "10.0.0.0/8"}, "http": {true, ""}} {
		_, err := Parse("", c.http, c.ranges)
		if err == nil || !strings.Contains(err.Error(), "target") {
			t.Errorf("%s without a target: %v", name, err)
		}
	}
}
