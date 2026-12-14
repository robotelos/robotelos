// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/schema"
)

func TestItWritesTheGeneratedSchemaToOut(t *testing.T) {
	out := filepath.Join(t.TempDir(), "schema.json")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want, err := schema.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("the file differs from the generated schema")
	}
	if stdout.String() != "wrote "+out+"\n" {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestTheDefaultIsTheRepositorySchemaFile(t *testing.T) {
	if f := newCommand().Flags().Lookup("out"); f == nil || f.DefValue != "protocol/schema/robotelos-protocol-v1.schema.json" {
		t.Fatalf("out flag = %+v", f)
	}
}

func TestAMissingDirectoryIsAFailure(t *testing.T) {
	out := filepath.Join(t.TempDir(), "missing", "schema.json")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--out", out}, &stdout, &stderr); code != 1 || !strings.HasPrefix(stderr.String(), "protocol-schema: write the schema:") {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

func TestUsageMistakesExitTwoAndHelpZero(t *testing.T) {
	for _, args := range [][]string{{"--nonsense"}, {"extra"}, {"-out", "x"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "--help") {
			t.Errorf("%v: exit %d: %s", args, code, stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-h"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "--out") {
		t.Errorf("-h: exit %d: %s", code, stdout.String())
	}
}
