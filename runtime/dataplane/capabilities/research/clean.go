// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Unknown is what a result says where the source said nothing.
const Unknown = "unknown"

// clean makes one line of text that a source wrote: no control, formatting (zero width, direction) or private characters, single spaces,
// and at most limit characters.
func clean(s string, limit int) string {
	var b strings.Builder
	n, space := 0, false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if !unicode.IsPrint(r) || r == unicode.ReplacementChar {
			continue
		}
		if space {
			if n+1 >= limit {
				break
			}
			b.WriteByte(' ')
			n, space = n+1, false
		}
		if n >= limit {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// maxURL keeps an address short enough to be read out of a message; a longer one is a tracking or a session link.
const maxURL = 300

// link returns the address of a public page in one canonical form, without its fragment, and false for anything a person should not be
// sent to: another scheme, credentials in the address, a bare IP address or a name without a dot.
func link(raw string, httpsOnly bool) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > maxURL || u.User != nil || u.Opaque != "" {
		return "", false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "https" && (httpsOnly || u.Scheme != "http") {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return "", false
	}
	u.Host = host + portOf(u)
	u.Fragment, u.RawFragment = "", ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" && p != "443" && p != "80" {
		return ":" + p
	}
	return ""
}

// day reads a date that a source gave and answers it as YYYY-MM-DD, or Unknown when it cannot be read or lies in the future.
func day(s string, now time.Time) string {
	if len(s) > len(time.DateOnly) {
		s = s[:len(time.DateOnly)]
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.After(now.Add(24*time.Hour)) {
		return Unknown
	}
	return t.Format(time.DateOnly)
}
