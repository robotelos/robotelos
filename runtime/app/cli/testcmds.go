// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2ecli"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
)

// exitError ends the command with a given exit status. A non-empty Msg is printed after "robotelos: ".
type exitError struct {
	Code int
	Msg  string
}

func (e *exitError) Error() string { return e.Msg }

// exitStatus is the exit status for the error a command returned, printing what it says to stderr.
func exitStatus(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	if ee, ok := errors.AsType[*exitError](err); ok {
		if ee.Msg != "" {
			_, _ = fmt.Fprintln(stderr, "robotelos:", ee.Msg)
		}
		return ee.Code
	}
	_, _ = fmt.Fprintln(stderr, "robotelos:", err)
	return 1
}

const (
	testRunUsage  = "robotelos test run [PATH] [flags]"
	testLintUsage = "robotelos test lint PATH..."
	// testResumeUsage continues a job directory made by robotelos test run --job-dir.
	testResumeUsage = "robotelos test resume DIR [--parallel N] [--baseline FILE] [--out FILE]"
	// testRegradeUsage and testDiffUsage read job directories and contact no target.
	testRegradeUsage = "robotelos test regrade DIR [--baseline FILE]"
	testDiffUsage    = "robotelos test diff BASE DIR [--regrade N]"
	// testAgreementUsage compares the advisory judge of stored reports with the labels of people and contacts no target.
	testAgreementUsage = "robotelos test judge-agreement LABELS.json"
	// testControlsUsage is a development tool: a release build refuses it.
	testControlsUsage = "robotelos test controls PATH [--profile live|scripted] [--control NAME ...]"
)

func addTestCommands(root *cobra.Command, getenv func(string) string, explicit *string, d deps) {
	group := commandPath(root, "test")
	group.Short = "Run and evaluate scenario tests"

	specs := []struct {
		name  string
		usage string
		short string
		long  string
		setup func(*pflag.FlagSet, e2ecli.Config) e2ecli.Action
	}{
		{
			"run", testRunUsage, "Run scenario specs against a target",
			"--env is an alias for --environment. --job-dir stores each text trial and the name of the token variable.\n" +
				"Exit codes: 0 passed, 1 failed, 2 usage, 3 incomplete, 4 error or UNKNOWN trial, 5 cancelled, 6 job directory in use.", e2ecli.ConfigureRun,
		},
		{
			"telephony", "robotelos test telephony EVIDENCE.json [--require-admission | --profile ID]", "Grade a native telephony lab report",
			"Check decoded bidirectional audio before, during and after participation and confirmed assistant resource cleanup.\n" +
				"With --profile, grade a version 2 result file against a compatibility profile instead.\n" +
				"Exit codes: 0 passed, 1 failed, 2 usage, 3 incomplete, 4 error.", e2ecli.ConfigureTelephony,
		},
		{
			"resume", testResumeUsage, "Continue an interrupted job",
			"Finished attempts are retained. An attempt started without a result is UNKNOWN (exit 4).\n" +
				"An UNKNOWN attempt can be retried only against a sandbox target after its deadline. Exit codes match test run.", e2ecli.ConfigureResume,
		},
		{
			"regrade", testRegradeUsage, "Grade a stored job again",
			"Grade stored conversations against the current specs without contacting a target. Results go to DIR/regrades/N.\n" +
				"Exit codes match test run. Exit 2 writes nothing when a trial cannot be graded again.", e2ecli.ConfigureRegrade,
		},
		{
			"diff", testDiffUsage, "Compare two stored jobs",
			"Compare the latest regrade of each job, or result.json if there is no regrade.\n" +
				"Exit 0 on no regression, 1 on regression, 2 on missing or incomparable runs, 4 on an UNKNOWN trial. Exit 4 takes precedence over 1.", e2ecli.ConfigureDiff,
		},
		{
			"judge-agreement", testAgreementUsage, "Compare the advisory model judge with people",
			"Compare the advisory judge of stored reports with the labels of people. The agreement gates nothing.\n" +
				"Exit 0 when the labels could be compared, 2 when the labels or reports cannot be compared.", e2ecli.ConfigureJudgeAgreement,
		},
	}
	for _, spec := range specs {
		path := "test " + spec.name
		cmd := commandPath(root, path)
		cmd.Short = spec.short
		cmd.Long = spec.short + "\n\n" + spec.long
		setCommandUsage(cmd, strings.TrimPrefix(spec.usage, "robotelos "))
		if path == "test run" {
			cmd.Flags().SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
				if name == "env" {
					return "environment"
				}
				return pflag.NormalizedName(name)
			})
		}
		cfg := e2ecli.Config{Name: "robotelos " + path, Codes: e2ecli.TestCodes, VerifyTarget: true}
		if path == "test run" {
			cfg.AccountPersonas = accountPersonaLister(getenv, explicit, d) // resume plays the snapshot of the job and needs no login
		}
		action := spec.setup(cmd.Flags(), cfg)
		bindTestCommand(cmd, path, getenv, func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			if code := action(ctx, args, stdout, stderr); code != 0 {
				return &exitError{Code: code}
			}
			return nil
		})
	}

	lint := commandPath(root, "test lint")
	lint.Short = "Check scenario specs for weak assertions"
	lint.Long = "Find specs that a silent agent can pass. Exit 1 on an issue or 2 when a spec cannot be read or decoded."
	setCommandUsage(lint, strings.TrimPrefix(testLintUsage, "robotelos "))
	bindTestCommand(lint, "test lint", getenv, func(_ context.Context, args []string, stdout, stderr io.Writer) error {
		return testLintCommand(args, stdout, stderr)
	})
	controls := commandPath(root, "test controls")
	controls.Short = "Run negative controls against scenario specs"
	controls.Long = "Run negative controls in process. Requires a build with -tags devtools.\n" +
		"Exit codes: 0 passed, 1 weak spec, 2 usage, 3 no cell proven by content, 4 error, 5 cancelled."
	setCommandUsage(controls, strings.TrimPrefix(testControlsUsage, "robotelos "))
	bindTestCommand(controls, "test controls", getenv, testControlsCommand(controls))
}

func bindTestCommand(cmd *cobra.Command, path string, getenv func(string) string, action commandAction) {
	bindCommand(cmd, path, getenv, action)
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &exitError{Code: 2, Msg: err.Error()}
	})
}

// testLintCommand reports what is wrong with the specs as tests: 0 clean, 1 issues, 2 a spec that
// cannot be read or decoded, or a usage error.
func testLintCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return &exitError{Code: 2, Msg: "usage: " + testLintUsage}
	}
	var files []string
	for _, p := range args {
		found, err := specFiles(p)
		if err != nil {
			return &exitError{Code: 2, Msg: err.Error()}
		}
		files = append(files, found...)
	}
	specs, issues, unreadable := 0, 0, 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		var s evals.Spec
		if err == nil {
			s, err = evals.Decode(raw)
		}
		if err != nil {
			unreadable++
			_, _ = fmt.Fprintf(stderr, "%s: cannot be decoded: %v\n", f, err)
			continue
		}
		specs++
		if s.PersonaRef != "" {
			p, err := loadPersonaRef(f, s.PersonaRef)
			switch {
			case err != nil:
				issues++
				_, _ = fmt.Fprintf(stdout, "%s: %s: all: persona_ref: %v\n", f, s.ID, err)
			case s.User == nil:
				if fields := fieldsWithoutEffect(p); len(fields) > 0 {
					_, _ = fmt.Fprintf(stdout, "%s: %s: note: the persona has fields that have no effect without a user block (%s)\n", f, s.ID, strings.Join(fields, ", "))
				}
			}
		}
		for _, is := range evals.Lint(s) {
			issues++
			_, _ = fmt.Fprintf(stdout, "%s: %s: %s: %s: %s\n", f, is.SpecID, is.Profile, is.Code, is.Detail)
		}
	}
	_, _ = fmt.Fprintf(stdout, "%d specs, %d issues\n", specs, issues)
	switch {
	case unreadable > 0:
		return &exitError{Code: 2, Msg: fmt.Sprintf("%d spec files could not be decoded", unreadable)}
	case issues > 0:
		return &exitError{Code: 1}
	}
	return nil
}

// specFiles is the path itself if it is a file, or every .json file below it if it is a directory, without the personas folders below it.
func specFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("lint: %w", err)
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	var out []string
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != path && d.Name() == "personas" {
			return fs.SkipDir // personas, not specs
		}
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".json") {
			out = append(out, p)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("lint: walk %s: %w", path, err)
	}
	return out, nil
}

// loadPersonaRef loads the persona a spec file names.
func loadPersonaRef(specFile, ref string) (*controlplanev1.PersonaSpec, error) {
	path, err := e2e.PersonaPath(specFile, ref)
	if err != nil {
		return nil, err
	}
	return personas.Load(path)
}

// fieldsWithoutEffect are the set fields of a persona that a scripted user does not use. The name names it, a voice run takes tts_voice and
// spoken_language, and the script takes speech.
func fieldsWithoutEffect(p *controlplanev1.PersonaSpec) []string {
	var out []string
	m := p.ProtoReflect()
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		switch field.Name() {
		case "name", "tts_voice", "spoken_language", "speech":
		default:
			if m.Has(field) {
				out = append(out, string(field.Name()))
			}
		}
	}
	return out
}
