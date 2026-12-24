package runtime

import (
	"context"
	"reflect"
	"testing"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	configv1 "code.alauda.io/acp/library/platform-apis/config/v1"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
	controlplanev1 "sigs.k8s.io/cluster-api/api/controlplane/kubeadm/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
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
}

func (f *fakeRuntimeClient) GetAPIServer(context.Context) (*configv1.APIServer, error) {
	return f.apiServer, nil
}
func (f *fakeRuntimeClient) GetRevision(context.Context, string) (*cpv1alpha1.ControlPlaneRevision, error) {
	return nil, nil
}
func (f *fakeRuntimeClient) GetMaterialSecretMeta(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (f *fakeRuntimeClient) GetLockLease(context.Context) (*coordinationv1.Lease, error) {
	return nil, nil
}
func (f *fakeRuntimeClient) CreateOrUpdateLockLease(context.Context, *coordinationv1.Lease) (*coordinationv1.Lease, error) {
	return nil, nil
}
func (f *fakeRuntimeClient) GetClusterState(context.Context) (coord.ClusterState, error) {
	return coord.ClusterState{}, nil
}
func (f *fakeRuntimeClient) DeleteBootstrapIdentity(context.Context, string) error { return nil }

var _ client.Object = &bootstrapv1.KubeadmConfig{}
var _ = metav1.NamespaceSystem
