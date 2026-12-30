// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/robotelos/robotelos/internal/filelock"
)

// resourceLockWait is how long dev up or dev down waits for the other to finish with the containers.
var resourceLockWait = 30 * time.Second

// lockResources takes the lock on the state and the Docker resources: dev up holds it from the load of the state to the last creation, dev
// down while it checks, removes and saves. It is another lock than the run lock, which is held for a few file operations only.
func lockResources(ctx context.Context, o Options) (*filelock.Lock, error) {
	return lockFileWait(ctx, filepath.Join(o.StateDir, "resources.lock"), resourceLockWait,
		"another robotelos dev command is creating or removing the containers; try again when it is done")
}

// database is where the processes reach one PostgreSQL: the owner's URL and the address to wait for.
type database struct{ owner, addr string }

// startResources loads the state and starts the containers of the stack, under the resource lock.
func startResources(ctx context.Context, o Options, logger *slog.Logger) (st State, data, control database, err error) {
	lock, err := lockResources(ctx, o)
	if err != nil {
		return State{}, database{}, database{}, err
	}
	defer func() { _ = lock.Release() }()
	if st, err = LoadOrCreateState(o.StateDir); err != nil {
		return State{}, database{}, database{}, err
	}
	data, control, err = prepareResources(ctx, o, &st, logger)
	return st, data, control, err
}

// prepareResources checks every resource first and refuses before it changes anything; then it saves the records, and only then it creates
// or starts the containers. A failure on the way leaves the records, and the next start goes on from there. The caller holds the resource
// lock. With an external database no Docker call is made for it, and an earlier record stays.
func prepareResources(ctx context.Context, o Options, st *State, logger *slog.Logger) (data, control database, err error) {
	if st.InstallationID == "" { // LoadOrCreateState gives one; without it nothing could be labelled
		return data, control, errors.New("the state has no installation id; nothing was changed")
	}
	if o.DatabaseURL != "" {
		if data, err = externalDatabaseOf(o.DatabaseURL, dataURLSource); err != nil {
			return data, control, err
		}
	}
	if o.controlPlane() && o.ControlDatabaseURL != "" {
		if control, err = externalDatabaseOf(o.ControlDatabaseURL, controlURLSource); err != nil {
			return data, control, err
		}
	}
	next := *st
	if o.usesDocker() {
		if err := recoverRecords(ctx, o, &next, dockerInspector()); err != nil {
			return data, control, refusal([]error{err}, "nothing was changed")
		}
	}
	res, problems := inspectStack(ctx, o, next, dockerInspector())
	if err := refusal(problems, "nothing was changed"); err != nil {
		return data, control, err
	}
	if res.data != nil {
		next.DataContainer = res.data.next()
	}
	if res.control != nil {
		next.ControlContainer = res.control.next()
	}
	if next != *st {
		if err := saveState(o.StateDir, next); err != nil {
			return data, control, err
		}
		*st = next
	}
	if res.data != nil {
		if data, err = res.data.start(ctx, *st, logger); err != nil {
			return data, control, err
		}
	}
	if res.control != nil {
		if control, err = res.control.start(ctx, *st, logger); err != nil {
			return data, control, err
		}
	}
	if res.keycloak != nil {
		if err := startKeycloak(ctx, o, st, *res.keycloak, logger); err != nil {
			return data, control, err
		}
	}
	return data, control, nil
}

func externalDatabaseOf(raw, source string) (database, error) {
	addr, err := externalURL(raw, source)
	if err != nil {
		return database{}, err
	}
	return database{owner: raw, addr: addr}, nil
}

// start creates what is absent, with the label, and starts a stopped container by its id. The record is saved already. Right before a
// server starts, it looks once more for another container on the volume.
func (r *pgResources) start(ctx context.Context, st State, logger *slog.Logger) (database, error) {
	c := r.want
	if err := writeEnvFile(c, st); err != nil {
		return database{}, err
	}
	if r.volume == nil {
		if err := r.createVolume(ctx, st.InstallationID); err != nil {
			return database{}, err
		}
	}
	switch {
	case r.container == nil:
		if err := r.checkHolders(ctx, dockerInspector()); err != nil {
			return database{}, err
		}
		if _, err := docker(ctx, dockerRunArgs(c, st.InstallationID)...); err != nil {
			return database{}, err
		}
	case r.container.Status != "running": // exited, created, paused
		if err := r.checkHolders(ctx, dockerInspector()); err != nil {
			return database{}, err
		}
		if _, err := docker(ctx, "start", r.container.ID); err != nil {
			return database{}, err
		}
	}
	logger.Info("PostgreSQL container ready", "container", c.name)
	return database{owner: c.ownerURL(st), addr: c.addr()}, nil
}

// createVolume creates the volume and reads its label back: docker volume create succeeds silently when a volume of that name exists, so
// one that appeared since the check would be used without a word. Such a volume is refused and kept.
func (r *pgResources) createVolume(ctx context.Context, installation string) error {
	if _, err := docker(ctx, "volume", "create", "--label", installationLabel+"="+installation, r.want.volume); err != nil {
		return err
	}
	v, err := inspectVolume(ctx, r.want.volume)
	if err != nil {
		return err
	}
	if v == nil {
		return fmt.Errorf("the volume %s is gone right after it was created", r.want.volume)
	}
	return claim{kind: "volume", name: r.want.volume, from: provenanceCreated, labels: v.Labels, ways: r.ways()}.check(installation)
}

// remove removes the container and, with removeData, a volume that this installation created. An adopted volume is kept, with the command
// that deletes it. done is true when nothing of the record is left. The caller has checked that both are ours.
func (r *pgResources) remove(ctx context.Context, removeData bool, stdout io.Writer) (done bool, err error) {
	if err := removeFound(ctx, r.want.name, r.container, stdout); err != nil {
		return false, err
	}
	switch {
	case !removeData:
		return false, nil
	case r.volume == nil:
		_, _ = fmt.Fprintf(stdout, "volume %s does not exist\n", r.want.volume)
		return true, nil
	case r.rec.VolumeFrom != provenanceCreated:
		_, _ = fmt.Fprintf(stdout, "volume %s is kept: this installation adopted it and did not create it. To delete its data for good: docker volume rm %s\n", r.want.volume, r.want.volume)
		return false, nil
	}
	if _, err := docker(ctx, "volume", "rm", r.want.volume); err != nil {
		return false, err
	}
	_, _ = fmt.Fprintf(stdout, "removed volume %s\n", r.want.volume)
	return true, nil
}

// removeFound removes the inspected container by its id; nil means that there is none.
func removeFound(ctx context.Context, name string, c *containerInfo, stdout io.Writer) error {
	if c == nil {
		_, _ = fmt.Fprintf(stdout, "container %s does not exist\n", name)
		return nil
	}
	if _, err := docker(ctx, "rm", "-f", c.ID); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "removed container %s\n", name)
	return nil
}

// recordKey is the name of the record in the state file.
func (c pgContainer) recordKey() string {
	if c.control {
		return "control_container"
	}
	return "data_container"
}

// recordedOr returns the container with the names of the record, or its own when there is none.
func (c pgContainer) recordedOr(rec ContainerRecord) pgContainer {
	if !rec.zero() {
		c.name, c.volume = rec.Container, rec.Volume
	}
	return c
}

// Down stops the processes and then removes the containers of the stack; with removeData also the volumes that this installation created.
// It checks all of them first: when one that the state records is not ours, or Docker does not answer clearly, it removes nothing and fails.
// A data database that the state does not record is left alone, and Down says so. It reads the state without creating it. The state
// directory and the context stay, so the next Up reuses them.
func Down(ctx context.Context, o Options, removeData bool, stdout io.Writer) error {
	o = o.withDefaults()
	if err := stopFromPidFile(ctx, o, stdout); err != nil {
		return err
	}
	lock, err := lockResources(ctx, o)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	st, _, err := readState(o.StateDir)
	if err != nil {
		return fmt.Errorf("read the state to find the containers: %w", err)
	}
	loaded := st
	external := o.externalDatabase()
	if !external || st.KeycloakContainer != "" {
		// Without a record no Docker call is made for Keycloak, and none for an external database.
		if err := requireDocker(ctx); err != nil {
			return err
		}
		if err := recoverRecords(ctx, o, &st, dockerInspector()); err != nil {
			return refusal([]error{err}, "nothing was removed")
		}
	}
	res, notes, err := inspectForDown(ctx, o, st, external)
	if err != nil {
		return err
	}
	// Before anything is removed: the finished records, and the volume times that only a container of ours vouches for.
	if res.data != nil {
		st.DataContainer = res.data.withVolumeTime(st.DataContainer)
	}
	if res.control != nil {
		st.ControlContainer = res.control.withVolumeTime(st.ControlContainer)
	}
	if st != loaded && !st.recovering {
		if err := st.identify(o.StateDir); err != nil {
			return err
		}
		if err := saveState(o.StateDir, st); err != nil {
			return err
		}
	}
	if st.KeycloakContainer != "" {
		if err := removeFound(ctx, st.KeycloakContainer, res.keycloak.current, stdout); err != nil {
			return err
		}
		st.clearKeycloak()
		if err := saveState(o.StateDir, st); err != nil {
			return err
		}
	}
	if external {
		// An external data database implies an external control database, so no database here is ours to remove.
		_, _ = fmt.Fprintln(stdout, "the database is external (--database-url-file or ROBOTELOS_DEV_DATABASE_URL): nothing to remove")
		for _, e := range []struct {
			what string
			rec  ContainerRecord
		}{{"data", st.DataContainer}, {"control", st.ControlContainer}} {
			if !e.rec.zero() {
				_, _ = fmt.Fprintf(stdout, "the %s database container %s and volume %s of an earlier start remain; remove them with docker rm -f %s and docker volume rm %s\n",
					e.what, e.rec.Container, e.rec.Volume, e.rec.Container, e.rec.Volume)
			}
		}
		return nil
	}
	for _, d := range []struct {
		found *pgResources
		rec   *ContainerRecord
	}{{res.data, &st.DataContainer}, {res.control, &st.ControlContainer}} {
		if d.found == nil {
			continue
		}
		done, err := d.found.remove(ctx, removeData, stdout)
		if err != nil {
			return err
		}
		if done {
			*d.rec = ContainerRecord{}
			if err := saveState(o.StateDir, st); err != nil {
				return err
			}
		}
	}
	for _, n := range notes {
		_, _ = fmt.Fprintln(stdout, n)
	}
	return nil
}

// inspectForDown reads and judges what dev down will remove: only what the state records. notes describe an unrecorded data database,
// which is left alone.
func inspectForDown(ctx context.Context, o Options, st State, external bool) (res stackResources, notes []string, err error) {
	var problems []error
	if st.KeycloakContainer != "" {
		k, found := inspectKeycloak(ctx, o, st.KeycloakContainer, st, dockerInspector())
		res.keycloak = k
		problems = append(problems, found...)
	}
	if !external {
		for _, d := range []struct {
			c   pgContainer
			rec ContainerRecord
			dst **pgResources
		}{{o.dataContainer(), st.DataContainer, &res.data}, {o.controlContainer(), st.ControlContainer, &res.control}} {
			if d.c.control && d.rec.zero() {
				continue
			}
			c := d.c.recordedOr(d.rec)
			r, err := inspectDatabase(ctx, c, d.rec, dockerInspector())
			if err != nil {
				problems = append(problems, err)
				continue
			}
			found := r.problems(st.InstallationID)
			switch {
			case !d.rec.zero():
				*d.dst = r
				problems = append(problems, found...)
			case len(found) == 0:
				notes = append(notes, fmt.Sprintf("container %s does not exist", c.name))
			default:
				for _, f := range found {
					notes = append(notes, "left alone: "+f.Error())
				}
			}
		}
	}
	return res, notes, refusal(problems, "nothing was removed")
}

// describe is the text of dev status for a container that must be ours: its Docker state, or why it is not ours.
func describe(c *containerInfo, problem error, missing string) string {
	switch {
	case c == nil:
		return missing
	case problem != nil:
		return "not this installation's: " + problem.Error()
	}
	return c.Status
}

// databaseStatus reads one database for dev status and returns its lines.
func databaseStatus(ctx context.Context, c pgContainer, rec ContainerRecord, installation, label string) ([]string, error) {
	c = c.recordedOr(rec)
	r, err := inspectDatabase(ctx, c, rec, dockerInspector())
	if err != nil {
		return nil, err
	}
	var problem error
	if r.container != nil {
		problem = r.checkContainer(installation)
	}
	lines := []string{fmt.Sprintf("%s container %s: %s", label, c.name, describe(r.container, problem, "not created (run robotelos dev up)"))}
	if r.volume != nil {
		if err := r.volumeClaim(installation).check(installation); err != nil {
			lines = append(lines, fmt.Sprintf("%s volume %s: not this installation's: %s", label, c.volume, err))
		}
	}
	return lines, nil
}

// ContainerState returns the Docker state of the data database's container: "" when it does not exist, "external" when the database is not
// a container of the stack (then Docker is not called), and "foreign" when a container of the name is not this installation's.
func ContainerState(ctx context.Context, o Options) (string, error) {
	o = o.withDefaults()
	if o.externalDatabase() {
		return "external", nil
	}
	st, _, err := readState(o.StateDir)
	if err != nil {
		return "", err
	}
	if err := requireDocker(ctx); err != nil {
		return "", err
	}
	if err := recoverRecords(ctx, o, &st, dockerInspector()); err != nil {
		return "", err
	}
	r, err := inspectDatabase(ctx, o.dataContainer().recordedOr(st.DataContainer), st.DataContainer, dockerInspector())
	switch {
	case err != nil:
		return "", err
	case r.container == nil:
		return "", nil
	case r.checkContainer(st.InstallationID) != nil:
		return "foreign", nil
	}
	return r.container.Status, nil
}
