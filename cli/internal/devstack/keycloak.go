// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"archive/tar"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The built-in identity provider: one Keycloak container with a realm generated from the owner-only state.
const (
	defaultKeycloakPort      = 8081
	defaultKeycloakContainer = "robotelos-dev-keycloak"
	// defaultKeycloakImage is pinned by digest: the realm format and the start command are those of this release.
	defaultKeycloakImage = "quay.io/keycloak/keycloak:26.8.2@sha256:7e66a96e4739239070aeaf72e4c5decf0f7f682cfc725b9f7ea2b336eaba38b3"
	keycloakRealm        = "robotelos"
	keycloakDataDir      = "/opt/keycloak/data" // exists in the image; import/ below it does not, so the tar brings it
	keycloakRealmFile    = "robotelos-realm.json"
	keycloakUID          = 1000 // the keycloak user of the image
	devUserName          = "dev"
	devUserEmail         = "dev@robotelos.localhost"
	defaultKeycloakReady = 3 * time.Minute
)

//go:embed keycloak_realm.json
var realmTemplate []byte

// builtinKeycloak reports whether dev up runs its own Keycloak: a control plane without --issuer-url.
func (o Options) builtinKeycloak() bool { return o.controlPlane() && o.IssuerURL == "" }

func (o Options) keycloakIssuer() string {
	return fmt.Sprintf("http://127.0.0.1:%d/realms/%s", o.KeycloakPort, keycloakRealm)
}
func (o Options) keycloakEnvFile() string { return filepath.Join(o.StateDir, "keycloak.env") }

// DevUserPasswordFile is where dev up keeps the password of the dev user of the built-in Keycloak (owner-only).
func (o Options) devUserPasswordFile() string {
	return filepath.Join(o.StateDir, "credentials", "dev-user-password")
}

// realmDocument is the realm that the built-in Keycloak imports: the embedded template (no secret in it) with the web client's
// secret and its one redirect URI, and the one dev user, all from the state.
func realmDocument(o Options, st State) ([]byte, error) {
	var realm map[string]any
	if err := json.Unmarshal(realmTemplate, &realm); err != nil {
		return nil, fmt.Errorf("read the realm template: %w", err)
	}
	clients, _ := realm["clients"].([]any)
	found := false
	for _, c := range clients {
		client, _ := c.(map[string]any)
		if client["clientId"] == defaultOIDCClientID {
			client["secret"] = st.KeycloakClientSecret
			client["redirectUris"] = []string{"http://" + o.WebAddr + "/auth/callback"}
			client["webOrigins"] = []string{"http://" + o.WebAddr}
			found = true
		}
	}
	if !found {
		return nil, errors.New("the realm template has no client " + defaultOIDCClientID)
	}
	realm["users"] = []map[string]any{{
		"id": st.KeycloakUserID, "username": devUserName, "enabled": true, "email": devUserEmail, "emailVerified": true,
		"firstName": "Dev", "lastName": "User",
		"credentials": []map[string]any{{"type": "password", "value": st.DevUserPassword, "temporary": false}},
	}}
	out, err := json.MarshalIndent(realm, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode the realm: %w", err)
	}
	return out, nil
}

// realmTar is the archive that docker cp extracts into the data directory: the import directory and the realm file, owned by the
// keycloak user and readable by it only.
func realmTar(doc []byte) ([]byte, error) {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	mod := time.Unix(0, 0)
	if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "import/", Mode: 0o700, Uid: keycloakUID, Gid: 0, ModTime: mod}); err != nil {
		return nil, fmt.Errorf("build the realm archive: %w", err)
	}
	if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "import/" + keycloakRealmFile, Mode: 0o400, Uid: keycloakUID, Gid: 0, Size: int64(len(doc)), ModTime: mod}); err != nil {
		return nil, fmt.Errorf("build the realm archive: %w", err)
	}
	if _, err := w.Write(doc); err != nil {
		return nil, fmt.Errorf("build the realm archive: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("build the realm archive: %w", err)
	}
	return b.Bytes(), nil
}

// keycloakCreateArgs builds the command that creates the container. No secret is in it: the realm comes by docker cp, and no
// bootstrap administrator is set.
func keycloakCreateArgs(o Options) []string {
	return []string{
		"create", "--name", o.KeycloakContainerName,
		"--env-file", o.keycloakEnvFile(),
		"-p", fmt.Sprintf("127.0.0.1:%d:8080", o.KeycloakPort),
		o.KeycloakImage, "start-dev", "--import-realm",
	}
}

// startKeycloak records the container in the state before it creates it, refuses a container of that name that the state does not
// record, and never reuses one: a recorded container is removed and created again from the current inputs.
func startKeycloak(ctx context.Context, o Options, st *State, logger *slog.Logger) error {
	name := o.KeycloakContainerName
	if st.KeycloakContainer != name {
		if old := st.KeycloakContainer; old != "" {
			if _, err := removeIfExists(ctx, old); err != nil {
				return err
			}
		}
		status, err := containerStatus(ctx, name)
		if err != nil {
			return err
		}
		if status != "" {
			return fmt.Errorf("a container named %s exists that this stack did not create; remove or rename it, or give an identity provider with --issuer-url", name)
		}
		st.KeycloakContainer = name
	} else if _, err := removeIfExists(ctx, name); err != nil {
		return err
	}
	// The record and the port it publishes are saved before the container exists, also when only the port changed.
	st.KeycloakPort = o.KeycloakPort
	if err := saveState(o.StateDir, *st); err != nil {
		return err
	}
	if err := writeSecret(o.keycloakEnvFile(), []byte(fmt.Sprintf("KC_HOSTNAME=http://127.0.0.1:%d\n", o.KeycloakPort))); err != nil {
		return err
	}
	doc, err := realmDocument(o, *st)
	if err != nil {
		return err
	}
	archive, err := realmTar(doc)
	if err != nil {
		return err
	}
	if _, err := docker(ctx, keycloakCreateArgs(o)...); err != nil {
		return err
	}
	if _, err := dockerInput(ctx, archive, "cp", "-a", "-", name+":"+keycloakDataDir); err != nil {
		return err
	}
	if _, err := docker(ctx, "start", name); err != nil {
		return err
	}
	logger.Info("Keycloak container started", "container", name, "issuer", o.keycloakIssuer())
	return nil
}

// removeIfExists removes the container if there is one and reports whether it removed it.
func removeIfExists(ctx context.Context, name string) (bool, error) {
	status, err := containerStatus(ctx, name)
	if err != nil {
		return false, err
	}
	if status == "" {
		return false, nil
	}
	if _, err := docker(ctx, "rm", "-f", name); err != nil {
		return false, err
	}
	return true, nil
}

// waitKeycloak polls the discovery document until it answers, ctx ends or the bound passes.
func waitKeycloak(ctx context.Context, o Options) error {
	issuer := o.keycloakIssuer()
	deadline := time.Now().Add(o.KeycloakReadyTimeout)
	for {
		err := o.probeIssuer(ctx, issuer)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the Keycloak in container %s did not answer at %s within %s: %w; see docker logs %s",
				o.KeycloakContainerName, issuer, o.KeycloakReadyTimeout, err, o.KeycloakContainerName)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(keycloakPoll):
		}
	}
}

// keycloakPoll is the pause between two readiness probes; a test shortens it.
var keycloakPoll = time.Second

// errNoDockerForKeycloak is the refusal of the default path without Docker.
func errNoDockerForKeycloak(err error) error {
	return fmt.Errorf("the control plane needs an identity provider: the built-in Keycloak needs Docker, which is not available (%w); "+
		"give an identity provider with --issuer-url, or run without the control plane with --no-control-plane; nothing was started", err)
}

// dockerInput runs a Docker command with stdin; a test replaces it together with docker.
var dockerInput = runDockerInput

func runDockerInput(ctx context.Context, stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", fmt.Errorf("docker %s: %s", args[0], strings.TrimSpace(errOut.String()))
		}
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimSpace(out.String()), nil
}

// seedDevIdentity makes the dev user known to the control database before the first sign-in, so that it can be the platform
// administrator: robotelos-migrate dev-identity, as the owner of the control database. No argument is a secret.
func seedDevIdentity(ctx context.Context, sup *supervisor, migrate, controlOwner string, o Options, st State) error {
	args := []string{"dev-identity", "--issuer", o.keycloakIssuer(), "--subject", st.KeycloakUserID, "--user-id", st.DevUserID, "--email", devUserEmail}
	env := map[string]string{"ROBOTELOS_DATABASE_URL": controlOwner, "ROBOTELOS_ENVIRONMENT": "development"}
	return sup.runOnce(ctx, "dev-identity", migrate, args, env)
}
