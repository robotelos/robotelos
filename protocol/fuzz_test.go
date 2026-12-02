// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The digest tells a retry from a conflicting reuse of a command_id, so it must
// not depend on how the same JSON happens to be formatted.
func FuzzCommandDigestIgnoresFormatting(f *testing.F) {
	f.Add([]byte(`{"parts":[{"text":"hi"}]}`))
	f.Add([]byte(`{"b":1,"a":[1,2,{"c":null}]}`))
	f.Add([]byte(`[1,2,3]`))
	f.Add([]byte(`"text"`))
	f.Add([]byte(`12345678901234567890`))
	f.Fuzz(func(t *testing.T, content []byte) {
		if !json.Valid(content) {
			t.Skip()
		}
		base := Command{CommandID: "x", Type: CmdSubmitMessage, ConversationID: "c", Content: content}
		want, err := CommandDigest(base)
		if err != nil {
			t.Skip() // accepted JSON that the digest refuses is fine, as long as it is consistent
		}
		var compact, indented bytes.Buffer
		if err := json.Compact(&compact, content); err != nil {
			t.Fatal(err)
		}
		if err := json.Indent(&indented, content, "  ", "\t"); err != nil {
			t.Fatal(err)
		}
		for name, variant := range map[string][]byte{"compact": compact.Bytes(), "indented": indented.Bytes()} {
			c := base
			c.Content = variant
			got, err := CommandDigest(c)
			if err != nil {
				t.Fatalf("%s variant fails: %v", name, err)
			}
			if got != want {
				t.Fatalf("digest changed with formatting (%s): %s vs %s", name, got, want)
			}
		}
		other := base
		other.CommandID = "different"
		if d, _ := CommandDigest(other); d != want {
			t.Fatal("the command_id must not be part of the digest")
		}
	})
}
