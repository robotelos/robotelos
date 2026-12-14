// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

// ConfigureTelephony grades reports from independent SIP/RTP lab drivers.
func ConfigureTelephony(flags *pflag.FlagSet, c Config) Action {
	var admission, ims, portability bool
	if flags != nil {
		flags.BoolVar(&admission, "require-admission", false, "also require scoped consent, announcement, retry and revocation evidence")
		flags.BoolVar(&ims, "require-ims", false, "require one pinned IMS qualification report")
		flags.BoolVar(&portability, "require-ims-portability", false, "require two pinned IMS qualification reports for the same profile")
	}
	return func(_ context.Context, args []string, stdout, stderr io.Writer) int {
		want := 1
		if portability {
			want = 2
		}
		if len(args) != want || (ims && portability) || (admission && (ims || portability)) {
			_, _ = fmt.Fprintf(stderr, "usage: %s [--require-admission|--require-ims] EVIDENCE.json or --require-ims-portability FIRST.json SECOND.json\n", c.Name)
			return c.Codes.Usage
		}
		record, err := readTelephonyFile(args[0])
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return c.Codes.Usage
		}
		var report any
		var failed, missing bool
		if portability {
			other, err := readTelephonyFile(args[1])
			if err != nil {
				_, _ = fmt.Fprintln(stderr, err)
				return c.Codes.Usage
			}
			result := telephony.GradeIMSPortability(record, other)
			report = result
			failed = len(result.Mismatches) != 0
			for _, run := range result.Runs {
				failed = failed || len(run.Failed) != 0
				missing = missing || len(run.Missing) != 0
			}
		} else {
			result := record.Grade()
			switch {
			case ims:
				result = record.GradeIMS()
			case admission:
				result = record.GradeAdmission()
			}
			report = result
			failed, missing = len(result.Failed) != 0, len(result.Missing) != 0
		}
		if err := json.NewEncoder(stdout).Encode(report); err != nil {
			_, _ = fmt.Fprintf(stderr, "write telephony result: %v\n", err)
			return c.Codes.Error
		}
		switch {
		case failed:
			return c.Codes.Failed
		case missing:
			return c.Codes.Incomplete
		}
		return c.Codes.Pass
	}
}

func readTelephonyFile(path string) (telephony.Evidence, error) {
	file, err := os.Open(path)
	if err != nil {
		return telephony.Evidence{}, fmt.Errorf("open telephony evidence: %w", err)
	}
	defer func() { _ = file.Close() }()
	return telephony.Read(file)
}
