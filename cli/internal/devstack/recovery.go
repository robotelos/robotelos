// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A version of the CLI before the installation id rewrites state.json with the fields it knows: the id, the origins and the record of the
// data database are gone. The id is therefore kept in a file of its own too, and the records are made again from the labels in Docker. A
// state without an id stays that way until every record is made, so a command that fails or refuses on the way loses nothing.

// installationIDPath is the file that holds the installation id alone. It is written before the state that names the id.
func installationIDPath(dir string) string { return filepath.Join(dir, "installation-id") }

// readInstallationID returns the id in its own file, or "" when there is no such file.
func readInstallationID(dir string) (string, error) {
	path := installationIDPath(dir)
	raw, err := readFileRetry(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	id := strings.TrimSpace(string(raw))
	if !installationIDRe.MatchString(id) {
		return "", fmt.Errorf("%s is damaged: it must hold 32 lowercase hexadecimal digits, the label %s of the containers and volumes; put the id back from there or from state.json",
			path, installationLabel)
	}
	return id, nil
}

// identify gives the state an installation id, unless it has one, and writes the id to its own file, unless it is there. It does not save
// the state: a state that is being recovered gets the id with the finished records only.
func (s *State) identify(dir string) error {
	saved, err := readInstallationID(dir)
	if err != nil {
		return err
	}
	if s.InstallationID == "" {
		if s.InstallationID = saved; saved == "" {
			b := make([]byte, 16)
			if _, err := rand.Read(b); err != nil {
				return fmt.Errorf("generate the installation id: %w", err)
			}
			s.InstallationID = hex.EncodeToString(b)
		}
	}
	if saved != "" {
		return nil
	}
	return replaceSecret(installationIDPath(dir), []byte(s.InstallationID+"\n"))
}

// withoutOrigins is a state that is still being recovered as it is saved: without the id and without what the records say about origins.
func (s State) withoutOrigins() State {
	s.InstallationID, s.KeycloakFrom, s.KeycloakContainerID = "", "", ""
	for _, r := range []*ContainerRecord{&s.DataContainer, &s.ControlContainer} {
		*r = ContainerRecord{Container: r.Container, Volume: r.Volume}
	}
	return s
}

// recoverRecords makes the records of a state without an installation id again: what carries our label is created by us, everything else
// that is recorded is of a version before the label. It reads Docker and changes the value only. An answer that is not clear is an error
// and leaves the value as it was. With an external data database the databases are not looked at, and the recovery stays open.
func recoverRecords(ctx context.Context, o Options, st *State, look inspector) error {
	if !st.recovering {
		return nil
	}
	next := *st
	if next.recovering = o.externalDatabase(); !next.recovering {
		for _, d := range []struct {
			c   pgContainer
			rec *ContainerRecord
		}{{o.dataContainer(), &next.DataContainer}, {o.controlContainer(), &next.ControlContainer}} {
			rec, err := recoverDatabase(ctx, d.c, *d.rec, st.InstallationID, look)
			if err != nil {
				return err
			}
			*d.rec = rec
		}
	}
	if next.KeycloakContainer != "" {
		c, err := look.container(ctx, next.KeycloakContainer)
		if err != nil {
			return err
		}
		next.KeycloakFrom, next.KeycloakContainerID = provenanceCreated, ""
		if c != nil && !labelledBy(c.Labels, st.InstallationID) {
			next.KeycloakFrom, next.KeycloakContainerID = provenanceLegacy, c.ID
		}
	}
	*st = next
	return nil
}

func labelledBy(labels map[string]string, installation string) bool {
	return installation != "" && labels[installationLabel] == installation
}

// recoverDatabase returns the record of one database with its origins. A data database without a record gets one only when everything that
// exists of it carries our label.
func recoverDatabase(ctx context.Context, c pgContainer, rec ContainerRecord, installation string, look inspector) (ContainerRecord, error) {
	dropped := rec.zero()
	if dropped && c.control {
		return rec, nil // the versions before the id keep this record
	}
	c = c.recordedOr(rec)
	r, err := inspectDatabase(ctx, c, rec, look)
	if err != nil {
		return rec, err
	}
	otherContainer := r.container != nil && !labelledBy(r.container.Labels, installation)
	otherVolume := r.volume != nil && !labelledBy(r.volume.Labels, installation)
	if dropped && (otherContainer || otherVolume || (r.container == nil && r.volume == nil)) {
		return rec, nil
	}
	out := ContainerRecord{Container: c.name, Volume: c.volume, ContainerFrom: provenanceCreated, VolumeFrom: provenanceCreated}
	if otherContainer {
		out.ContainerFrom, out.ContainerID = provenanceLegacy, r.container.ID
	}
	if otherVolume {
		out.VolumeFrom, out.VolumeCreatedAt = provenanceLegacy, r.volume.CreatedAt
	}
	return out, nil
}
