// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package projector_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/operator/api/v1alpha1"
	"github.com/robotelos/robotelos/operator/projector"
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

func newClient(tb testing.TB, objs ...client.Object) client.WithWatch {
	tb.Helper()
	return fake.NewClientBuilder().WithScheme(newScheme(tb)).WithObjects(objs...).WithStatusSubresource(&v1alpha1.AgentRuntimePool{}).Build()
}

func pool(name string, gen int64) fleet.Pool {
	return fleet.Pool{
		ID: "uid-" + name, Name: name, Generation: gen, Digest: fmt.Sprintf("sha256:%s-%d", name, gen), State: "ACTIVE", ReplicasMin: 2, ReplicasMax: 4,
		Profile:   json.RawMessage(`{"image":"robotelos/harness:1","resources":{"requests":{"cpu":"500m","memory":"256Mi"}}}`),
		Placement: json.RawMessage(`{"nodeSelector":{"pool":"agents"}}`),
	}
}

func newProjector(tb testing.TB, c client.Client) *projector.Projector {
	tb.Helper()
	p, err := projector.New(c, ns)
	if err != nil {
		tb.Fatal(err)
	}
	return p
}

func get(tb testing.TB, c client.Client, name string) *v1alpha1.AgentRuntimePool {
	tb.Helper()
	var cr v1alpha1.AgentRuntimePool
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &cr); err != nil {
		tb.Fatalf("get %s: %v", name, err)
	}
	return &cr
}

func TestEnsureCreatesTheCustomResourceFromTheIntent(t *testing.T) {
	c := newClient(t)
	if err := newProjector(t, c).Ensure(context.Background(), []fleet.Pool{pool("shared", 3)}); err != nil {
		t.Fatal(err)
	}
	cr := get(t, c, "shared")
	if cr.Labels[v1alpha1.ManagedByLabel] != v1alpha1.ManagedByFleetAgent {
		t.Fatalf("labels = %v", cr.Labels)
	}
	s := cr.Spec
	if s.Image != "robotelos/harness:1" || s.MinReplicas != 2 || s.MaxReplicas != 4 || s.SourceUID != "uid-shared" || s.SourceGeneration != 3 || s.SourceDigest != "sha256:shared-3" {
		t.Fatalf("spec = %+v", s)
	}
	if s.NodeSelector["pool"] != "agents" || s.Resources.Requests.Cpu().String() != "500m" {
		t.Fatalf("placement or resources lost: %+v", s)
	}
}

func TestEnsureIsIdempotentAndWritesNothingWhenNothingChanged(t *testing.T) {
	var writes int
	c := interceptorClient(t, &writes)
	p := newProjector(t, c)
	for range 3 {
		if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if writes != 1 {
		t.Fatalf("%d writes for three identical Ensure calls, want exactly the first creation", writes)
	}
}

func interceptorClient(tb testing.TB, writes *int) client.Client {
	tb.Helper()
	return fake.NewClientBuilder().WithScheme(newScheme(tb)).WithStatusSubresource(&v1alpha1.AgentRuntimePool{}).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			*writes++
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			*writes++
			return c.Update(ctx, obj, opts...)
		},
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			*writes++
			return c.Delete(ctx, obj, opts...)
		},
	}).Build()
}

func TestACapacityChangeUpdatesTheSpecInPlace(t *testing.T) {
	c := newClient(t)
	p := newProjector(t, c)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 1)}); err != nil {
		t.Fatal(err)
	}
	next := pool("shared", 2)
	next.ReplicasMin, next.ReplicasMax = 5, 9
	if err := p.Ensure(context.Background(), []fleet.Pool{next}); err != nil {
		t.Fatal(err)
	}
	cr := get(t, c, "shared")
	if cr.Spec.MinReplicas != 5 || cr.Spec.MaxReplicas != 9 || cr.Spec.SourceGeneration != 2 {
		t.Fatalf("spec = %+v", cr.Spec)
	}
}

func TestAnOutOfBandSpecEditIsReverted(t *testing.T) {
	c := newClient(t)
	p := newProjector(t, c)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 1)}); err != nil {
		t.Fatal(err)
	}
	cr := get(t, c, "shared")
	cr.Spec.Image = "evil/image:latest"
	cr.Spec.MaxReplicas = 500
	if err := c.Update(context.Background(), cr); err != nil {
		t.Fatal(err)
	}
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 1)}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, c, "shared").Spec; got.Image != "robotelos/harness:1" || got.MaxReplicas != 4 {
		t.Fatalf("drift was not reverted: %+v", got)
	}
}

func TestOnlyManagedPoolsAreDeletedAndNothingElseIsTouched(t *testing.T) {
	foreign := &v1alpha1.AgentRuntimePool{Namespace: ns, Name: "hand-made", Spec: v1alpha1.AgentRuntimePoolSpec{Image: "x", MaxReplicas: 1}}
	c := newClient(t, foreign)
	p := newProjector(t, c)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("a", 1), pool("b", 1)}); err != nil {
		t.Fatal(err)
	}
	// "b" leaves the snapshot, "a" is going away explicitly.
	gone := pool("a", 2)
	gone.State = "DELETING"
	if err := p.Ensure(context.Background(), []fleet.Pool{gone}); err != nil {
		t.Fatal(err)
	}
	var list v1alpha1.AgentRuntimePoolList
	if err := c.List(context.Background(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Name != "hand-made" {
		t.Fatalf("remaining pools = %v, want only the one nobody here owns", names(list.Items))
	}
}

func TestEnsureRefusesToTakeOverAnUnmanagedPool(t *testing.T) {
	foreign := &v1alpha1.AgentRuntimePool{Namespace: ns, Name: "shared", Spec: v1alpha1.AgentRuntimePoolSpec{Image: "mine", MaxReplicas: 1}}
	c := newClient(t, foreign)
	err := newProjector(t, c).Ensure(context.Background(), []fleet.Pool{pool("shared", 1)})
	if !errors.Is(err, projector.ErrNotManaged) {
		t.Fatalf("err = %v, want ErrNotManaged", err)
	}
	if got := get(t, c, "shared").Spec.Image; got != "mine" {
		t.Fatalf("an unmanaged pool was overwritten: %q", got)
	}
}

func TestAnInvalidPoolFailsAloneAndTheRestStillProject(t *testing.T) {
	c := newClient(t)
	bad := pool("bad", 1)
	bad.Profile = json.RawMessage(`{"resources":{}}`) // no image
	err := newProjector(t, c).Ensure(context.Background(), []fleet.Pool{bad, pool("good", 1)})
	if !errors.Is(err, projector.ErrInvalidPool) {
		t.Fatalf("err = %v, want ErrInvalidPool", err)
	}
	get(t, c, "good")
}

func TestAnUnavailableAPIReturnsAnErrorAndTheIntentIsRetriedLater(t *testing.T) {
	down := true
	c := fake.NewClientBuilder().WithScheme(newScheme(t)).WithStatusSubresource(&v1alpha1.AgentRuntimePool{}).WithInterceptorFuncs(interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, l client.ObjectList, opts ...client.ListOption) error {
			if down {
				return errors.New("connection refused")
			}
			return c.List(ctx, l, opts...)
		},
	}).Build()
	p := newProjector(t, c)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 1)}); err == nil {
		t.Fatal("Ensure reported success with the API down")
	}
	down = false
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 1)}); err != nil {
		t.Fatal(err)
	}
	get(t, c, "shared")
}

func TestObserveReportsOnlyWhatTheOperatorHasObserved(t *testing.T) {
	c := newClient(t)
	p := newProjector(t, c)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 5)}); err != nil {
		t.Fatal(err)
	}
	// The operator has not looked at the pool yet: it must not be reported as at generation 5.
	got, err := p.Observe(context.Background())
	if err != nil || len(got) != 1 || got[0].PoolID != "uid-shared" || got[0].ObservedGeneration != 0 {
		t.Fatalf("before the operator acted: %+v, %v", got, err)
	}
	cr := get(t, c, "shared")
	cr.Status = v1alpha1.AgentRuntimePoolStatus{
		ObservedGeneration: cr.Generation, ObservedSourceGeneration: 4, ObservedSourceDigest: "sha256:shared-4", ReadyReplicas: 2,
		Conditions: []metav1.Condition{{Type: v1alpha1.ConditionPoolReady, Status: metav1.ConditionTrue, Reason: "AllReplicasReady", LastTransitionTime: metav1.Now()}},
	}
	if err := c.Status().Update(context.Background(), cr); err != nil {
		t.Fatal(err)
	}
	got, _ = p.Observe(context.Background())
	if got[0].ObservedGeneration != 4 || got[0].ReadyReplicas != 2 || got[0].SourceDigest != "sha256:shared-4" {
		t.Fatalf("observation = %+v, want the operator's last observed source generation (4), not the desired (5)", got[0])
	}
	var conds []metav1.Condition
	if err := json.Unmarshal(got[0].Conditions, &conds); err != nil || len(conds) != 1 || conds[0].Type != v1alpha1.ConditionPoolReady {
		t.Fatalf("conditions = %s, %v", got[0].Conditions, err)
	}
}

func TestObserveNeverClaimsMoreThanWasDesired(t *testing.T) {
	c := newClient(t)
	p := newProjector(t, c)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("shared", 2)}); err != nil {
		t.Fatal(err)
	}
	cr := get(t, c, "shared")
	cr.Status.ObservedSourceGeneration = 99 // an impossible claim
	if err := c.Status().Update(context.Background(), cr); err != nil {
		t.Fatal(err)
	}
	got, _ := p.Observe(context.Background())
	if got[0].ObservedGeneration != 2 {
		t.Fatalf("observed generation = %d, want it capped at the desired 2", got[0].ObservedGeneration)
	}
}

func TestObserveIgnoresPoolsThisProjectorDoesNotOwn(t *testing.T) {
	foreign := &v1alpha1.AgentRuntimePool{Namespace: ns, Name: "hand-made", Spec: v1alpha1.AgentRuntimePoolSpec{SourceUID: "x"}}
	c := newClient(t, foreign)
	got, err := newProjector(t, c).Observe(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("observed %+v, %v", got, err)
	}
}

func names(items []v1alpha1.AgentRuntimePool) []string {
	var out []string
	for _, i := range items {
		out = append(out, i.Name)
	}
	return out
}

// ---- mapping: property and fuzz ----------------------------------------------------------------

func TestSpecFromPoolRoundTripsTheIntent(t *testing.T) {
	spec, err := projector.SpecFromPool(pool("shared", 7))
	if err != nil {
		t.Fatal(err)
	}
	back := projector.PoolFromSpec("shared", spec)
	if back.ID != "uid-shared" || back.Generation != 7 || back.Digest != "sha256:shared-7" || back.ReplicasMin != 2 || back.ReplicasMax != 4 {
		t.Fatalf("round trip = %+v", back)
	}
}

func FuzzSpecFromPool(f *testing.F) {
	f.Add(`{"image":"i"}`, `{}`, 1, 2)
	f.Add(`{"image":"i","resources":{"limits":{"cpu":"1"}}}`, `{"nodeSelector":{"a":"b"},"tolerations":[{"key":"k","operator":"Exists"}]}`, 0, 0)
	f.Add(`not json`, `[`, -1, 99)
	f.Fuzz(func(t *testing.T, profile, placement string, min, max int) {
		p := fleet.Pool{ID: "u", Name: "p", Generation: 1, Digest: "d", Profile: json.RawMessage(profile), Placement: json.RawMessage(placement), ReplicasMin: min, ReplicasMax: max}
		spec, err := projector.SpecFromPool(p)
		if err != nil {
			if !errors.Is(err, projector.ErrInvalidPool) {
				t.Fatalf("undocumented error: %v", err)
			}
			return
		}
		// What the mapping accepts is always a valid, internally consistent spec.
		if spec.Image == "" || spec.MinReplicas < 0 || spec.MaxReplicas < 1 || spec.MaxReplicas < spec.MinReplicas || spec.SourceUID != "u" {
			t.Fatalf("invalid spec accepted: %+v", spec)
		}
		again, err := projector.SpecFromPool(p)
		if err != nil || fmt.Sprint(again) != fmt.Sprint(spec) {
			t.Fatal("the mapping is not deterministic")
		}
	})
}

func BenchmarkEnsure100Pools(b *testing.B) {
	pools := make([]fleet.Pool, 100)
	for i := range pools {
		pools[i] = pool(fmt.Sprintf("pool-%03d", i), 1)
	}
	b.Run("create", func(b *testing.B) {
		for range b.N {
			c := newClient(b)
			if err := newProjector(b, c).Ensure(context.Background(), pools); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("steady", func(b *testing.B) {
		c := newClient(b)
		p := newProjector(b, c)
		if err := p.Ensure(context.Background(), pools); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		for range b.N {
			if err := p.Ensure(context.Background(), pools); err != nil {
				b.Fatal(err)
			}
		}
	})
}
