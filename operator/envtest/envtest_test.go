//go:build envtest

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package envtest_test runs the operator and the projector against a real kube-apiserver and
// etcd (controller-runtime's envtest): real defaulting, real CRD validation, real conflicts.
// It is skipped unless KUBEBUILDER_ASSETS names the binaries:
//
//	export KUBEBUILDER_ASSETS="$(go run sigs.k8s.io/controller-runtime/tools/setup-envtest@latest use -p path)"
//	go test -tags envtest ./envtest
//
// envtest has no kube-controller-manager, so no pod is ever started and no garbage collector
// runs: readiness is set by the test, and cleanup is the operator's own finalizer.
package envtest_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/operator/api/v1alpha1"
	"github.com/robotelos/robotelos/operator/internal/controller"
	"github.com/robotelos/robotelos/operator/projector"
)

const ns = "robotelos"

var (
	cfgRest = struct {
		env    *envtest.Environment
		scheme *runtime.Scheme
	}{}
	cl client.Client
)

func TestMain(m *testing.M) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		os.Exit(0) // skipped: see the package comment
	}
	root, err := repo.Root()
	if err != nil {
		panic(err)
	}
	cfgRest.env = &envtest.Environment{CRDDirectoryPaths: []string{filepath.Join(root, "operator", "config", "crd")}, ErrorIfCRDPathMissing: true}
	restCfg, err := cfgRest.env.Start()
	if err != nil {
		panic(err)
	}
	cfgRest.scheme = runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(cfgRest.scheme)
	_ = v1alpha1.AddToScheme(cfgRest.scheme)
	cl, err = client.New(restCfg, client.Options{Scheme: cfgRest.scheme})
	if err != nil {
		panic(err)
	}
	if err := cl.Create(context.Background(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = cfgRest.env.Stop()
	os.Exit(code)
}

// startOperator runs a manager with the reconciler until the test ends and returns a stop function,
// so a test can restart it.
func startOperator(t *testing.T) (stop func()) {
	t.Helper()
	skip := true // several managers run one after another in this process
	mgr, err := ctrl.NewManager(cfgRest.env.Config, ctrl.Options{
		Scheme: cfgRest.scheme, Metrics: metricsserver.Options{BindAddress: "0"},
		Cache:      cache.Options{DefaultNamespaces: map[string]cache.Config{ns: {}}},
		Controller: config.Controller{SkipNameValidation: &skip},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := (&controller.Reconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme()}).SetupWithManager(mgr); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = mgr.Start(ctx) }()
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			cancel()
			<-done
		}
	}
	t.Cleanup(stop)
	return stop
}

func pool(name string, gen int64, min, max int) fleet.Pool {
	return fleet.Pool{
		ID: "uid-" + name, Name: name, Generation: gen, Digest: "sha256:" + name, State: "ACTIVE", ReplicasMin: min, ReplicasMax: max,
		Profile: json.RawMessage(`{"image":"robotelos/harness:1","resources":{"requests":{"cpu":"250m"}}}`), Placement: json.RawMessage(`{}`),
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func get(name string, obj client.Object) error {
	return cl.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, obj)
}

func TestSharedPoolEndToEndAgainstARealAPIServer(t *testing.T) {
	startOperator(t)
	p, err := projector.New(cl, ns)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := p.Ensure(ctx, []fleet.Pool{pool("shared", 3, 2, 4)}); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	eventually(t, "the shared deployment", func() bool { return get("shared", &dep) == nil })
	var svc corev1.Service
	var hpa autoscalingv2.HorizontalPodAutoscaler
	eventually(t, "the service and the autoscaler", func() bool { return get("shared", &svc) == nil && get("shared", &hpa) == nil })

	// Status: the operator acted on source generation 3, and the projector reports exactly that.
	eventually(t, "the observed source generation", func() bool {
		obs, err := p.Observe(ctx)
		return err == nil && len(obs) == 1 && obs[0].ObservedGeneration == 3 && obs[0].PoolID == "uid-shared"
	})
	var cr v1alpha1.AgentRuntimePool
	_ = get("shared", &cr)
	if meta.IsStatusConditionTrue(cr.Status.Conditions, v1alpha1.ConditionPoolReady) {
		t.Fatal("a pool whose pods never started is Ready")
	}

	// Reconciling again changes nothing on a real server: same resource versions.
	before := dep.ResourceVersion
	time.Sleep(1500 * time.Millisecond)
	_ = get("shared", &dep)
	if dep.ResourceVersion != before {
		t.Fatalf("the deployment was rewritten without a change (resourceVersion %s -> %s): the reconcile is not idempotent against real defaulting", before, dep.ResourceVersion)
	}

	// An out-of-band spec edit is reverted by the projector (the single writer).
	_ = get("shared", &cr)
	cr.Spec.Image = "evil/image"
	if err := cl.Update(ctx, &cr); err != nil {
		t.Fatal(err)
	}
	if err := p.Ensure(ctx, []fleet.Pool{pool("shared", 3, 2, 4)}); err != nil {
		t.Fatal(err)
	}
	_ = get("shared", &cr)
	if cr.Spec.Image != "robotelos/harness:1" {
		t.Fatalf("drift not reverted: %q", cr.Spec.Image)
	}
	eventually(t, "the deployment to follow the reverted spec", func() bool {
		return get("shared", &dep) == nil && dep.Spec.Template.Spec.Containers[0].Image == "robotelos/harness:1"
	})

	// Capacity change, as a new source generation.
	if err := p.Ensure(ctx, []fleet.Pool{pool("shared", 4, 3, 9)}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the autoscaler bounds to follow the capacity", func() bool {
		return get("shared", &hpa) == nil && hpa.Spec.MaxReplicas == 9 && *hpa.Spec.MinReplicas == 3
	})
}

func TestAnOperatorRestartAndAMissedEventChangeNothing(t *testing.T) {
	stop := startOperator(t)
	p, _ := projector.New(cl, ns)
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("restart", 1, 1, 1)}); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	eventually(t, "the deployment", func() bool { return get("restart", &dep) == nil })
	stop()
	// While the operator is down the spec changes; nothing is lost, because the next start reads the level.
	if err := p.Ensure(context.Background(), []fleet.Pool{pool("restart", 2, 2, 2)}); err != nil {
		t.Fatal(err)
	}
	startOperator(t)
	eventually(t, "the restarted operator to catch up", func() bool { return get("restart", &dep) == nil && *dep.Spec.Replicas == 2 })
}

func TestDeletingAPoolRemovesItsChildren(t *testing.T) {
	startOperator(t)
	p, _ := projector.New(cl, ns)
	ctx := context.Background()
	if err := p.Ensure(ctx, []fleet.Pool{pool("doomed", 1, 1, 1)}); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	eventually(t, "the deployment", func() bool { return get("doomed", &dep) == nil })
	if err := p.Ensure(ctx, nil); err != nil { // the pool left the snapshot
		t.Fatal(err)
	}
	eventually(t, "the pool and its children to be gone", func() bool {
		var cr v1alpha1.AgentRuntimePool
		return apierrors.IsNotFound(get("doomed", &cr)) && apierrors.IsNotFound(get("doomed", &dep))
	})
}

func TestTheAPIServerRejectsAnInvalidSpec(t *testing.T) {
	cr := &v1alpha1.AgentRuntimePool{Spec: v1alpha1.AgentRuntimePoolSpec{Image: "x", MinReplicas: -1, MaxReplicas: 0, SourceUID: "u", SourceDigest: "d"}}
	cr.Namespace, cr.Name = ns, "invalid"
	if err := cl.Create(context.Background(), cr); err == nil {
		t.Fatal("the CRD schema accepted negative replicas")
	}
}
