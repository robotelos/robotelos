// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// testLabel is the label key that the stack puts on what it creates, written out here so that a change of it is seen.
const testLabel = "dev.robotelos.installation"

// fakeDocker replaces the one docker function for every call of the package, data side included. Each call is recorded. A call that
// names a real robotelos-dev-* container or volume fails the test: the tests use random names of their own. It behaves as Docker does
// where the ownership rules depend on it: ids, labels and mounts, a volume that exists survives "volume create" silently and unchanged,
// "run" makes a missing volume without a label, a taken container name is a conflict, a volume in use cannot be removed, and nothing stops
// a second container on a volume: the fake fails the test when two servers would run on one data directory.
type fakeDocker struct {
	t          *testing.T
	mu         sync.Mutex
	calls      [][]string
	containers map[string]*fakeContainer // by name
	volumes    map[string]*fakeVolume    // by name
	onRun      func(args []string)       // called for "docker run"
	before     func(args []string) error // called before every call; an error is the result, and nothing happened
	after      func(args []string) error // called after every call; an error is the result, but the call took effect
	inputs     [][]byte                  // the stdin of each docker call with input (docker cp -)
	filterOnly []string                  // ids that "ps --filter volume=" lists although they mount another volume
	made       int
}

type fakeContainer struct {
	id, status string
	label      string // the installation id it is labelled with; "" is no label
	image      string // as given to run or create
	volume     string // the volume at the PostgreSQL data directory
	also       string // a volume mounted at another path
	port       string // published "127.0.0.1:PORT"
}

type fakeVolume struct{ label, createdAt string }

func installFakeDocker(t *testing.T) *fakeDocker {
	t.Helper()
	f := &fakeDocker{t: t, containers: map[string]*fakeContainer{}, volumes: map[string]*fakeVolume{}}
	prev, prevInput := docker, dockerInput
	docker = f.run
	dockerInput = func(ctx context.Context, stdin []byte, args ...string) (string, error) {
		f.inputs = append(f.inputs, slices.Clone(stdin))
		return f.run(ctx, args...)
	}
	t.Cleanup(func() { docker, dockerInput = prev, prevInput })
	return f
}

// addContainer puts a container there that the code under test did not create, with its volume.
func (f *fakeDocker) addContainer(name, status, volume, label string) *fakeContainer {
	f.made++
	c := &fakeContainer{id: fmt.Sprintf("cid%04d", f.made), status: status, volume: volume, label: label, image: "postgres:16-alpine"}
	if strings.Contains(name, "keycloak") {
		c.image = "quay.io/keycloak/keycloak:26.0"
	}
	f.containers[name] = c
	if volume != "" && f.volumes[volume] == nil {
		f.addVolume(volume, label)
	}
	return c
}

// addVolume makes a volume, or replaces it by another one: each has its own creation time.
func (f *fakeDocker) addVolume(name, label string) {
	f.made++
	f.volumes[name] = &fakeVolume{label: label, createdAt: fakeEpoch.Add(time.Duration(f.made) * time.Minute).Format(time.RFC3339)}
}

var fakeEpoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// rename is what the person does with docker rename: the container keeps its id and its volume.
func (f *fakeDocker) rename(from, to string) {
	f.containers[to] = f.containers[from]
	delete(f.containers, from)
}

// startServer refuses what Docker allows and PostgreSQL does not survive: two running servers on one data directory.
func (f *fakeDocker) startServer(c *fakeContainer) {
	for name, other := range f.containers {
		if other != c && c.volume != "" && other.status == "running" && other.volume == c.volume {
			f.t.Errorf("two servers run on the volume %s: %s is the other one", c.volume, name)
		}
	}
	c.status = "running"
}

// find resolves a name or an id, as Docker does.
func (f *fakeDocker) find(ref string) (string, *fakeContainer) {
	for name, c := range f.containers {
		if name == ref || c.id == ref {
			return name, c
		}
	}
	return "", nil
}

func (f *fakeDocker) run(_ context.Context, args ...string) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, slices.Clone(args))
	f.mu.Unlock()
	for _, a := range args {
		if strings.HasPrefix(a, "robotelos-dev-") {
			f.t.Errorf("a test called docker with a real name: %v", args)
			return "", errors.New("refused by the test")
		}
		if strings.Contains(a, "Env") {
			f.t.Errorf("docker is asked for the environment, which holds a password: %v", args)
		}
	}
	if f.before != nil {
		if err := f.before(args); err != nil {
			return "", err
		}
	}
	out, err := f.answer(args)
	if err == nil && f.after != nil {
		if err := f.after(args); err != nil {
			return "", err
		}
	}
	return out, err
}

// flagValue returns the value after a flag, or "".
func flagValue(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func labelOf(args []string) string {
	v, _ := strings.CutPrefix(flagValue(args, "--label"), testLabel+"=")
	return v
}

func labelsJSON(label string) string {
	if label == "" {
		return "null"
	}
	raw, _ := json.Marshal(map[string]string{testLabel: label, "another": "label"})
	return string(raw)
}

func (f *fakeDocker) answer(args []string) (string, error) {
	last := args[len(args)-1]
	switch strings.Join(args[:min(2, len(args))], " ") {
	case "container inspect":
		name, c := f.find(last)
		if c == nil {
			return "", errors.New("docker container: Error response from daemon: No such container: " + last)
		}
		var mounts []string
		if c.volume != "" {
			mounts = append(mounts, fmt.Sprintf(`{"Type":"volume","Name":%q,"Destination":"/var/lib/postgresql/data"}`, c.volume))
		}
		if c.also != "" {
			mounts = append(mounts, fmt.Sprintf(`{"Type":"volume","Name":%q,"Destination":"/backup"}`, c.also))
		}
		return fmt.Sprintf(`{"id":%q,"name":%q,"image":%q,"status":%q,"labels":%s,"mounts":[%s]}`,
			c.id, "/"+name, c.image, c.status, labelsJSON(c.label), strings.Join(mounts, ",")), nil
	case "volume inspect":
		v := f.volumes[last]
		if v == nil {
			return "", errors.New("docker volume: Error response from daemon: get " + last + ": no such volume")
		}
		return fmt.Sprintf(`{"labels":%s,"created_at":%q}`, labelsJSON(v.label), v.createdAt), nil
	case "volume create":
		if f.volumes[last] == nil {
			f.addVolume(last, labelOf(args))
		}
		return last, nil
	case "volume rm":
		if f.volumes[last] == nil && !slices.Contains(args, "-f") {
			return "", errors.New("docker volume: no such volume: " + last)
		}
		for name, c := range f.containers {
			if c.volume == last || c.also == last {
				return "", fmt.Errorf("docker volume: %s is in use by %s", last, name)
			}
		}
		delete(f.volumes, last)
		return "", nil
	}
	switch args[0] {
	case "version":
		return "99.0", nil
	case "ps":
		volume, ok := strings.CutPrefix(flagValue(args, "--filter"), "volume=")
		if !ok || !slices.Contains(args, "--no-trunc") {
			f.t.Errorf("ps must filter by volume and give whole ids: %v", args)
		}
		ids := slices.Clone(f.filterOnly)
		for _, c := range f.containers {
			if (c.volume == volume || c.also == volume) && (c.status == "running" || slices.Contains(args, "-a")) {
				ids = append(ids, c.id)
			}
		}
		return strings.Join(ids, "\n"), nil
	case "run", "create":
		if args[0] == "run" && f.onRun != nil {
			f.onRun(args)
		}
		name := flagValue(args, "--name")
		if f.containers[name] != nil {
			return "", fmt.Errorf("docker %s: Conflict. The container name %q is already in use", args[0], name)
		}
		volume, _, _ := strings.Cut(flagValue(args, "-v"), ":")
		if volume != "" && f.volumes[volume] == nil {
			f.addVolume(volume, "")
		}
		c := f.addContainer(name, "created", volume, labelOf(args))
		if c.image = last; args[0] == "create" {
			c.image = args[slices.Index(args, "start-dev")-1]
		} else {
			f.startServer(c)
		}
		p := flagValue(args, "-p")
		c.port = p[:strings.LastIndex(p, ":")]
		return c.id, nil
	case "port":
		if _, c := f.find(args[1]); c != nil {
			return c.port, nil
		}
		return "", errors.New("docker port: Error response from daemon: No such container: " + args[1])
	case "cp":
		ref, _, _ := strings.Cut(last, ":")
		if _, c := f.find(ref); c == nil {
			return "", errors.New("docker cp: Error response from daemon: No such container: " + ref)
		}
		return "", nil
	case "start":
		_, c := f.find(last)
		if c == nil {
			return "", errors.New("docker start: Error response from daemon: No such container: " + last)
		}
		f.startServer(c)
		return last, nil
	case "rm":
		if name, c := f.find(last); c != nil {
			delete(f.containers, name)
		}
		return last, nil
	}
	f.t.Errorf("the fake knows no docker %v", args)
	return "", errors.New("unknown to the fake")
}

// touched reports whether any docker call named name.
func (f *fakeDocker) touched(name string) bool {
	for _, c := range f.calls {
		if slices.Contains(c, name) {
			return true
		}
	}
	return false
}

func (f *fakeDocker) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// writes are the calls that change something: all but version, inspect, ps and port.
func (f *fakeDocker) writes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if c[0] != "version" && c[0] != "port" && c[0] != "ps" && !slices.Contains(c[:min(2, len(c))], "inspect") {
			out = append(out, strings.Join(c, " "))
		}
	}
	return out
}
