package controllers

import (
	"context"
	"time"

	"github.com/blang/semver/v4"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/controlplane/kubeadm/internal"
	runtimelib "sigs.k8s.io/cluster-api/controlplane/kubeadm/internal/runtime"
)

func (r *KubeadmControlPlaneReconciler) prepareRuntimeBootstrap(ctx context.Context, controlPlane *internal.ControlPlane) (*runtimelib.LockBinding, ctrl.Result, error) {
	if r.RuntimeHook == nil || r.ClusterCache == nil {
		return nil, ctrl.Result{}, nil
	}
	wrc := runtimelib.NewClusterCacheRuntimeClient(r.ClusterCache, client.ObjectKeyFromObject(controlPlane.Cluster))
	return r.RuntimeHook.PrepareBootstrap(ctx, controlPlane.Cluster, controlPlane.KCP, wrc)
}

func (r *KubeadmControlPlaneReconciler) reconcileRuntimeAdoption(ctx context.Context, cluster *clusterv1.Cluster) error {
	if r.RuntimeHook == nil || r.ClusterCache == nil {
		return nil
	}
	if cluster.GetAnnotations()[cpv1alpha1.AnnotationRuntimeManaged] == "true" {
		return nil
	}
	wrc := runtimelib.NewClusterCacheRuntimeClient(r.ClusterCache, client.ObjectKeyFromObject(cluster))
	before := cluster.DeepCopy()
	adopted, err := r.RuntimeHook.ReconcileAdoption(ctx, cluster, wrc)
	if err != nil || !adopted {
		return err
	}
	return r.Client.Patch(ctx, cluster, client.MergeFrom(before))
}

func (r *KubeadmControlPlaneReconciler) syncUnadoptedRuntimeArgs(ctx context.Context, controlPlane *internal.ControlPlane, binding *runtimelib.LockBinding) error {
	if binding == nil || binding.Phase == runtimelib.PhaseAdoptedManaged {
		return nil
	}
	workloadCluster, err := controlPlane.GetWorkloadCluster(ctx)
	if err != nil {
		return err
	}
	hasConfig, err := workloadCluster.HasKubeadmConfig(ctx)
	if err != nil || !hasConfig {
		return err
	}
	version, err := semver.ParseTolerant(controlPlane.KCP.Spec.Version)
	if err != nil {
		return err
	}
	return workloadCluster.UpdateClusterConfigurationE(ctx, version,
		workloadCluster.UpdateAPIServerInKubeadmConfigMapWithManagedArgs(controlPlane.KCP.Spec.KubeadmConfigSpec.ClusterConfiguration.APIServer, binding.ManagedArgs))
}

func (r *KubeadmControlPlaneReconciler) syncLockedManagedArgs(ctx context.Context, controlPlane *internal.ControlPlane, binding *runtimelib.LockBinding) error {
	if binding == nil || binding.Phase != runtimelib.PhaseAdoptedManaged {
		return nil
	}
	workloadCluster, err := controlPlane.GetWorkloadCluster(ctx)
	if err != nil {
		return err
	}
	version, err := semver.ParseTolerant(controlPlane.KCP.Spec.Version)
	if err != nil {
		return err
	}
	if err := workloadCluster.UpdateClusterConfigurationE(ctx, version, workloadCluster.UpdateAPIServerInKubeadmConfigMapWithManagedArgs(controlPlane.KCP.Spec.KubeadmConfigSpec.ClusterConfiguration.APIServer, binding.ManagedArgs)); err != nil {
		return err
	}
	return workloadCluster.VerifyManagedAPIServerArgs(ctx, binding.ManagedArgs)
}

func (r *KubeadmControlPlaneReconciler) releaseRuntimeBootstrap(ctx context.Context, controlPlane *internal.ControlPlane, binding *runtimelib.LockBinding) error {
	if binding == nil || binding.Phase != runtimelib.PhaseAdoptedManaged || r.RuntimeHook == nil || r.ClusterCache == nil {
		return nil
	}
	wrc := runtimelib.NewClusterCacheRuntimeClient(r.ClusterCache, client.ObjectKeyFromObject(controlPlane.Cluster))
	lease, err := wrc.GetLockLease(ctx)
	if err != nil || lease == nil {
		return err
	}
	active, _, err := coord.InspectLease(lease, time.Now())
	if err != nil || active.OperationID != binding.Operation.OperationID || active.Epoch != binding.Operation.Epoch || active.OwnerKind != coord.OwnerGlobalKCP || active.Phase == coord.PhaseIdle {
		return err
	}
	updated, err := coord.PrepareRelease(lease, active.HolderIdentity, active.OperationID, active.Epoch, time.Now())
	if err != nil {
		return err
	}
	_, err = wrc.CreateOrUpdateLockLease(ctx, updated)
	return err
}

func (r *KubeadmControlPlaneReconciler) reconcileRuntimeVerification(ctx context.Context, controlPlane *internal.ControlPlane) (ctrl.Result, error) {
	if r.RuntimeHook == nil || r.ClusterCache == nil {
		return ctrl.Result{}, nil
	}
	wrc := runtimelib.NewClusterCacheRuntimeClient(r.ClusterCache, client.ObjectKeyFromObject(controlPlane.Cluster))
	for _, machine := range controlPlane.Machines {
		if machine.Spec.Bootstrap.ConfigRef.Name == "" {
			continue
		}
		config := &bootstrapv1.KubeadmConfig{}
		if err := r.Client.Get(ctx, client.ObjectKey{Namespace: machine.Namespace, Name: machine.Spec.Bootstrap.ConfigRef.Name}, config); err != nil {
			if apierrors.IsNotFound(err) {
				continue
			}
			return ctrl.Result{}, err
		}
		binding, present, err := runtimelib.ReadLockBinding(config)
		if err != nil || !present || binding.Phase != runtimelib.PhaseAdoptedManaged {
			if err != nil {
				return ctrl.Result{}, err
			}
			continue
		}
		lease, err := wrc.GetLockLease(ctx)
		if err != nil {
			return ctrl.Result{}, err
		}
		if lease == nil {
			continue
		}
		active, expired, err := coord.InspectLease(lease, time.Now())
		if err != nil {
			return ctrl.Result{}, err
		}
		if expired || active.Phase == coord.PhaseIdle || active.OperationID != binding.Operation.OperationID || active.Epoch != binding.Operation.Epoch {
			continue
		}
		if machine.Status.NodeRef.Name == "" {
			if err := r.RuntimeHook.RenewBootstrap(ctx, &binding, wrc); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: 100 * time.Second}, nil
		}
		node, err := wrc.GetNode(ctx, machine.Status.NodeRef.Name)
		if err != nil {
			return ctrl.Result{}, err
		}
		if node == nil || node.UID == "" {
			return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
		}
		if err := r.RuntimeHook.BindMachine(ctx, &binding, string(machine.UID), string(node.UID), wrc); err != nil {
			return ctrl.Result{}, err
		}
		done, result, err := r.RuntimeHook.CheckVerificationAndRelease(ctx, controlPlane.Cluster, binding.Operation, machine, string(node.UID), wrc)
		if err != nil {
			return ctrl.Result{}, err
		}
		if !done {
			if result.IsZero() {
				result = ctrl.Result{RequeueAfter: 5 * time.Second}
			}
			return result, nil
		}
	}
	return ctrl.Result{}, nil
}
