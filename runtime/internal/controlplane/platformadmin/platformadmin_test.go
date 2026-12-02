// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformadmin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformadmin"
)

const adminID = "00000000-0000-0000-0000-00000000ad01"

func TestOnlyTheConfiguredAdministratorsAreAdministrators(t *testing.T) {
	svc := platformadmin.New(nil, func(id string) bool { return id == adminID })
	if !svc.IsAdmin(adminID) || svc.IsAdmin("00000000-0000-0000-0000-00000000ad02") || svc.IsAdmin("") {
		t.Fatal("the configured administrator, another user and nobody: only the first is an administrator")
	}
}

func TestNobodyIsAnAdministratorWithoutConfiguredAdministrators(t *testing.T) {
	svc := platformadmin.New(nil, nil)
	if svc.IsAdmin(adminID) {
		t.Fatal("an administrator without any configured")
	}
	if _, err := svc.Dashboard(context.Background(), adminID); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("the dashboard without configured administrators: %v, want forbidden", err)
	}
}

func TestTheDashboardNeedsTheControlDatabase(t *testing.T) {
	svc := platformadmin.New(nil, func(id string) bool { return id == adminID })
	if _, err := svc.Dashboard(context.Background(), adminID); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("an administrator without a control database: %v, want failed precondition", err)
	}
}
