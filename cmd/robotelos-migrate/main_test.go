// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestVersionFlagPrintsTheVersionAndNeedsNoDatabase(t *testing.T) {
	var out bytes.Buffer
	handled, err := execute(context.Background(), []string{"--version"}, func(string) string { return "" }, &out)
	if !handled || err != nil || !strings.HasPrefix(out.String(), "robotelos-migrate ") {
		t.Fatalf("handled = %v, err = %v, out = %q", handled, err, out.String())
	}
}

func TestVersionAfterASubcommandIsNotTheVersionFlag(t *testing.T) {
	var out bytes.Buffer
	handled, err := execute(context.Background(), []string{"status", "--version"}, func(string) string { return "" }, &out)
	if handled || err == nil {
		t.Fatalf("status --version: handled = %v, err = %v", handled, err)
	}
	if strings.Contains(out.String(), "robotelos-migrate ") {
		t.Fatalf("printed a version: %q", out.String())
	}
}

func TestNoArgumentIsUpAndStillNeedsTheDatabaseURL(t *testing.T) {
	var out bytes.Buffer
	handled, err := execute(context.Background(), nil, func(string) string { return "" }, &out)
	if handled || err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL is required") {
		t.Fatalf("handled = %v, err = %v", handled, err)
	}
}
