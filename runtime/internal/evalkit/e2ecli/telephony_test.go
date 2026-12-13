// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTelephonyActionDoesNotPassMissingOrFailedEvidence(t *testing.T) {
	action := ConfigureTelephony(nil, Config{Name: "robotelos test telephony", Codes: TestCodes})
	for _, tc := range []struct {
		checks string
		code   int
		field  string
	}{
		{`{}`, TestCodes.Incomplete, "missing"},
		{`{"after-human-a-to-b":false}`, TestCodes.Failed, "failed"},
	} {
		path := filepath.Join(t.TempDir(), "evidence.json")
		raw := `{"version":1,"profile":"sip-lab","checks":` + tc.checks + `}`
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		if code := action(t.Context(), []string{path}, &out, &stderr); code != tc.code ||
			!strings.Contains(out.String(), tc.field) || stderr.Len() != 0 {
			t.Fatalf("exit %d, out %q, err %q", code, &out, &stderr)
		}
	}
}
