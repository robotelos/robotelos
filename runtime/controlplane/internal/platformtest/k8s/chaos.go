//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// HostName is how a pod in a kind cluster reaches a service on the machine that runs the tests.
const HostName = "host.docker.internal"

// FleetAgentImage is the agent image that scripts/k8s-e2e.sh loads into the clusters.
const FleetAgentImage = "robotelos-fleet-agent:e2e"

// AgentLabel selects the fleet agent pod.
const AgentLabel = "robotelos-fleet-agent"

// Apply creates or updates the objects of a manifest (JSON or YAML, any number of documents).
func (c *Cluster) Apply(manifest string) {
	c.T.Helper()
	if _, err := c.run([]byte(manifest), "--context", c.Context, "apply", "-f", "-"); err != nil {
		c.T.Fatalf("apply: %v", err)
	}
}

// Delete removes objects named by kind and name, if they exist.
func (c *Cluster) Delete(kind, name string) {
	c.T.Helper()
	_, _ = c.Kubectl("-n", Namespace, "delete", kind, name, "--ignore-not-found", "--wait=true", "--timeout=60s")
}

// manifest is the JSON of one object, or of a List of several.
func manifest(objects ...map[string]any) string {
	var doc any = objects[0]
	if len(objects) > 1 {
		doc = map[string]any{"apiVersion": "v1", "kind": "List", "items": objects}
	}
	b, _ := json.Marshal(doc)
	return string(b)
}

// AgentSettings is how a fleet agent running in the cluster reaches the control plane.
type AgentSettings struct {
	Address string // gRPC, host:port
	URL     string // fallback endpoints
	Files   map[string]string
	// Env is added to the agent's environment.
	Env map[string]string
}

// DeployAgent creates the secret with the agent's credential, certificates and database URL, and
// the agent's Deployment, and returns when it has been applied (not when it is ready).
// Files holds file name to content for: credential, ca.pem, tls.crt, tls.key, data-database-url.
func (c *Cluster) DeployAgent(a AgentSettings) {
	c.T.Helper()
	env := map[string]string{
		"ROBOTELOS_FLEET_ADDR": a.Address, "ROBOTELOS_FLEET_URL": a.URL, "ROBOTELOS_FLEET_CA_FILE": "/etc/fleet/ca.pem",
		"ROBOTELOS_FLEET_CERT_FILE": "/etc/fleet/tls.crt", "ROBOTELOS_FLEET_KEY_FILE": "/etc/fleet/tls.key",
		"ROBOTELOS_FLEET_CREDENTIAL_FILE": "/etc/fleet/credential", "ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE": "/etc/fleet/data-database-url",
		"ROBOTELOS_FLEET_CACHE_DIR": "/var/cache/fleet", "ROBOTELOS_FLEET_NAMESPACE": Namespace,
	}
	for k, v := range a.Env {
		env[k] = v
	}
	var envList []map[string]any
	for k, v := range env {
		if v != "" {
			envList = append(envList, map[string]any{"name": k, "value": v})
		}
	}
	secret := map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "fleet-agent", "namespace": Namespace}, "stringData": a.Files}
	labels := map[string]any{"app": AgentLabel}
	deployment := map[string]any{
		"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"name": AgentLabel, "namespace": Namespace},
		"spec": map[string]any{
			"replicas": 1, "selector": map[string]any{"matchLabels": labels},
			"template": map[string]any{
				"metadata": map[string]any{"labels": labels},
				"spec": map[string]any{
					"serviceAccountName": "robotelos-fleet-agent",
					"containers": []any{map[string]any{
						"name": "agent", "image": FleetAgentImage, "imagePullPolicy": "Never", "env": envList,
						"volumeMounts": []any{
							map[string]any{"name": "credentials", "mountPath": "/etc/fleet", "readOnly": true},
							map[string]any{"name": "cache", "mountPath": "/var/cache/fleet"},
						},
					}},
					"volumes": []any{
						map[string]any{"name": "credentials", "secret": map[string]any{"secretName": "fleet-agent"}},
						map[string]any{"name": "cache", "emptyDir": map[string]any{}},
					},
				},
			},
		},
	}
	c.Apply(manifest(secret, deployment))
	c.T.Cleanup(func() {
		c.Delete("deployment", AgentLabel)
		c.Delete("secret", "fleet-agent")
	})
}

// AgentLog returns what the agent pod has logged, for a failure message.
func (c *Cluster) AgentLog() string {
	out, _ := c.Kubectl("-n", Namespace, "logs", "deployment/"+AgentLabel, "--tail=40")
	return out
}

func chaos(kind, name string, spec map[string]any) map[string]any {
	return map[string]any{"apiVersion": "chaos-mesh.org/v1alpha1", "kind": kind, "metadata": map[string]any{"name": name, "namespace": Namespace}, "spec": spec}
}

func selector(app string) map[string]any {
	return map[string]any{"namespaces": []string{Namespace}, "labelSelectors": map[string]string{"app": app}}
}

// RequireChaosMesh skips the test when Chaos Mesh is not installed in the cluster.
func (c *Cluster) RequireChaosMesh() {
	c.T.Helper()
	if _, err := c.Kubectl("get", "crd", "networkchaos.chaos-mesh.org"); err != nil {
		c.T.Skip("Chaos Mesh is not installed in " + c.Context + "; run scripts/k8s-e2e.sh chaos")
	}
}

// Experiment is a running Chaos Mesh experiment; Stop ends it and waits until it is gone.
type Experiment struct {
	c    *Cluster
	kind string
	name string
}

func (c *Cluster) start(kind, name string, spec map[string]any) *Experiment {
	c.T.Helper()
	c.Apply(manifest(chaos(kind, name, spec)))
	e := &Experiment{c: c, kind: strings.ToLower(kind), name: name}
	c.T.Cleanup(e.Stop)
	return e
}

// WaitInjected waits until Chaos Mesh reports the fault as injected into every target, so that a
// test measures the fault and not the time before it took effect.
func (e *Experiment) WaitInjected() {
	e.c.T.Helper()
	e.c.Eventually(2*time.Minute, e.kind+" "+e.name+" to be injected", func() bool {
		out, err := e.c.Kubectl("-n", Namespace, "get", e.kind+".chaos-mesh.org", e.name, "-o", `jsonpath={.status.conditions[?(@.type=="AllInjected")].status}`)
		return err == nil && strings.TrimSpace(out) == "True"
	})
}

// Stop ends the experiment: the fault is lifted and the network or the pod is as before.
func (e *Experiment) Stop() { e.c.Delete(e.kind+".chaos-mesh.org", e.name) }

// Partition cuts the traffic from the pods with the label app=<app> to the given hosts (the
// control plane side), for at most the duration. Connections that exist stall, new ones fail.
func (c *Cluster) Partition(name, app string, hosts []string, d time.Duration) *Experiment {
	c.T.Helper()
	return c.start("NetworkChaos", name, map[string]any{
		"action": "partition", "mode": "all", "selector": selector(app), "direction": "to",
		"externalTargets": hosts, "duration": d.String(),
	})
}

// Degrade makes the traffic from the pods to the hosts slow and lossy: a latency with jitter,
// and (when lossPercent is above zero) a percentage of lost packets, for at most the duration.
func (c *Cluster) Degrade(name, app string, hosts []string, latency, jitter time.Duration, lossPercent int, d time.Duration) []*Experiment {
	c.T.Helper()
	sel := selector(app)
	out := []*Experiment{c.start("NetworkChaos", name+"-delay", map[string]any{
		"action": "delay", "mode": "all", "selector": sel, "direction": "to", "externalTargets": hosts, "duration": d.String(),
		"delay": map[string]any{"latency": latency.String(), "jitter": jitter.String(), "correlation": "25"},
	})}
	if lossPercent > 0 {
		out = append(out, c.start("NetworkChaos", name+"-loss", map[string]any{
			"action": "loss", "mode": "all", "selector": sel, "direction": "to", "externalTargets": hosts, "duration": d.String(),
			"loss": map[string]any{"loss": fmt.Sprint(lossPercent), "correlation": "25"},
		}))
	}
	return out
}

// KillPod kills one pod with the label app=<app>; its Deployment starts another.
func (c *Cluster) KillPod(name, app string) *Experiment {
	c.T.Helper()
	return c.start("PodChaos", name, map[string]any{"action": "pod-kill", "mode": "one", "selector": selector(app), "gracePeriod": 0})
}
