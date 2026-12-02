// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/robotelos/robotelos/operator/api/v1alpha1"
	"github.com/robotelos/robotelos/operator/internal/controller"
)

const ns = "robotelos"

func newScheme(tb testing.TB) *runtime.Scheme {
	tb.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		tb.Fatal(err)
	}
	if err := v1alpha1.AddToScheme(s); err != nil {
		tb.Fatal(err)
	}
	return s
}

func builder(tb testing.TB, objs ...client.Object) *fake.ClientBuilder {
	tb.Helper()
	return fake.NewClientBuilder().WithScheme(newScheme(tb)).WithObjects(objs...).
		WithStatusSubresource(&v1alpha1.AgentRuntimePool{}, &appsv1.Deployment{})
}

func newPool(name string) *v1alpha1.AgentRuntimePool {
	return &v1alpha1.AgentRuntimePool{
		Namespace: ns, Name: name, Labels: map[string]string{v1alpha1.ManagedByLabel: v1alpha1.ManagedByFleetAgent},
		Spec: v1alpha1.AgentRuntimePoolSpec{
			Image: "robotelos/harness:1", MinReplicas: 2, MaxReplicas: 4,
			Resources:    corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")}},
			NodeSelector: map[string]string{"pool": "agents"}, SourceUID: "uid-" + name, SourceGeneration: 3, SourceDigest: "sha256:d3",
		},
	}
}

func reconciler(tb testing.TB, c client.Client) *controller.Reconciler {
	tb.Helper()
	return &controller.Reconciler{Client: c, Scheme: newScheme(tb)}
}

func reconcile(tb testing.TB, r *controller.Reconciler, name string) error {
	tb.Helper()
	_, err := r.Reconcile(context.Background(), ctrl.Request{Namespace: ns, Name: name})
	return err
}

func key(name string) types.NamespacedName { return types.NamespacedName{Namespace: ns, Name: name} }

func TestOneSharedDeploymentAndServiceAreCreatedAndOwned(t *testing.T) {
	pool := newPool("shared")
	c := builder(t, pool).Build()
	if err := reconcile(t, reconciler(t, c), "shared"); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	if err := c.Get(context.Background(), key("shared"), &dep); err != nil {
		t.Fatalf("deployment: %v", err)
	}
	if !metav1.IsControlledBy(&dep, pool) {
		t.Fatalf("the deployment is not controlled by the pool: %+v", dep.OwnerReferences)
	}
	if dep.Spec.Template.Spec.Containers[0].Image != "robotelos/harness:1" || *dep.Spec.Replicas != 2 || dep.Spec.Template.Spec.NodeSelector["pool"] != "agents" {
		t.Fatalf("deployment spec = %+v", dep.Spec)
	}
	if dep.Spec.Template.Spec.Containers[0].Resources.Requests.Cpu().String() != "500m" {
		t.Fatal("resources were not applied")
	}
	var svc corev1.Service
	if err := c.Get(context.Background(), key("shared"), &svc); err != nil || !metav1.IsControlledBy(&svc, pool) {
		t.Fatalf("service: %v", err)
	}
	var hpa autoscalingv2.HorizontalPodAutoscaler
	if err := c.Get(context.Background(), key("shared"), &hpa); err != nil || *hpa.Spec.MinReplicas != 2 || hpa.Spec.MaxReplicas != 4 {
		t.Fatalf("hpa: %v %+v", err, hpa.Spec)
	}
	var got v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &got)
	if !containsString(got.Finalizers, v1alpha1.Finalizer) {
		t.Fatal("the pool has no cleanup finalizer")
	}
}

func containsString(s []string, v string) bool {
	return slices.Contains(s, v)
}

func TestThereIsExactlyOneWorkloadPerPoolNeverPerAgent(t *testing.T) {
	c := builder(t, newPool("a"), newPool("b")).Build()
	r := reconciler(t, c)
	for _, n := range []string{"a", "b", "a", "b", "a"} {
		if err := reconcile(t, r, n); err != nil {
			t.Fatal(err)
		}
	}
	var deps appsv1.DeploymentList
	_ = c.List(context.Background(), &deps)
	var svcs corev1.ServiceList
	_ = c.List(context.Background(), &svcs)
	if len(deps.Items) != 2 || len(svcs.Items) != 2 {
		t.Fatalf("%d deployments and %d services for two pools", len(deps.Items), len(svcs.Items))
	}
}

func TestAFixedSizePoolHasNoAutoscalerAndGainsOneWhenItBecomesElastic(t *testing.T) {
	pool := newPool("shared")
	pool.Spec.MinReplicas, pool.Spec.MaxReplicas = 3, 3
	c := builder(t, pool).Build()
	r := reconciler(t, c)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	var hpa autoscalingv2.HorizontalPodAutoscaler
	if err := c.Get(context.Background(), key("shared"), &hpa); !apierrors.IsNotFound(err) {
		t.Fatalf("a fixed-size pool has an autoscaler: %v", err)
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	cur.Spec.MaxReplicas = 8
	_ = c.Update(context.Background(), &cur)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), key("shared"), &hpa); err != nil || hpa.Spec.MaxReplicas != 8 {
		t.Fatalf("hpa after growth: %v", err)
	}
	_ = c.Get(context.Background(), key("shared"), &cur)
	cur.Spec.MaxReplicas = 3
	_ = c.Update(context.Background(), &cur)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), key("shared"), &hpa); !apierrors.IsNotFound(err) {
		t.Fatalf("the autoscaler was not removed when the pool became fixed: %v", err)
	}
}

func TestACapacityChangeUpdatesTheDeployment(t *testing.T) {
	c := builder(t, newPool("shared")).Build()
	r := reconciler(t, c)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	cur.Spec.MinReplicas, cur.Spec.MaxReplicas, cur.Spec.Image = 6, 12, "robotelos/harness:2"
	_ = c.Update(context.Background(), &cur)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	_ = c.Get(context.Background(), key("shared"), &dep)
	var hpa autoscalingv2.HorizontalPodAutoscaler
	_ = c.Get(context.Background(), key("shared"), &hpa)
	if dep.Spec.Template.Spec.Containers[0].Image != "robotelos/harness:2" || *hpa.Spec.MinReplicas != 6 || hpa.Spec.MaxReplicas != 12 {
		t.Fatalf("deployment %+v / hpa %+v", dep.Spec.Template.Spec.Containers[0].Image, hpa.Spec)
	}
}

func TestReconcilingAgainWritesNothingAndSurvivesARestart(t *testing.T) {
	var writes int
	c := builder(t, newPool("shared")).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			writes++
			return c.Create(ctx, o, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			writes++
			return c.Update(ctx, o, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, o client.Object, p client.Patch, opts ...client.PatchOption) error {
			writes++
			return c.Patch(ctx, o, p, opts...)
		},
		SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			writes++
			return c.SubResource(sub).Update(ctx, o, opts...)
		},
	}).Build()
	if err := reconcile(t, reconciler(t, c), "shared"); err != nil {
		t.Fatal(err)
	}
	settled := writes
	// A duplicate reconcile, and a brand new reconciler as after an operator restart.
	if err := reconcile(t, reconciler(t, c), "shared"); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(t, reconciler(t, c), "shared"); err != nil {
		t.Fatal(err)
	}
	if writes != settled {
		t.Fatalf("%d writes on reconciles of an unchanged pool", writes-settled)
	}
}

func TestStatusReportsReadinessOfTheInfrastructureOnly(t *testing.T) {
	c := builder(t, newPool("shared")).Build()
	r := reconciler(t, c)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	if meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionPoolReady) {
		t.Fatal("a pool with no ready replica is Ready")
	}
	if cur.Status.ObservedSourceGeneration != 3 || cur.Status.ObservedSourceDigest != "sha256:d3" {
		t.Fatalf("the status did not record the source it acted on: %+v", cur.Status)
	}
	var dep appsv1.Deployment
	_ = c.Get(context.Background(), key("shared"), &dep)
	dep.Status.Replicas, dep.Status.ReadyReplicas, dep.Status.AvailableReplicas = 2, 2, 2
	if err := c.Status().Update(context.Background(), &dep); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	_ = c.Get(context.Background(), key("shared"), &cur)
	if !meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionPoolReady) || !meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionCapacityAvailable) || cur.Status.ReadyReplicas != 2 {
		t.Fatalf("status = %+v", cur.Status)
	}
	if meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionInfrastructureDegraded) {
		t.Fatal("a healthy pool is degraded")
	}
	for _, typ := range []string{v1alpha1.ConditionPoolReady, v1alpha1.ConditionCapacityAvailable, v1alpha1.ConditionOperatorReconciling, v1alpha1.ConditionInfrastructureDegraded} {
		cond := meta.FindStatusCondition(cur.Status.Conditions, typ)
		if cond == nil || cond.Reason == "" || cond.ObservedGeneration != cur.Generation {
			t.Fatalf("condition %s = %+v", typ, cond)
		}
	}
}

func TestDeletingThePoolRemovesItsChildrenThenItself(t *testing.T) {
	c := builder(t, newPool("shared")).Build()
	r := reconciler(t, c)
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	if err := c.Delete(context.Background(), &cur); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	for _, obj := range []client.Object{&appsv1.Deployment{}, &corev1.Service{}, &autoscalingv2.HorizontalPodAutoscaler{}, &v1alpha1.AgentRuntimePool{}} {
		if err := c.Get(context.Background(), key("shared"), obj); !apierrors.IsNotFound(err) {
			t.Fatalf("%T still exists: %v", obj, err)
		}
	}
}

func TestAnUnrelatedWorkloadIsNeverTouched(t *testing.T) {
	other := &appsv1.Deployment{Namespace: ns, Name: "something-else", Spec: appsv1.DeploymentSpec{
		Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"a": "b"}},
		Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"a": "b"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "x", Image: "keep"}}}},
	}}
	c := builder(t, newPool("shared"), other).Build()
	r := reconciler(t, c)
	_ = reconcile(t, r, "shared")
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	_ = c.Delete(context.Background(), &cur)
	_ = reconcile(t, r, "shared")
	var got appsv1.Deployment
	if err := c.Get(context.Background(), key("something-else"), &got); err != nil || got.Spec.Template.Spec.Containers[0].Image != "keep" {
		t.Fatalf("an unrelated deployment was changed or deleted: %v", err)
	}
}

func TestItRefusesToAdoptAWorkloadItDoesNotOwn(t *testing.T) {
	squatter := &appsv1.Deployment{Namespace: ns, Name: "shared", Spec: appsv1.DeploymentSpec{
		Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"a": "b"}},
		Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"a": "b"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "x", Image: "squat"}}}},
	}}
	c := builder(t, newPool("shared"), squatter).Build()
	err := reconcile(t, reconciler(t, c), "shared")
	if err == nil {
		t.Fatal("the operator adopted a deployment it does not own")
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	if !meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionInfrastructureDegraded) {
		t.Fatalf("the failure is not visible in the status: %+v", cur.Status.Conditions)
	}
	var dep appsv1.Deployment
	_ = c.Get(context.Background(), key("shared"), &dep)
	if dep.Spec.Template.Spec.Containers[0].Image != "squat" {
		t.Fatal("the foreign deployment was modified")
	}
}

func TestAnUnavailableAPIFailsTheReconcileAndTheNextOneRecovers(t *testing.T) {
	down := true
	c := builder(t, newPool("shared")).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			if _, ok := o.(*appsv1.Deployment); ok && down {
				return errors.New("the API server is unavailable")
			}
			return c.Create(ctx, o, opts...)
		},
	}).Build()
	r := reconciler(t, c)
	if err := reconcile(t, r, "shared"); err == nil {
		t.Fatal("the reconcile succeeded with the API down")
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	if !meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionInfrastructureDegraded) {
		t.Fatalf("the pool does not say it is degraded: %+v", cur.Status.Conditions)
	}
	down = false
	if err := reconcile(t, r, "shared"); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	if err := c.Get(context.Background(), key("shared"), &dep); err != nil {
		t.Fatalf("the intent was lost: %v", err)
	}
	_ = c.Get(context.Background(), key("shared"), &cur)
	if meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionInfrastructureDegraded) {
		t.Fatal("the pool is still degraded after recovery")
	}
}

func TestAnInvalidSpecCreatesNothingAndSaysSo(t *testing.T) {
	pool := newPool("shared")
	pool.Spec.Image = ""
	c := builder(t, pool).Build()
	if err := reconcile(t, reconciler(t, c), "shared"); err != nil {
		t.Fatalf("a spec error is reported in the status, not retried forever: %v", err)
	}
	var dep appsv1.Deployment
	if err := c.Get(context.Background(), key("shared"), &dep); !apierrors.IsNotFound(err) {
		t.Fatal("a deployment was created from an invalid spec")
	}
	var cur v1alpha1.AgentRuntimePool
	_ = c.Get(context.Background(), key("shared"), &cur)
	if !meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionInfrastructureDegraded) {
		t.Fatal("an invalid spec is not reported")
	}
}

func TestAMissingPoolIsNotAnError(t *testing.T) {
	c := builder(t).Build()
	if err := reconcile(t, reconciler(t, c), "gone"); err != nil {
		t.Fatal(err)
	}
}
