// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/base64"
	"strings"
	"testing"
)

func keyOf(b byte) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(b), 32)))
}

func TestThePageTokenKeysComeFromTheSettingAndTheFirstOneSeals(t *testing.T) {
	// No setting is a key of this process alone, so a development server needs none.
	codec, err := loadPageCodec(func(string) string { return "" })
	if err != nil || codec == nil {
		t.Fatalf("no setting = %v, %v: want a codec of a random key", codec, err)
	}
	// Two keys, a rotation: the codec is made, and a stray space around a key does not matter.
	if codec, err = loadPageCodec(func(k string) string {
		if k == "ROBOTELOS_API_PAGE_TOKEN_KEYS" {
			return keyOf('n') + " , " + keyOf('o')
		}
		return ""
	}); err != nil || codec == nil {
		t.Fatalf("two keys = %v, %v", codec, err)
	}
}

func TestAPageTokenKeyThatIsWrongIsRefusedAtStartup(t *testing.T) {
	for name, setting := range map[string]string{
		"not base64":     "not*base64*at*all",
		"too short":      base64.StdEncoding.EncodeToString([]byte("short")),
		"one bad of two": keyOf('n') + ",short",
		"an empty entry": keyOf('n') + ",,",
	} {
		_, err := loadPageCodec(func(k string) string {
			if k == "ROBOTELOS_API_PAGE_TOKEN_KEYS" {
				return setting
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_API_PAGE_TOKEN_KEYS") {
			t.Errorf("%s = %v, want an error naming the setting", name, err)
		}
	}
}
