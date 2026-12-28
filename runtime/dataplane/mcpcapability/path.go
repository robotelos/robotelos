// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpcapability

import (
	"strings"
	"time"
)

// fieldAt follows a dotted path through objects only; a list on the way, or a missing name, gives nil.
func fieldAt(value any, path string) any {
	for name := range strings.SplitSeq(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[name]
	}
	return value
}

// timeAt reads an RFC 3339 time at a path of objects.
func timeAt(value any, path string) (time.Time, bool) {
	text, ok := fieldAt(value, path).(string)
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, text)
	return t, err == nil
}
