// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

func TestACancelWhileAModelIsOpeningExitsAsCancelled(t *testing.T) {
	for _, role := range []string{"judge", "user"} {
		t.Run(role, func(t *testing.T) {
			url, _ := startStating(t, "local", "sandbox")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stop := func(ctx context.Context) error { cancel(); return ctx.Err() }
			c := Config{
				Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true,
				openJudgeModel: func(ctx context.Context, _ models.Config) (judge.Model, error) { return nil, stop(ctx) },
				openUserModel:  func(ctx context.Context, _ models.Config) (simuser.Model, error) { return nil, stop(ctx) },
			}
			var args []string
			if role == "judge" {
				args = judgeArgs(t, url, judgeFlags()...)
			} else {
				args = userArgs(t, url, mixedSpecs(t), modelFlags("--job-dir", filepath.Join(t.TempDir(), "job"))...)
			}
			var out bytes.Buffer
			if code := Run(ctx, args, &out, &out, c); code != TestCodes.Cancelled {
				t.Fatalf("exit %d:\n%s", code, out.String())
			}
		})
	}
}

// A regrade leaves out the trials that never ran, so a comparison of a cancelled job could say "no regression".
func TestARegradeOfACancelledJobWithABaselineIsRefused(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	whole := filepath.Join(t.TempDir(), "whole")
	if code, printed := (&fakeJudge{}).run(judgeArgs(t, url, judgeFlags("--job-dir", whole, "--k", "2")...)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, printed)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	j := &cancelAtJudge{at: 1, cancel: cancel}
	dir := filepath.Join(t.TempDir(), "job")
	var printed bytes.Buffer
	code := Run(ctx, judgeArgs(t, url, judgeFlags("--job-dir", dir, "--k", "2")...), &printed, &printed, Config{
		Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true,
		openJudgeModel: func(context.Context, models.Config) (judge.Model, error) { return j, nil },
	})
	if code != TestCodes.Cancelled {
		t.Fatalf("exit %d:\n%s", code, printed.String())
	}
	code, out := execRegrade(t, dir, "--baseline", filepath.Join(whole, "result.json"))
	if code != TestCodes.Usage || !strings.Contains(out, "test resume") {
		t.Fatalf("exit %d, want %d:\n%s", code, TestCodes.Usage, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "regrades")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused regrade wrote one: %v", err)
	}
	// Without a baseline nothing is compared, so the job is still graded again.
	if _, out = execRegrade(t, dir); !strings.Contains(out, filepath.Join(dir, "regrades", "1")) {
		t.Errorf("plain regrade:\n%s", out)
	}
}

func TestABaselineOfACancelledRunIsRefused(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	base := filepath.Join(t.TempDir(), "base.json")
	var out bytes.Buffer
	c := Config{Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true}
	args := judgeArgs(t, url)
	if code := Run(t.Context(), append(args, "--out", base), &out, &out, c); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	raw, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base, bytes.Replace(raw, []byte("{"), []byte(`{"cancelled":true,`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Run(t.Context(), append(args, "--baseline", base), &out, &out, c); code != TestCodes.Usage || !strings.Contains(out.String(), "was cancelled") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}
