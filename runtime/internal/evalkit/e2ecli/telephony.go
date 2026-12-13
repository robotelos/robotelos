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

// ConfigureTelephony grades one report from an independent SIP/RTP lab driver.
func ConfigureTelephony(flags *pflag.FlagSet, c Config) Action {
	var admission bool
	if flags != nil {
		flags.BoolVar(&admission, "require-admission", false, "also require scoped consent, announcement, retry and revocation evidence")
	}
	return func(_ context.Context, args []string, stdout, stderr io.Writer) int {
		if len(args) != 1 {
			_, _ = fmt.Fprintf(stderr, "usage: %s EVIDENCE.json\n", c.Name)
			return c.Codes.Usage
		}
		file, err := os.Open(args[0])
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return c.Codes.Usage
		}
		defer func() { _ = file.Close() }()
		record, err := telephony.Read(file)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return c.Codes.Usage
		}
		report := record.Grade()
		if admission {
			report = record.GradeAdmission()
		}
		if err := json.NewEncoder(stdout).Encode(report); err != nil {
			_, _ = fmt.Fprintf(stderr, "write telephony result: %v\n", err)
			return c.Codes.Error
		}
		switch {
		case len(report.Failed) > 0:
			return c.Codes.Failed
		case len(report.Missing) > 0:
			return c.Codes.Incomplete
		}
		return c.Codes.Pass
	}
}
