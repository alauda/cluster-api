package controllers

import (
	"context"
	"fmt"
	"time"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	kubeadmlib "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/kubeadm"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
	runtimelib "sigs.k8s.io/cluster-api/bootstrap/kubeadm/internal/runtime"
	kubeadmtypes "sigs.k8s.io/cluster-api/bootstrap/kubeadm/types"
	"sigs.k8s.io/cluster-api/util"
)

func (r *KubeadmConfigReconciler) prepareRuntimeMaterialInjection(ctx context.Context, scope *Scope, clusterCA []byte, joinConfig *bootstrapv1.JoinConfiguration) (*runtimelib.InjectedBootstrap, error) {
	binding, present, err := runtimelib.ReadLockBinding(scope.Config)
	if err != nil || !present {
		return nil, err
	}
	if r.ClusterCache == nil {
		return nil, fmt.Errorf("ClusterCache is required for managed control-plane bootstrap")
	}
	remoteClient, err := r.ClusterCache.GetClient(ctx, util.ObjectKey(scope.Cluster))
	if err != nil {
		return nil, err
	}
	revision := &cpv1alpha1.ControlPlaneRevision{}
	if err := remoteClient.Get(ctx, client.ObjectKey{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: binding.RevisionName}, revision); err != nil {
		return nil, err
	}
	lease := &coordinationv1.Lease{}
	if err := remoteClient.Get(ctx, client.ObjectKey{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: coord.LockLeaseName}, lease); err != nil {
		return nil, err
	}
	op, expired, err := coord.InspectLease(lease, time.Now())
	if err != nil {
		return nil, err
	}
	if expired || op.OwnerKind != coord.OwnerGlobalKCP || (op.Phase != coord.PhaseBootstrap && op.Phase != coord.PhaseVerifying) {
		return nil, fmt.Errorf("control-plane Lease is expired or not an active Global KCP bootstrap operation")
	}
	var configMap corev1.ConfigMap
	if err := remoteClient.Get(ctx, client.ObjectKey{Namespace: metav1.NamespaceSystem, Name: "kubeadm-config"}, &configMap); err != nil {
		return nil, err
	}
	current, _, err := kubeadmtypes.UnmarshalClusterConfiguration(configMap.Data["ClusterConfiguration"])
	if err != nil {
		return nil, err
	}
	actualArgs := make([]kubeadmlib.Arg, 0, len(current.APIServer.ExtraArgs))
	for _, arg := range current.APIServer.ExtraArgs {
		actualArgs = append(actualArgs, kubeadmlib.Arg{Name: arg.Name, Value: ptr.Deref(arg.Value, "")})
	}
	materialUID := ""
	if revision.Spec.APIServer.MaterialRef != nil {
		materialUID = revision.Spec.APIServer.MaterialRef.UID
	}
	binding.MaterialUID = materialUID
	binding.ClusterUID = string(scope.Cluster.UID)
	binding.OwnerKind = op.OwnerKind
	binding.Phase = op.Phase
	if err := runtimelib.ValidateLockBinding(binding, &op, revision, actualArgs); err != nil {
		return nil, err
	}
	if revision.Spec.APIServer.MaterialRef == nil {
		return nil, nil
	}
	if joinConfig == nil {
		return nil, fmt.Errorf("join configuration is required for managed control-plane bootstrap")
	}
	endpoint := joinConfig.Discovery.BootstrapToken.APIServerEndpoint
	if endpoint == "" {
		return nil, fmt.Errorf("managed control-plane bootstrap requires a routable API server endpoint")
	}
	machineName := scope.ConfigOwner.GetName()
	manager := &runtimelib.CredentialManager{
		Client:       remoteClient,
		Namespace:    cpv1alpha1.ControlPlaneNamespace,
		TokenTTL:     r.ControlPlaneMaterialTokenTTL,
		APIServerURL: endpoint,
		ClusterCA:    clusterCA,
		RoleName:     revision.Spec.APIServer.MaterialRef.Name + "-reader",
	}
	issued, err := manager.Issue(ctx, machineName, revision.Spec.APIServer.MaterialRef)
	if err != nil {
		return nil, err
	}
	injected, err := runtimelib.BuildMaterialInjection(revision.Spec.APIServer.MaterialRef, revision.Spec.APIServer.Files, machineName)
	if err != nil {
		_ = manager.Delete(ctx, machineName)
		return nil, err
	}
	injected.Files = append(injected.Files, issued.Kubeconfig)
	injected.Cleanup = func(cleanupCtx context.Context) error { return manager.Delete(cleanupCtx, machineName) }
	return injected, nil
}
