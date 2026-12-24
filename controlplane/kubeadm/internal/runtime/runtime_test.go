package runtime

import (
	"context"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	configv1 "code.alauda.io/acp/library/platform-apis/config/v1"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
	controlplanev1 "sigs.k8s.io/cluster-api/api/controlplane/kubeadm/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/controllers/clustercache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestLockBindingAnnotationsRoundTrip(t *testing.T) {
	config := &bootstrapv1.KubeadmConfig{}
	binding := LockBinding{
		Phase: PhaseAdoptedManaged,
		Operation: coord.ActiveOperation{
			OperationID:    "op-1",
			Epoch:          7,
			TargetRevision: "apiserver-abc",
			RevisionUID:    "revision-uid",
			RevisionHash:   "hash",
		},
	}
	if err := WriteLockBinding(config, binding); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ReadLockBinding(config)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || !reflect.DeepEqual(got, binding) {
		t.Fatalf("got binding %#v, present=%t; want %#v", got, ok, binding)
	}
}

func TestReadLockBindingRejectsPartialReference(t *testing.T) {
	config := &bootstrapv1.KubeadmConfig{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{AnnBootstrapOperationID: "op-1"}}}
	if _, _, err := ReadLockBinding(config); err == nil {
		t.Fatal("expected partial lock binding to be rejected")
	}
}

func TestRenderDefaultManagedArgsUsesReleaseLineDefaults(t *testing.T) {
	args, err := RenderDefaultManagedArgs(&configv1.APIServerSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args[0].Name != "tls-min-version" || args[0].Value != "VersionTLS12" || args[1].Name != "tls-cipher-suites" {
		t.Fatalf("unexpected release defaults: %#v", args)
	}
}

func TestHookReconcileAdoptionSkipsDisconnectedCluster(t *testing.T) {
	hook := NewHook("global-kcp", "cluster-uid")
	_, err := hook.ReconcileAdoption(context.Background(), &clusterv1.Cluster{}, &fakeRuntimeClient{stateErr: clustercache.ErrClusterNotConnected})
	if err != nil {
		t.Fatalf("disconnected cluster must not block initialization: %v", err)
	}
}

func TestHookPrepareBootstrapFailsClosedWhenAdoptedAPIServerIsMissing(t *testing.T) {
	hook := NewHook("global-kcp", "cluster-uid")
	cluster := &clusterv1.Cluster{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{cpv1alpha1.AnnotationRuntimeManaged: "true"}}}
	_, _, err := hook.PrepareBootstrap(context.Background(), cluster, &controlplanev1.KubeadmControlPlane{}, &fakeRuntimeClient{apiErr: apierrors.NewNotFound(schema.GroupResource{Group: "config.alauda.io", Resource: "apiservers"}, "cluster")})
	if err == nil {
		t.Fatal("adopted cluster with missing APIServer must fail closed")
	}
}

func TestHookPrepareBootstrapAllowsUnadoptedAPIServerNotFound(t *testing.T) {
	hook := NewHook("global-kcp", "cluster-uid")
	cluster := &clusterv1.Cluster{}
	binding, _, err := hook.PrepareBootstrap(context.Background(), cluster, &controlplanev1.KubeadmControlPlane{}, &fakeRuntimeClient{apiErr: apierrors.NewNotFound(schema.GroupResource{Group: "config.alauda.io", Resource: "apiservers"}, "cluster")})
	if err != nil || binding == nil || binding.Phase != PhaseInitUnadopted {
		t.Fatalf("unadopted APIServer absence must use init default: binding=%#v err=%v", binding, err)
	}
}

func TestHookRenewBootstrapRefreshesWaitingLease(t *testing.T) {
	now := time.Now()
	lease, err := coord.PrepareAcquire(nil, coord.ActiveOperation{OperationID: "op", HolderIdentity: "global-kcp", OwnerKind: coord.OwnerGlobalKCP, Phase: coord.PhaseBootstrap}, 300, now)
	if err != nil {
		t.Fatal(err)
	}
	oldRenew := lease.Spec.RenewTime.Time
	wrc := &fakeRuntimeClient{lease: lease}
	hook := &hook{holderIdentity: "global-kcp", leaseTTL: 300, now: func() time.Time { return now.Add(time.Second) }}
	binding := &LockBinding{Operation: coord.ActiveOperation{OperationID: "op", Epoch: *lease.Spec.LeaseTransitions}}
	if err := hook.RenewBootstrap(context.Background(), binding, wrc); err != nil {
		t.Fatal(err)
	}
	if !wrc.lease.Spec.RenewTime.Time.After(oldRenew) {
		t.Fatal("RenewBootstrap did not refresh Lease renewTime")
	}
}
func TestHookPrepareBootstrapFailsClosedWhenAdoptedRevisionIsMissing(t *testing.T) {
	wrc := &fakeRuntimeClient{apiServer: &configv1.APIServer{Status: configv1.APIServerStatus{EffectiveRevision: "missing"}}}
	hook := NewHook("global-kcp", "cluster-uid")
	cluster := &clusterv1.Cluster{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{cpv1alpha1.AnnotationRuntimeManaged: "true"}}}
	_, result, err := hook.PrepareBootstrap(context.Background(), cluster, &controlplanev1.KubeadmControlPlane{}, wrc)
	if err == nil || !result.Requeue {
		t.Fatalf("got result=%#v err=%v, want a requeueable fail-closed error", result, err)
	}
}

type fakeRuntimeClient struct {
	apiServer *configv1.APIServer
	apiErr    error
	stateErr  error
	lease     *coordinationv1.Lease
}

func (f *fakeRuntimeClient) GetAPIServer(context.Context) (*configv1.APIServer, error) {
	return f.apiServer, f.apiErr
}
func (f *fakeRuntimeClient) GetRevision(context.Context, string) (*cpv1alpha1.ControlPlaneRevision, error) {
	return nil, nil
}
func (f *fakeRuntimeClient) GetMaterialSecretMeta(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (f *fakeRuntimeClient) GetLockLease(context.Context) (*coordinationv1.Lease, error) {
	return f.lease, nil
}
func (f *fakeRuntimeClient) CreateOrUpdateLockLease(_ context.Context, lease *coordinationv1.Lease) (*coordinationv1.Lease, error) {
	f.lease = lease
	return lease, nil
}
func (f *fakeRuntimeClient) GetClusterState(context.Context) (coord.ClusterState, error) {
	return coord.ClusterState{}, f.stateErr
}
func (f *fakeRuntimeClient) GetNode(context.Context, string) (*corev1.Node, error) { return nil, nil }
func (f *fakeRuntimeClient) DeleteBootstrapIdentity(context.Context, string) error { return nil }

var _ client.Object = &bootstrapv1.KubeadmConfig{}
var _ = metav1.NamespaceSystem
