// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The ownership rule of the stack: dev up and dev down touch a Docker container or volume only when the state records it and Docker
// confirms that it is the recorded one. What the stack creates carries the installation id of the state as a label. A resource without
// that label is accepted only when the person adopted it (--adopt-database) or when a version before the label recorded it. Everything
// else is refused, and so is an answer of Docker that is not clear. No server is started on a volume that another container mounts: two
// PostgreSQL servers on one data directory destroy it, and Docker does not prevent them.

// installationLabel is the label on every container and volume that the stack creates; its value is State.InstallationID.
const installationLabel = "dev.robotelos.installation"

// pgDataDir is where the PostgreSQL image keeps its data; the volume of a database container must be mounted there.
const pgDataDir = "/var/lib/postgresql/data"

// provenance says how a recorded container or volume came to the stack. The zero value is a resource that is not recorded.
type provenance string

const (
	provenanceCreated provenance = "created" // made by this installation: it carries the label
	provenanceAdopted provenance = "adopted" // taken over with --adopt-database: its volume is never deleted
	provenanceLegacy  provenance = "legacy"  // recorded by a version that set no label: treated as adopted
)

func (p provenance) valid() bool {
	return p == provenanceCreated || p == provenanceAdopted || p == provenanceLegacy
}

// containerInfo is what one inspect says about a container. The environment is never asked for: it holds a password.
type containerInfo struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`  // with a leading slash
	Image  string            `json:"image"` // as it was given when the container was made
	Status string            `json:"status"`
	Labels map[string]string `json:"labels"`
	Mounts []struct {
		Type        string `json:"Type"`
		Name        string `json:"Name"`
		Destination string `json:"Destination"`
	} `json:"mounts"`
}

const containerFormat = `{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Config.Image}},"status":{{json .State.Status}},"labels":{{json .Config.Labels}},"mounts":{{json .Mounts}}}`

// holdsVolume reports whether the volume is mounted at the PostgreSQL data directory.
func (c containerInfo) holdsVolume(volume string) bool {
	for _, m := range c.Mounts {
		if m.Destination == pgDataDir {
			return m.Type == "volume" && m.Name == volume
		}
	}
	return false
}

// mountsVolume reports whether the volume is mounted anywhere in the container.
func (c containerInfo) mountsVolume(volume string) bool {
	for _, m := range c.Mounts {
		if m.Type == "volume" && m.Name == volume {
			return true
		}
	}
	return false
}

type volumeInfo struct {
	Labels    map[string]string `json:"labels"`
	CreatedAt string            `json:"created_at"` // readable as a time, unless the volume has an installation label
}

const volumeFormat = `{"labels":{{json .Labels}},"created_at":{{json .CreatedAt}}}`

// inspector reads Docker and changes nothing; a test of the checks replaces it.
type inspector struct {
	container func(ctx context.Context, name string) (*containerInfo, error) // nil when there is none
	volume    func(ctx context.Context, name string) (*volumeInfo, error)    // nil when there is none
	holders   func(ctx context.Context, volume string) ([]string, error)     // the ids of the containers, running or not, that may mount it
	port      func(ctx context.Context, id string) (int, error)
}

func dockerInspector() inspector {
	return inspector{container: inspectContainer, volume: inspectVolume, holders: volumeHolders, port: publishedPort}
}

// absent reports whether Docker said that the resource does not exist. Only its own words for that count: "no such host" or "no such
// file or directory" say that Docker was not reached, and then nothing is known.
func absent(err error, phrases ...string) bool {
	text := strings.ToLower(err.Error())
	for _, p := range phrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

func inspectContainer(ctx context.Context, name string) (*containerInfo, error) {
	out, err := docker(ctx, "container", "inspect", "--format", containerFormat, name)
	if err != nil {
		if absent(err, "no such container", "no such object") {
			return nil, nil
		}
		return nil, fmt.Errorf("inspect the container %s: %w", name, err)
	}
	var c containerInfo
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		return nil, fmt.Errorf("read what docker says about the container %s: %w", name, err)
	}
	if c.ID == "" {
		return nil, fmt.Errorf("docker gives no id for the container %s", name)
	}
	return &c, nil
}

func inspectVolume(ctx context.Context, name string) (*volumeInfo, error) {
	out, err := docker(ctx, "volume", "inspect", "--format", volumeFormat, name)
	if err != nil {
		if absent(err, "no such volume") {
			return nil, nil
		}
		return nil, fmt.Errorf("inspect the volume %s: %w", name, err)
	}
	var v volumeInfo
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, fmt.Errorf("read what docker says about the volume %s: %w", name, err)
	}
	if _, labelled := v.Labels[installationLabel]; !labelled {
		if _, err := time.Parse(time.RFC3339, v.CreatedAt); err != nil {
			return nil, fmt.Errorf("docker gives no creation time for the volume %s, which has no label either: %w", name, err)
		}
	}
	return &v, nil
}

// volumeHolders lists the containers that Docker's volume filter matches. The filter also matches a mount path, so the caller looks at the
// mounts of each.
func volumeHolders(ctx context.Context, volume string) ([]string, error) {
	out, err := docker(ctx, "ps", "-a", "--no-trunc", "--filter", "volume="+volume, "--format", "{{.ID}}")
	if err != nil {
		return nil, fmt.Errorf("list the containers that mount the volume %s: %w", volume, err)
	}
	return strings.Fields(out), nil
}

// imageRepository is the image reference without its tag and digest, and without the parts that Docker Hub's official images leave out.
func imageRepository(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "library/")
}

// waysOut are the texts of a refusal that depend on the part of the stack.
type waysOut struct {
	unlabelled string // what to do about a resource without a label
	foreign    string // the manual commands that remove another installation's resource, with the warning
	confirm    string // how to say that an unlabelled volume is the right one, without a deletion
}

func databaseWaysOut(container, volume, instead string, adoptable bool) waysOut {
	remove := fmt.Sprintf("docker rm -f %s deletes the container and docker volume rm %s deletes its data for good", container, volume)
	w := waysOut{foreign: remove, unlabelled: "free the names yourself (" + remove + "; docker rename does not free the volume, the renamed container still uses it), or " + instead}
	w.confirm = "set volume_created_at of control_container in state.json, in the state directory, to the time that Docker gives"
	if adoptable {
		w.confirm = "take it over once with robotelos dev up --adopt-database"
		w.unlabelled = "if it is your own database of an earlier robotelos dev, take it over once with robotelos dev up --adopt-database; otherwise " + w.unlabelled
	}
	return w
}

func keycloakWaysOut(container string) waysOut {
	remove := fmt.Sprintf("docker rm -f %s deletes it", container)
	return waysOut{foreign: remove, unlabelled: "remove it (" + remove + ") or rename it, or give an identity provider with --issuer-url"}
}

// claim is what the state says about one resource that exists, next to what Docker says about it.
type claim struct {
	kind, name string // "container" or "volume"
	from       provenance
	pinned     string // the recorded container id, if any
	id         string // the id that Docker gives now; "" for a volume
	labels     map[string]string
	ways       waysOut

	image, wantImage      string // of a container: what it runs, and what dev up would run
	recordedAt, createdAt string // of a volume: the recorded creation time, and the one that Docker gives now
	held                  bool   // of a volume: a container that is ours has it as its data directory
}

// check returns nil when the resource is the one that this installation created or adopted.
func (c claim) check(installation string) error {
	label, labelled := c.labels[installationLabel]
	switch {
	case labelled && (installation == "" || label != installation):
		return c.foreign(label, installation)
	case c.from == "" && labelled:
		return fmt.Errorf("the %s %s carries the id of this installation (%s), but the state does not record it: this installation did not create it, or its record is lost; %s",
			c.kind, c.name, label, c.ways.unlabelled)
	case c.from == "":
		return fmt.Errorf("a %s named %s exists that the state of this installation does not record: this installation did not create it, or its record is lost; %s",
			c.kind, c.name, c.ways.unlabelled)
	case c.from == provenanceCreated && !labelled, c.pinned != "" && c.pinned != c.id:
		return fmt.Errorf("the %s %s is not the one that the state records: this installation did not create it, it took the place of the recorded one; %s",
			c.kind, c.name, c.ways.unlabelled)
	case c.kind == "container" && c.from == provenanceLegacy && !labelled && imageRepository(c.image) != imageRepository(c.wantImage):
		return fmt.Errorf("the container %s runs the image %s, not %s, so it is not the one that an earlier version of robotelos dev made: this installation did not create it; %s",
			c.name, c.image, imageRepository(c.wantImage), c.ways.unlabelled)
	case c.kind == "volume" && !labelled && !c.held && !sameTime(c.recordedAt, c.createdAt):
		return fmt.Errorf("the volume %s may be another one than the state records: Docker says that it was created at %s, the state says %q, and no container of this installation holds it; "+
			"look at it first (docker volume inspect %s); if it is your own, %s; its data stays as it is", c.name, c.createdAt, c.recordedAt, c.name, c.ways.confirm)
	}
	return nil
}

func sameTime(a, b string) bool {
	x, errA := time.Parse(time.RFC3339, a)
	y, errB := time.Parse(time.RFC3339, b)
	return errA == nil && errB == nil && x.Equal(y)
}

func (c claim) foreign(label, installation string) error {
	if installation == "" {
		installation = "no id yet"
	}
	return fmt.Errorf("the %s %s belongs to another installation of robotelos dev, this one did not create it (label of the %s: %s, this installation: %s); "+
		"use it from that installation, or free the name yourself: %s", c.kind, c.name, c.kind, label, installation, c.ways.foreign)
}

// pgResources is one PostgreSQL container with its volume: what the state records and what Docker has.
type pgResources struct {
	want      pgContainer
	rec       ContainerRecord // the zero value: not recorded
	container *containerInfo  // nil: absent
	volume    *volumeInfo     // nil: absent
	publishes int             // the host port of our running container; 0 when unknown
}

func inspectDatabase(ctx context.Context, c pgContainer, rec ContainerRecord, look inspector) (*pgResources, error) {
	container, err := look.container(ctx, c.name)
	if err != nil {
		return nil, err
	}
	volume, err := look.volume(ctx, c.volume)
	if err != nil {
		return nil, err
	}
	return &pgResources{want: c, rec: rec, container: container, volume: volume}, nil
}

func (r *pgResources) ways() waysOut {
	if r.want.control {
		return databaseWaysOut(r.want.name, r.want.volume, "give the control plane another PostgreSQL with "+controlURLSource, false)
	}
	return databaseWaysOut(r.want.name, r.want.volume, "use another PostgreSQL with "+dataURLSource, true)
}

func (r *pgResources) containerClaim() claim {
	return claim{
		kind: "container", name: r.want.name, from: r.rec.ContainerFrom, pinned: r.rec.ContainerID,
		id: r.container.ID, labels: r.container.Labels, ways: r.ways(), image: r.container.Image, wantImage: r.want.image,
	}
}

func (r *pgResources) volumeClaim(installation string) claim {
	return claim{
		kind: "volume", name: r.want.volume, from: r.rec.VolumeFrom, labels: r.volume.Labels, ways: r.ways(),
		recordedAt: r.rec.VolumeCreatedAt, createdAt: r.volume.CreatedAt,
		held: r.container != nil && r.checkContainer(installation) == nil,
	}
}

// checkContainer returns nil when the container is ours and has the volume as its data directory.
func (r *pgResources) checkContainer(installation string) error {
	if err := r.containerClaim().check(installation); err != nil {
		return err
	}
	return r.checkMount()
}

// checkHolders refuses the volume when any other container mounts it, at any path, running or not.
func (r *pgResources) checkHolders(ctx context.Context, look inspector) error {
	ids, err := look.holders(ctx, r.want.volume)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if r.container != nil && id == r.container.ID {
			continue
		}
		c, err := look.container(ctx, id)
		if err != nil {
			return err
		}
		if c == nil || !c.mountsVolume(r.want.volume) {
			continue
		}
		name := strings.TrimPrefix(c.Name, "/")
		back := ""
		if r.container == nil {
			back = fmt.Sprintf("if %s is the database of this stack under another name, give the name back with docker rename %s %s; otherwise ", name, name, r.want.name)
		}
		return fmt.Errorf("the volume %s is also mounted by the container %s: two PostgreSQL servers on one data directory destroy it, so none is started; "+
			"%sremove that container with docker rm -f %s, which keeps the volume and its data", r.want.volume, name, back, name)
	}
	return nil
}

// problems says why the container or the volume is not ours; none means that both are ours or absent.
func (r *pgResources) problems(installation string) []error {
	var out []error
	if r.container != nil {
		if err := r.checkContainer(installation); err != nil {
			out = append(out, err)
		}
	}
	if r.volume != nil {
		if err := r.volumeClaim(installation).check(installation); err != nil {
			out = append(out, err)
		}
	}
	return out
}

func (r *pgResources) checkMount() error {
	if r.container.holdsVolume(r.want.volume) {
		return nil
	}
	return fmt.Errorf("the container %s does not have the volume %s at %s, so it is not the database of this stack; %s",
		r.want.name, r.want.volume, pgDataDir, r.ways().unlabelled)
}

// adopt records what is there as adopted, unless it is recorded and ours already. It refuses when nothing is there, a resource of another
// installation and a container on another volume. The caller saves the record before it touches Docker.
func (r *pgResources) adopt(installation string) []error {
	if r.container == nil && r.volume == nil {
		return []error{fmt.Errorf("--adopt-database: there is nothing to adopt, neither a container %s nor a volume %s exists; run robotelos dev up without it",
			r.want.name, r.want.volume)}
	}
	var out []error
	refuseForeign := func(c claim) bool {
		label, labelled := c.labels[installationLabel]
		if labelled && label != installation {
			out = append(out, c.foreign(label, installation))
			return true
		}
		return false
	}
	rec := r.rec
	rec.Container, rec.Volume = r.want.name, r.want.volume
	if r.container == nil {
		rec.ContainerFrom, rec.ContainerID = provenanceCreated, ""
	} else if c := r.containerClaim(); !refuseForeign(c) {
		if err := r.checkMount(); err != nil {
			out = append(out, err)
		} else if c.check(installation) != nil {
			rec.ContainerFrom, rec.ContainerID = provenanceAdopted, r.container.ID
		}
	}
	if r.volume == nil {
		rec.VolumeFrom = provenanceCreated
	} else if c := r.volumeClaim(installation); !refuseForeign(c) && c.check(installation) != nil {
		rec.VolumeFrom = provenanceAdopted
	}
	if len(out) == 0 {
		r.rec = rec
	}
	return out
}

// next is the record to save before Docker is touched, once problems found none: what is absent will be created with the label, and a
// container or a volume without the label is pinned by its id or its creation time.
func (r *pgResources) next() ContainerRecord {
	rec := r.rec
	rec.Container, rec.Volume = r.want.name, r.want.volume
	switch {
	case r.container == nil:
		rec.ContainerFrom, rec.ContainerID = provenanceCreated, ""
	case rec.ContainerFrom != provenanceCreated:
		rec.ContainerID = r.container.ID
	}
	if r.volume == nil {
		rec.VolumeFrom, rec.VolumeCreatedAt = provenanceCreated, ""
	}
	return r.withVolumeTime(rec)
}

// withVolumeTime renews the creation time of a checked volume without a label.
func (r *pgResources) withVolumeTime(rec ContainerRecord) ContainerRecord {
	if r.volume != nil && rec.VolumeFrom != provenanceCreated {
		rec.VolumeCreatedAt = r.volume.CreatedAt
	}
	return rec
}

// keycloakResources is the container that up creates and, when the state records another name, the container of that record.
type keycloakResources struct {
	current, old *containerInfo // nil: absent
}

func keycloakClaim(o Options, name string, from provenance, pinned string, c *containerInfo) claim {
	return claim{
		kind: "container", name: name, from: from, pinned: pinned, id: c.ID, labels: c.Labels, ways: keycloakWaysOut(name),
		image: c.Image, wantImage: o.KeycloakImage,
	}
}

// stackResources is everything of Docker that dev up will touch with these options.
type stackResources struct {
	data, control *pgResources       // nil: external, not used, or not readable
	keycloak      *keycloakResources // nil: not used, or not readable
}

// usesDocker reports whether dev up touches Docker at all with these options.
func (o Options) usesDocker() bool {
	return o.DatabaseURL == "" || o.builtinKeycloak() || (o.controlPlane() && o.ControlDatabaseURL == "")
}

// inspectStack reads and judges every resource that dev up will touch, all of them, and changes nothing. The problems are the refusals of
// dev up and the failures of dev doctor.
func inspectStack(ctx context.Context, o Options, st State, look inspector) (stackResources, []error) {
	var out stackResources
	var problems []error
	database := func(c pgContainer, rec ContainerRecord, portFlag string) *pgResources {
		if !rec.zero() && (rec.Container != c.name || rec.Volume != c.volume) {
			way := "remove them with robotelos dev down --volumes first"
			if rec.VolumeFrom != provenanceCreated {
				way = "this installation did not create the volume and never deletes it: use these names again, or run robotelos dev down and take " +
					c.recordKey() + " out of state.json, which keeps the volume"
			}
			problems = append(problems, fmt.Errorf("the state records the database container %s (volume %s) of an earlier start; %s", rec.Container, rec.Volume, way))
			return nil
		}
		r, err := inspectDatabase(ctx, c, rec, look)
		if err != nil {
			problems = append(problems, err)
			return nil
		}
		var found []error
		if o.AdoptDatabase && !c.control {
			found = r.adopt(st.InstallationID)
		} else {
			found = r.problems(st.InstallationID)
		}
		if r.volume != nil {
			if err := r.checkHolders(ctx, look); err != nil {
				found = append(found, err)
			}
		}
		if len(found) == 0 && r.container != nil && r.container.Status == "running" {
			if r.publishes, err = look.port(ctx, r.container.ID); err != nil {
				found = append(found, fmt.Errorf("container %s: %w", c.name, err))
			} else if r.publishes != c.port {
				found = append(found, fmt.Errorf("container %s already publishes port %d, not %d; run robotelos dev down, or pass %s %d",
					c.name, r.publishes, c.port, portFlag, r.publishes))
			}
		}
		problems = append(problems, found...)
		return r
	}
	if o.DatabaseURL == "" {
		out.data = database(o.dataContainer(), st.DataContainer, "--postgres-port")
	}
	if o.controlPlane() && o.ControlDatabaseURL == "" {
		out.control = database(o.controlContainer(), st.ControlContainer, "--control-postgres-port")
	}
	if o.builtinKeycloak() {
		k, found := inspectKeycloak(ctx, o, o.KeycloakContainerName, st, look)
		out.keycloak = k
		problems = append(problems, found...)
	}
	return out, problems
}

func inspectKeycloak(ctx context.Context, o Options, name string, st State, look inspector) (*keycloakResources, []error) {
	var k keycloakResources
	var problems []error
	inspect := func(name string, from provenance, pinned string) *containerInfo {
		c, err := look.container(ctx, name)
		if err == nil && c != nil {
			err = keycloakClaim(o, name, from, pinned, c).check(st.InstallationID)
		}
		if err != nil {
			problems = append(problems, err)
			return nil
		}
		return c
	}
	if st.KeycloakContainer == name {
		k.current = inspect(name, st.KeycloakFrom, st.KeycloakContainerID)
		return &k, problems
	}
	if st.KeycloakContainer != "" {
		k.old = inspect(st.KeycloakContainer, st.KeycloakFrom, st.KeycloakContainerID)
	}
	k.current = inspect(name, "", "")
	return &k, problems
}

// refusal joins the problems into one error, or returns nil. outcome says what did not happen.
func refusal(problems []error, outcome string) error {
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%w\n%s", errors.Join(problems...), outcome)
}
