// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/ims/compat/catalog"
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

// ConfigureTelephony grades one report from an independent SIP/RTP lab driver. With
// --profile it grades a version 2 result file against that compatibility profile. The flag
// alone chooses the reader, so the content of a file cannot choose a weaker grade.
func ConfigureTelephony(flags *pflag.FlagSet, c Config) Action {
	var admission bool
	var profile string
	if flags != nil {
		flags.BoolVar(&admission, "require-admission", false, "also require scoped consent, announcement, retry and revocation evidence")
		flags.StringVar(&profile, "profile", "", "grade a version 2 result file against the compatibility profile `ID` (ims-isc-as-proxy, sip-stateless-proxy or ims-ordinary-calls)")
	}
	return func(_ context.Context, args []string, stdout, stderr io.Writer) int {
		withProfile := flags != nil && flags.Changed("profile")
		if withProfile && admission {
			_, _ = fmt.Fprintln(stderr, "--require-admission and --profile cannot be used together")
			return c.Codes.Usage
		}
		if len(args) != 1 {
			_, _ = fmt.Fprintf(stderr, "usage: %s EVIDENCE.json [--require-admission | --profile ID]\n", c.Name)
			return c.Codes.Usage
		}
		if withProfile {
			return gradeProfile(args[0], profile, catalog.Load, c.Codes, stdout, stderr)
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
		case !report.Passed: // checks are missing, or the criterion does not apply
			return c.Codes.Incomplete
		}
		return c.Codes.Pass
	}
}

// gradeProfile prints the verdict of one profile. stdout stays empty when there is none.
func gradeProfile(path, profile string, load func() (telephony.Catalog, error), codes ExitCodes, stdout, stderr io.Writer) int {
	cases, err := load()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return codes.Error
	}
	var known []string
	for _, item := range cases.Profiles {
		known = append(known, item.ID)
	}
	if !slices.Contains(known, profile) {
		_, _ = fmt.Fprintf(stderr, "unknown profile %q, known profiles: %s\n", profile, strings.Join(known, ", "))
		return codes.Usage
	}
	file, err := os.Open(path)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return codes.Usage
	}
	defer func() { _ = file.Close() }()
	run, err := telephony.ReadRun(file)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return codes.Usage
	}
	verdict, err := telephony.GradeProfile(run, cases, profile)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return codes.Usage
	}
	if err := json.NewEncoder(stdout).Encode(verdict); err != nil {
		_, _ = fmt.Fprintf(stderr, "write telephony result: %v\n", err)
		return codes.Error
	}
	switch verdict.Status() {
	case telephony.StatusPass:
		return codes.Pass
	case telephony.StatusFailed:
		return codes.Failed
	default:
		return codes.Incomplete
	}
}
