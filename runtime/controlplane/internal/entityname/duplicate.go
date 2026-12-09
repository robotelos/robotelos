// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package entityname makes names for copies of an entity. It is shared by every resource that can be
// duplicated.
package entityname

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var counterSuffix = regexp.MustCompile(`^(.+?)-\d+$`)

// Duplicate returns the name of a copy of original: the name with the first counter from 2 up that is not
// in taken ("greeter" becomes "greeter-2", a copy of "greeter-2" becomes "greeter-3"). The result is at most
// maxLen characters: a long base is cut, and a cut that would leave a hyphen at its end loses it.
func Duplicate(original string, taken []string, maxLen int) string {
	base := original
	if m := counterSuffix.FindStringSubmatch(original); m != nil {
		base = m[1]
	}
	used := make(map[string]bool, len(taken))
	for _, name := range taken {
		used[name] = true
	}
	for counter := 2; ; counter++ {
		suffix := "-" + strconv.Itoa(counter)
		room := max(maxLen-len(suffix), 1)
		head := base
		if len(head) > room {
			cut := room
			for cut > 0 && !utf8.RuneStart(head[cut]) {
				cut-- // not inside a character
			}
			head = strings.TrimRight(head[:cut], "-")
		}
		if candidate := head + suffix; !used[candidate] {
			return candidate
		}
	}
}
