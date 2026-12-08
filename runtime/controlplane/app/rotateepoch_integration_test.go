//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import (
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

func TestRotatingTheEpochChangesItAndWakesEveryFleetAndNeedsConfirmation(t *testing.T) {
	env := platformtest.New(t)
	epoch := func() string { return platformtest.Value[string](env, `SELECT epoch::text FROM control_epoch`) }
	before := epoch()
	// The command runs as robotelos_control, the role the control plane's workers use, not as the superuser.
	asControl := map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": env.Schema.Control}

	if code, _, errOut := rotate(t, asControl); code != 2 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("without --yes: code = %d, stderr = %q, want 2 naming --yes", code, errOut)
	}
	if code, _, errOut := rotate(t, nil, "--yes"); code != 2 || !strings.Contains(errOut, "ROBOTELOS_CONTROL_DATABASE_URL") {
		t.Fatalf("without a database: code = %d, stderr = %q", code, errOut)
	}
	if epoch() != before {
		t.Fatal("a refused command rotated the epoch")
	}

	fleet := env.NewFleet("nonprod")
	env.Exec(`UPDATE fleet_revisions SET revision = 4 WHERE fleet_id = $1`, fleet.ID)
	code, out, errOut := rotate(t, asControl, "--yes")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q, want 0", code, errOut)
	}
	after := epoch()
	revision := platformtest.Value[int64](env, `SELECT revision FROM fleet_revisions WHERE fleet_id = $1`, fleet.ID)
	if after == before || revision != 5 || !strings.Contains(out, after) {
		t.Fatalf("epoch %s -> %s, revision %d, output %q: want a new epoch, revision 5, and the epoch printed", before, after, revision, out)
	}
}

// A login that row level security hides the fleets from must fail the command and leave the epoch alone;
// success with no fleet woken would leave every fleet refusing the restored snapshot.
func TestRotatingTheEpochFailsWhenTheRoleCannotSeeTheFleets(t *testing.T) {
	env := platformtest.New(t)
	env.NewFleet("nonprod")
	epoch := func() string { return platformtest.Value[string](env, `SELECT epoch::text FROM control_epoch`) }
	before := epoch()

	// The application role may read the epoch and some fleet columns, but not rotate anything.
	if code, out, errOut := rotate(t, map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": env.Schema.App}, "--yes"); code != 1 || out != "" || errOut == "" {
		t.Fatalf("as robotelos_app: code = %d, stdout = %q, stderr = %q, want 1, nothing on stdout and a reason", code, out, errOut)
	}
	// The control role with its revisions hidden updates none of the fleet's revisions.
	env.Exec(`DROP POLICY control_all ON fleet_revisions`)
	env.Exec(`CREATE POLICY control_all ON fleet_revisions FOR ALL TO robotelos_control USING (false) WITH CHECK (false)`)
	code, out, errOut := rotate(t, map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": env.Schema.Control}, "--yes")
	if code != 1 || out != "" || !strings.Contains(errOut, "0 fleet revisions") {
		t.Fatalf("with hidden revisions: code = %d, stdout = %q, stderr = %q, want 1 and the counts", code, out, errOut)
	}
	if after := epoch(); after != before {
		t.Fatalf("a failed command rotated the epoch %s -> %s", before, after)
	}
}
