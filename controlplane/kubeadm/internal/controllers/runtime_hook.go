package controllers

import (
	"context"
	"time"

	"github.com/blang/semver/v4"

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
	adopted, err := r.RuntimeHook.ReconcileAdoption(ctx, cluster, wrc)
	if err != nil || !adopted {
		return err
	}
	return r.Client.Update(ctx, cluster)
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
		if machine.Status.NodeRef.Name != "" {
			if err := r.RuntimeHook.BindMachine(ctx, &binding, string(machine.UID), machine.Status.NodeRef.Name, wrc); err != nil {
				return ctrl.Result{}, err
			}
		}
		done, result, err := r.RuntimeHook.CheckVerificationAndRelease(ctx, controlPlane.Cluster, binding.Operation, machine, wrc)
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
