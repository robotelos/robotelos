// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package controller reconciles AgentRuntimePool resources into the Kubernetes objects of one
// shared runtime pool: a Deployment, a Service and, for an elastic pool, a
// HorizontalPodAutoscaler. It is level-based: it reads the pool and what exists, and changes
// only what differs, so a duplicate event, a delayed watch or a restart changes nothing. It
// writes the pool's status and never its spec. It knows nothing of agents, releases or
// accounts, so changing an agent release never changes Kubernetes, and there is never a
// workload per agent. It owns only objects it controls: it refuses to adopt one that exists
// without it, and removes children only when the pool is deleted explicitly.
package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/robotelos/robotelos/operator/api/v1alpha1"
)

const (
	// RuntimePort is the gRPC port of a runtime worker; ProbePort serves /healthz and /readyz.
	RuntimePort = 9090
	ProbePort   = 8081
	cpuTarget   = 70
)

// ErrNotOwned means an object of the wanted name exists and this pool does not control it.
var ErrNotOwned = errors.New("an object of that name exists and is not controlled by this pool")

// Reconciler reconciles AgentRuntimePool.
type Reconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// SetupWithManager registers the controller. It watches the pool and the objects it owns, and
// nothing else.
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	if err := ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.AgentRuntimePool{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&autoscalingv2.HorizontalPodAutoscaler{}).
		Complete(r); err != nil {
		return fmt.Errorf("register pool controller: %w", err)
	}
	return nil
}

// Reconcile brings one pool's infrastructure to its spec.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var pool v1alpha1.AgentRuntimePool
	if err := r.Get(ctx, req.NamespacedName, &pool); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("get runtime pool: %w", err)
	}
	if !pool.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, r.finalize(ctx, &pool)
	}
	if controllerutil.AddFinalizer(&pool, v1alpha1.Finalizer) {
		if err := r.Update(ctx, &pool); err != nil {
			return ctrl.Result{}, fmt.Errorf("add finalizer: %w", err)
		}
	}
	if err := validate(pool.Spec); err != nil {
		// The spec has one writer and that writer validates; a bad spec is reported, not retried.
		return ctrl.Result{}, r.report(ctx, &pool, nil, err)
	}
	dep, err := r.reconcileDeployment(ctx, &pool)
	if err == nil {
		err = r.reconcileService(ctx, &pool)
	}
	if err == nil {
		err = r.reconcileAutoscaler(ctx, &pool)
	}
	if err != nil {
		if serr := r.report(ctx, &pool, dep, err); serr != nil {
			err = errors.Join(err, serr)
		}
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, r.report(ctx, &pool, dep, nil)
}

func validate(s v1alpha1.AgentRuntimePoolSpec) error {
	switch {
	case s.Image == "":
		return errors.New("the spec has no image")
	case s.MinReplicas < 0 || s.MaxReplicas < 1 || s.MaxReplicas < s.MinReplicas:
		return fmt.Errorf("replicas %d..%d are not a valid range", s.MinReplicas, s.MaxReplicas)
	}
	return nil
}

func labels(pool *v1alpha1.AgentRuntimePool) map[string]string {
	return map[string]string{
		v1alpha1.PoolLabel:             pool.Name,
		"app.kubernetes.io/name":       "robotelos-runtime",
		"app.kubernetes.io/managed-by": "robotelos-runtime-operator",
	}
}

func selector(pool *v1alpha1.AgentRuntimePool) map[string]string {
	return map[string]string{v1alpha1.PoolLabel: pool.Name}
}

func elastic(s v1alpha1.AgentRuntimePoolSpec) bool { return s.MaxReplicas != s.MinReplicas }

// own makes the pool the controller of obj, but only if nobody else controls an object that
// already exists.
func (r *Reconciler) own(pool *v1alpha1.AgentRuntimePool, obj client.Object) error {
	if obj.GetResourceVersion() != "" && !metav1.IsControlledBy(obj, pool) {
		return fmt.Errorf("%w: %T %q", ErrNotOwned, obj, obj.GetName())
	}
	if err := controllerutil.SetControllerReference(pool, obj, r.Scheme); err != nil {
		return fmt.Errorf("set pool owner: %w", err)
	}
	return nil
}

func mergeLabels(obj client.Object, want map[string]string) {
	l := obj.GetLabels()
	if l == nil {
		l = map[string]string{}
	}
	maps.Copy(l, want)
	obj.SetLabels(l)
}

func (r *Reconciler) reconcileDeployment(ctx context.Context, pool *v1alpha1.AgentRuntimePool) (*appsv1.Deployment, error) {
	dep := &appsv1.Deployment{Namespace: pool.Namespace, Name: pool.Name}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, dep, func() error {
		if err := r.own(pool, dep); err != nil {
			return err
		}
		mergeLabels(dep, labels(pool))
		spec := &dep.Spec
		if spec.Selector == nil { // immutable: set once
			spec.Selector = &metav1.LabelSelector{MatchLabels: selector(pool)}
		}
		if spec.Replicas == nil || !elastic(pool.Spec) {
			n := pool.Spec.MinReplicas // an elastic pool's replica count belongs to its autoscaler
			spec.Replicas = &n
		}
		tl := spec.Template.Labels
		if tl == nil {
			tl = map[string]string{}
		}
		maps.Copy(tl, labels(pool))
		spec.Template.Labels = tl
		ps := &spec.Template.Spec
		if len(ps.Containers) == 0 {
			ps.Containers = []corev1.Container{{Name: "runtime"}}
		}
		c := &ps.Containers[0]
		c.Name, c.Image = "runtime", pool.Spec.Image
		c.Resources = pool.Spec.Resources
		if len(c.Ports) == 0 {
			c.Ports = []corev1.ContainerPort{{Name: "grpc", ContainerPort: RuntimePort, Protocol: corev1.ProtocolTCP}}
		}
		if c.ReadinessProbe == nil {
			c.ReadinessProbe = &corev1.Probe{HTTPGet: &corev1.HTTPGetAction{Path: "/readyz", Port: intstr.FromInt(ProbePort)}}
		}
		if c.LivenessProbe == nil {
			c.LivenessProbe = &corev1.Probe{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt(ProbePort)}}
		}
		if c.SecurityContext == nil {
			f, t := false, true
			c.SecurityContext = &corev1.SecurityContext{AllowPrivilegeEscalation: &f, RunAsNonRoot: &t}
		}
		ps.NodeSelector = pool.Spec.NodeSelector
		ps.Tolerations = pool.Spec.Tolerations
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reconcile deployment: %w", err)
	}
	return dep, nil
}

func (r *Reconciler) reconcileService(ctx context.Context, pool *v1alpha1.AgentRuntimePool) error {
	svc := &corev1.Service{Namespace: pool.Namespace, Name: pool.Name}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, svc, func() error {
		if err := r.own(pool, svc); err != nil {
			return err
		}
		mergeLabels(svc, labels(pool))
		svc.Spec.Selector = selector(pool)
		if len(svc.Spec.Ports) == 0 {
			svc.Spec.Ports = []corev1.ServicePort{{}}
		}
		p := &svc.Spec.Ports[0]
		p.Name, p.Port, p.TargetPort, p.Protocol = "grpc", RuntimePort, intstr.FromInt(RuntimePort), corev1.ProtocolTCP
		return nil
	})
	if err != nil {
		return fmt.Errorf("reconcile service: %w", err)
	}
	return nil
}

func (r *Reconciler) reconcileAutoscaler(ctx context.Context, pool *v1alpha1.AgentRuntimePool) error {
	hpa := &autoscalingv2.HorizontalPodAutoscaler{Namespace: pool.Namespace, Name: pool.Name}
	if !elastic(pool.Spec) {
		// A fixed-size pool has no autoscaler; remove one only if this pool made it.
		err := r.Get(ctx, client.ObjectKeyFromObject(hpa), hpa)
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read autoscaler: %w", err)
		}
		if !metav1.IsControlledBy(hpa, pool) {
			return nil
		}
		if err := r.Delete(ctx, hpa); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete autoscaler: %w", err)
		}
		return nil
	}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, hpa, func() error {
		if err := r.own(pool, hpa); err != nil {
			return err
		}
		mergeLabels(hpa, labels(pool))
		min := max(pool.Spec.MinReplicas,
			// an HPA cannot scale to zero without a feature gate
			1)
		hpa.Spec.MinReplicas, hpa.Spec.MaxReplicas = &min, pool.Spec.MaxReplicas
		hpa.Spec.ScaleTargetRef = autoscalingv2.CrossVersionObjectReference{APIVersion: "apps/v1", Kind: "Deployment", Name: pool.Name}
		if len(hpa.Spec.Metrics) == 0 {
			target := int32(cpuTarget)
			hpa.Spec.Metrics = []autoscalingv2.MetricSpec{{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricSource{
				Name: corev1.ResourceCPU, Target: autoscalingv2.MetricTarget{Type: autoscalingv2.UtilizationMetricType, AverageUtilization: &target},
			}}}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("reconcile autoscaler: %w", err)
	}
	return nil
}

// report writes the pool's status from the Deployment and the outcome of this reconcile. It is
// the only thing the operator writes on the pool itself.
func (r *Reconciler) report(ctx context.Context, pool *v1alpha1.AgentRuntimePool, dep *appsv1.Deployment, cause error) error {
	st := pool.Status.DeepCopy()
	st.ObservedGeneration = pool.Generation
	var ready int32
	if dep != nil {
		ready = dep.Status.ReadyReplicas
	}
	if cause == nil {
		st.ObservedSourceGeneration, st.ObservedSourceDigest = pool.Spec.SourceGeneration, pool.Spec.SourceDigest
	}
	st.ReadyReplicas = ready
	set := func(typ string, ok bool, reason, msg string) {
		status := metav1.ConditionFalse
		if ok {
			status = metav1.ConditionTrue
		}
		meta.SetStatusCondition(&st.Conditions, metav1.Condition{Type: typ, Status: status, Reason: reason, Message: msg, ObservedGeneration: pool.Generation})
	}
	set(v1alpha1.ConditionOperatorReconciling, cause != nil && !errors.Is(cause, ErrNotOwned), reasonOr(cause, "Retrying", "ReconcileComplete"), message(cause, "the pool matches its spec"))
	set(v1alpha1.ConditionInfrastructureDegraded, cause != nil, reasonOr(cause, "ReconcileFailed", "NoFailure"), message(cause, "no failure"))
	if cause != nil {
		set(v1alpha1.ConditionCapacityAvailable, false, "NotReconciled", "the pool could not be reconciled")
		set(v1alpha1.ConditionPoolReady, false, "NotReconciled", "the pool could not be reconciled")
	} else {
		enough := ready >= pool.Spec.MinReplicas && (pool.Spec.MinReplicas > 0 || dep == nil || dep.Status.AvailableReplicas > 0 || pool.Spec.MaxReplicas == 0)
		capReason := "EnoughReplicas"
		if !enough {
			capReason = "WaitingForReplicas"
		}
		set(v1alpha1.ConditionCapacityAvailable, enough, capReason, fmt.Sprintf("%d of at least %d replicas are ready", ready, pool.Spec.MinReplicas))
		poolReady := enough && ready > 0
		reason := "AllReplicasReady"
		if !poolReady {
			reason = "WaitingForReplicas"
		}
		set(v1alpha1.ConditionPoolReady, poolReady, reason, "this says nothing about which agent releases the pool serves")
	}
	if apiequality.Semantic.DeepEqual(*st, pool.Status) {
		return nil
	}
	pool.Status = *st
	if err := r.Status().Update(ctx, pool); err != nil {
		return fmt.Errorf("update status: %w", err)
	}
	return nil
}

func reasonOr(err error, onErr, ok string) string {
	if err == nil {
		return ok
	}
	return onErr
}

func message(err error, ok string) string {
	if err == nil {
		return ok
	}
	return err.Error()
}

// finalize removes the objects this pool controls and then the finalizer.
func (r *Reconciler) finalize(ctx context.Context, pool *v1alpha1.AgentRuntimePool) error {
	if !controllerutil.ContainsFinalizer(pool, v1alpha1.Finalizer) {
		return nil
	}
	for _, obj := range []client.Object{&autoscalingv2.HorizontalPodAutoscaler{}, &corev1.Service{}, &appsv1.Deployment{}} {
		obj.SetNamespace(pool.Namespace)
		obj.SetName(pool.Name)
		if err := r.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
			if apierrors.IsNotFound(err) {
				continue
			}
			return fmt.Errorf("read %T for cleanup: %w", obj, err)
		}
		if !metav1.IsControlledBy(obj, pool) {
			continue // never delete what this pool does not control
		}
		if err := r.Delete(ctx, obj); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete %T: %w", obj, err)
		}
	}
	controllerutil.RemoveFinalizer(pool, v1alpha1.Finalizer)
	if err := r.Update(ctx, pool); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("remove finalizer: %w", err)
	}
	return nil
}
