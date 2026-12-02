// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package projector projects the control plane's runtime pool intent into AgentRuntimePool
// custom resources. It is the single writer of AgentRuntimePool.spec in a fleet: it creates a
// resource for each pool in the fleet's snapshot, reverts any out-of-band edit of the spec,
// and deletes only the resources it created, and only when the snapshot no longer carries the
// pool or marks it DELETING. The operator writes the status; the projector only reads it,
// and never reports a generation the operator has not observed. The Kubernetes API being down
// changes nothing in the control plane: the intent is read again on the next call.
package projector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/operator/api/v1alpha1"
)

var (
	// ErrInvalidPool means a pool intent cannot be expressed as a valid resource.
	ErrInvalidPool = errors.New("invalid runtime pool intent")
	// ErrNotManaged means a resource of that name exists but was not created by the projector.
	ErrNotManaged = errors.New("a pool of that name exists and is not managed by the fleet agent")
)

var _ fleet.Infra = (*Projector)(nil)

// Projector implements fleet.Infra on Kubernetes.
type Projector struct {
	c         client.Client
	namespace string
}

// New returns a projector that works in one namespace.
func New(c client.Client, namespace string) (*Projector, error) {
	if c == nil || namespace == "" {
		return nil, errors.New("a client and a namespace are required")
	}
	return &Projector{c: c, namespace: namespace}, nil
}

type profile struct {
	Image     string                      `json:"image"`
	Resources corev1.ResourceRequirements `json:"resources"`
}

type placement struct {
	NodeSelector map[string]string   `json:"nodeSelector"`
	Tolerations  []corev1.Toleration `json:"tolerations"`
}

// SpecFromPool maps a pool intent to the infrastructure spec. The result is always valid or an
// error wrapping ErrInvalidPool.
func SpecFromPool(p fleet.Pool) (v1alpha1.AgentRuntimePoolSpec, error) {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: pool %q: %s", ErrInvalidPool, p.Name, fmt.Sprintf(format, args...))
	}
	var prof profile
	if err := json.Unmarshal(p.Profile, &prof); err != nil {
		return v1alpha1.AgentRuntimePoolSpec{}, bad("the profile is not a JSON object: %v", err)
	}
	var place placement
	if len(p.Placement) > 0 {
		if err := json.Unmarshal(p.Placement, &place); err != nil {
			return v1alpha1.AgentRuntimePoolSpec{}, bad("the placement is not a JSON object: %v", err)
		}
	}
	switch {
	case prof.Image == "":
		return v1alpha1.AgentRuntimePoolSpec{}, bad("the profile has no image")
	case p.ReplicasMin < 0 || p.ReplicasMax < 1 || p.ReplicasMax < p.ReplicasMin:
		return v1alpha1.AgentRuntimePoolSpec{}, bad("replicas %d..%d are not a valid range", p.ReplicasMin, p.ReplicasMax)
	case p.ID == "":
		return v1alpha1.AgentRuntimePoolSpec{}, bad("the intent has no id")
	case p.ReplicasMax > 1<<20:
		return v1alpha1.AgentRuntimePoolSpec{}, bad("max replicas is out of range")
	}
	return v1alpha1.AgentRuntimePoolSpec{
		Image: prof.Image, MinReplicas: int32(p.ReplicasMin), MaxReplicas: int32(p.ReplicasMax),
		Resources: prof.Resources, NodeSelector: place.NodeSelector, Tolerations: place.Tolerations,
		SourceUID: p.ID, SourceGeneration: p.Generation, SourceDigest: p.Digest,
	}, nil
}

// PoolFromSpec is the inverse of SpecFromPool, for tests and diagnostics.
func PoolFromSpec(name string, s v1alpha1.AgentRuntimePoolSpec) fleet.Pool {
	prof, _ := json.Marshal(profile{Image: s.Image, Resources: s.Resources})
	place, _ := json.Marshal(placement{NodeSelector: s.NodeSelector, Tolerations: s.Tolerations})
	return fleet.Pool{
		ID: s.SourceUID, Name: name, Generation: s.SourceGeneration, Digest: s.SourceDigest, State: "ACTIVE",
		ReplicasMin: int(s.MinReplicas), ReplicasMax: int(s.MaxReplicas), Profile: prof, Placement: place,
	}
}

func (p *Projector) managed(ctx context.Context) (map[string]*v1alpha1.AgentRuntimePool, error) {
	var list v1alpha1.AgentRuntimePoolList
	if err := p.c.List(ctx, &list, client.InNamespace(p.namespace), client.MatchingLabels{v1alpha1.ManagedByLabel: v1alpha1.ManagedByFleetAgent}); err != nil {
		return nil, fmt.Errorf("list managed pools: %w", err)
	}
	out := make(map[string]*v1alpha1.AgentRuntimePool, len(list.Items))
	for i := range list.Items {
		out[list.Items[i].Name] = &list.Items[i]
	}
	return out, nil
}

// Ensure makes the cluster match the pools. One bad pool does not stop the others; the errors
// are joined. Nothing is written when nothing differs.
func (p *Projector) Ensure(ctx context.Context, pools []fleet.Pool) error {
	managed, err := p.managed(ctx)
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	var errs []error
	for _, pool := range pools {
		if pool.State == "DELETING" {
			continue
		}
		wanted[pool.Name] = true
		if msgs := validation.IsDNS1123Label(pool.Name); len(msgs) > 0 {
			errs = append(errs, fmt.Errorf("%w: pool name %q: %s", ErrInvalidPool, pool.Name, msgs[0]))
			continue
		}
		spec, err := SpecFromPool(pool)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := p.ensureOne(ctx, pool.Name, spec, managed[pool.Name]); err != nil {
			errs = append(errs, err)
		}
	}
	for name, cr := range managed {
		if wanted[name] {
			continue
		}
		if err := p.c.Delete(ctx, cr); err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("delete pool %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

func (p *Projector) ensureOne(ctx context.Context, name string, spec v1alpha1.AgentRuntimePoolSpec, existing *v1alpha1.AgentRuntimePool) error {
	if existing == nil {
		cr := &v1alpha1.AgentRuntimePool{}
		cr.Namespace, cr.Name = p.namespace, name
		cr.Labels = map[string]string{v1alpha1.ManagedByLabel: v1alpha1.ManagedByFleetAgent}
		cr.Spec = spec
		err := p.c.Create(ctx, cr)
		if apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("%w: %q", ErrNotManaged, name)
		}
		if err != nil {
			return fmt.Errorf("create pool %q: %w", name, err)
		}
		return nil
	}
	if apiequality.Semantic.DeepEqual(existing.Spec, spec) {
		return nil
	}
	existing.Spec = spec
	if err := p.c.Update(ctx, existing); err != nil {
		return fmt.Errorf("update pool %q: %w", name, err)
	}
	return nil
}

// Observe reports what the operator observed about each pool this projector owns. The
// reported generation is the one the operator's status says it acted on, never more than was
// desired, so a pool the operator has not yet looked at counts as generation 0.
func (p *Projector) Observe(ctx context.Context) ([]fleet.PoolStatus, error) {
	managed, err := p.managed(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(managed))
	for n := range managed {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]fleet.PoolStatus, 0, len(names))
	for _, n := range names {
		cr := managed[n]
		if cr.Spec.SourceUID == "" {
			continue
		}
		observed := min(cr.Status.ObservedSourceGeneration, cr.Spec.SourceGeneration)
		conds, _ := json.Marshal(cr.Status.Conditions)
		if cr.Status.Conditions == nil {
			conds = []byte("[]")
		}
		out = append(out, fleet.PoolStatus{
			PoolID: cr.Spec.SourceUID, ObservedGeneration: observed, SourceDigest: cr.Status.ObservedSourceDigest,
			ReadyReplicas: int(cr.Status.ReadyReplicas), Conditions: conds,
		})
	}
	return out, nil
}
