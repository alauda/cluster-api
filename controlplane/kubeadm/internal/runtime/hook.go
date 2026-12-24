package runtime

import (
	"context"
	"fmt"
	"time"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	configv1 "code.alauda.io/acp/library/platform-apis/config/v1"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	controlplanev1 "sigs.k8s.io/cluster-api/api/controlplane/kubeadm/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/controllers/clustercache"
	ctrl "sigs.k8s.io/controller-runtime"
)

type Hook interface {
	ReconcileAdoption(ctx context.Context, cluster *clusterv1.Cluster, wrc WorkloadRuntimeClient) (adopted bool, err error)
	PrepareBootstrap(ctx context.Context, cluster *clusterv1.Cluster, kcp *controlplanev1.KubeadmControlPlane, wrc WorkloadRuntimeClient) (*LockBinding, ctrl.Result, error)
	BindMachine(ctx context.Context, binding *LockBinding, machineUID, nodeUID string, wrc WorkloadRuntimeClient) error
	RenewBootstrap(ctx context.Context, binding *LockBinding, wrc WorkloadRuntimeClient) error
	CheckVerificationAndRelease(ctx context.Context, cluster *clusterv1.Cluster, op coord.ActiveOperation, machine *clusterv1.Machine, nodeUID string, wrc WorkloadRuntimeClient) (done bool, res ctrl.Result, err error)
}

type hook struct {
	holderIdentity string
	clusterUID     string
	leaseTTL       int32
	now            func() time.Time
}

func NewHook(holderIdentity, clusterUID string) Hook {
	return &hook{holderIdentity: holderIdentity, clusterUID: clusterUID, leaseTTL: 300, now: time.Now}
}

func (h *hook) ReconcileAdoption(ctx context.Context, cluster *clusterv1.Cluster, wrc WorkloadRuntimeClient) (bool, error) {
	if cluster == nil || wrc == nil {
		return false, fmt.Errorf("cluster and workload runtime client are required")
	}
	state, err := wrc.GetClusterState(ctx)
	if apierrors.IsNotFound(err) || errors.Is(err, clustercache.ErrClusterNotConnected) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if state.Adoption.OperatorConfirmedAt == nil {
		return false, nil
	}
	if cluster.Annotations == nil {
		cluster.Annotations = map[string]string{}
	}
	cluster.Annotations[cpv1alpha1.AnnotationRuntimeManaged] = "true"
	return true, nil
}

func (h *hook) PrepareBootstrap(ctx context.Context, cluster *clusterv1.Cluster, kcp *controlplanev1.KubeadmControlPlane, wrc WorkloadRuntimeClient) (*LockBinding, ctrl.Result, error) {
	if cluster == nil || kcp == nil || wrc == nil {
		return nil, ctrl.Result{}, fmt.Errorf("cluster, KubeadmControlPlane, and workload runtime client are required")
	}
	adopted := cluster.GetAnnotations()[cpv1alpha1.AnnotationRuntimeManaged] == "true"
	apiServer, err := wrc.GetAPIServer(ctx)
	if !adopted && (apierrors.IsNotFound(err) || errors.Is(err, clustercache.ErrClusterNotConnected)) {
		apiServer = nil
	} else if err != nil {
		return nil, ctrl.Result{}, errors.Wrap(err, "read workload APIServer")
	}
	if !adopted {
		var spec *configv1.APIServerSpec
		if apiServer != nil {
			spec = &apiServer.Spec
		}
		args, renderErr := RenderDefaultManagedArgs(spec)
		if renderErr != nil {
			return nil, ctrl.Result{}, errors.Wrap(renderErr, "render release-line default TLS")
		}
		phase := PhaseScaleUnadopted
		if kcp.Status.Initialization.ControlPlaneInitialized == nil || !*kcp.Status.Initialization.ControlPlaneInitialized {
			phase = PhaseInitUnadopted
		}
		return &LockBinding{Phase: phase, ManagedArgs: args}, ctrl.Result{}, nil
	}
	if err != nil {
		return nil, ctrl.Result{}, errors.Wrap(err, "read workload APIServer")
	}
	if apiServer == nil {
		return nil, ctrl.Result{}, errors.New("adopted workload cluster returned an empty APIServer; refusing default fallback")
	}

	if apiServer.Status.EffectiveRevision == "" {
		return nil, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, errors.New("adopted workload cluster has no effectiveRevision; refusing default fallback")
	}
	revision, err := wrc.GetRevision(ctx, apiServer.Status.EffectiveRevision)
	if err != nil {
		return nil, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, errors.Wrap(err, "read effective ControlPlaneRevision")
	}
	if revision == nil {
		return nil, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, fmt.Errorf("effective ControlPlaneRevision %q is missing; refusing default fallback", apiServer.Status.EffectiveRevision)
	}
	if revision.Spec.ClusterUID != "" && revision.Spec.ClusterUID != string(cluster.UID) {
		return nil, ctrl.Result{}, fmt.Errorf("ControlPlaneRevision %s belongs to cluster UID %q, want %q", revision.Name, revision.Spec.ClusterUID, cluster.UID)
	}
	if revision.Spec.Source.UID != "" && revision.Spec.Source.UID != string(apiServer.UID) {
		return nil, ctrl.Result{}, fmt.Errorf("ControlPlaneRevision %s belongs to APIServer UID %q, want %q", revision.Name, revision.Spec.Source.UID, apiServer.UID)
	}
	if ref := revision.Spec.APIServer.MaterialRef; ref != nil {
		uid, exists, err := wrc.GetMaterialSecretMeta(ctx, ref.Name)
		if err != nil {
			return nil, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, err
		}
		if !exists || uid != ref.UID {
			return nil, ctrl.Result{}, fmt.Errorf("material Secret %s is missing or has UID %q, want %q", ref.Name, uid, ref.UID)
		}
	}

	now := h.now()
	lease, err := wrc.GetLockLease(ctx)
	if err != nil {
		return nil, ctrl.Result{}, err
	}
	if lease != nil {
		active, expired, err := coord.InspectLease(lease, now)
		if err != nil {
			return nil, ctrl.Result{}, err
		}
		if expired && active.Phase != coord.PhaseIdle {
			return nil, ctrl.Result{}, fmt.Errorf("OperationUnknown: active workload lock %q expired", active.OperationID)
		}
		if active.Phase != coord.PhaseIdle || active.HolderIdentity != "" {
			if active.OwnerKind == coord.OwnerOperator || active.HolderIdentity != h.holderIdentity {
				return nil, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, nil
			}
			if active.OperationID != "" && active.TargetRevision == revision.Name && active.OwnerKind == coord.OwnerGlobalKCP && active.HolderIdentity == h.holderIdentity {
				binding := &LockBinding{Phase: PhaseAdoptedManaged, Operation: active, Revision: revision, ManagedArgs: revision.Spec.APIServer.ManagedArgs}
				if err := h.RenewBootstrap(ctx, binding, wrc); err != nil {
					return nil, ctrl.Result{}, err
				}
				if active.MachineUID == "" {
					return binding, ctrl.Result{}, nil
				}
				return binding, ctrl.Result{RequeueAfter: time.Duration(h.leaseTTL) * time.Second / 3}, nil
			}
		}
	}

	op := coord.ActiveOperation{
		OperationID:    uuid.NewString(),
		HolderIdentity: h.holderIdentity,
		OwnerKind:      coord.OwnerGlobalKCP,
		Phase:          coord.PhaseBootstrap,
		ClusterUID:     string(cluster.UID),
		TargetRevision: revision.Name,
		RevisionUID:    string(revision.UID),
		RevisionHash:   revision.Spec.Digest.Hash,
	}
	if ref := revision.Spec.APIServer.MaterialRef; ref != nil {
		op.MaterialUID = ref.UID
	}
	updated, err := coord.PrepareAcquire(lease, op, h.leaseTTL, now)
	if err != nil {
		if errors.Is(err, coord.ErrLockBusy) {
			return nil, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, nil
		}
		return nil, ctrl.Result{}, err
	}
	updated, err = wrc.CreateOrUpdateLockLease(ctx, updated)
	if err != nil {
		return nil, ctrl.Result{}, err
	}
	acquired, _, err := coord.InspectLease(updated, now)
	if err != nil {
		return nil, ctrl.Result{}, err
	}
	return &LockBinding{Phase: PhaseAdoptedManaged, Operation: acquired, Revision: revision, ManagedArgs: revision.Spec.APIServer.ManagedArgs}, ctrl.Result{}, nil
}

func (h *hook) RenewBootstrap(ctx context.Context, binding *LockBinding, wrc WorkloadRuntimeClient) error {
	if binding == nil || wrc == nil {
		return fmt.Errorf("binding and workload runtime client are required")
	}
	lease, err := wrc.GetLockLease(ctx)
	if err != nil || lease == nil {
		return err
	}
	active, expired, err := coord.InspectLease(lease, h.now())
	if err != nil {
		return err
	}
	if expired || active.OwnerKind != coord.OwnerGlobalKCP || active.HolderIdentity != h.holderIdentity || active.OperationID != binding.Operation.OperationID || active.Epoch != binding.Operation.Epoch {
		return coord.ErrLockLost
	}
	updated, err := coord.PrepareRenew(lease, h.holderIdentity, binding.Operation.OperationID, binding.Operation.Epoch, nil, h.now())
	if err != nil {
		return err
	}
	_, err = wrc.CreateOrUpdateLockLease(ctx, updated)
	return err
}

func (h *hook) BindMachine(ctx context.Context, binding *LockBinding, machineUID, nodeUID string, wrc WorkloadRuntimeClient) error {
	if binding == nil || wrc == nil {
		return fmt.Errorf("binding and workload runtime client are required")
	}
	lease, err := wrc.GetLockLease(ctx)
	if err != nil {
		return err
	}
	active, expired, err := coord.InspectLease(lease, h.now())
	if err != nil {
		return err
	}
	if expired || active.Phase == coord.PhaseIdle || active.OperationID != binding.Operation.OperationID || active.Epoch != binding.Operation.Epoch {
		return coord.ErrLockLost
	}
	if active.MachineUID != "" && active.MachineUID != machineUID {
		return fmt.Errorf("control-plane Lease is already bound to Machine %q", active.MachineUID)
	}
	updated, err := coord.PrepareRenew(lease, h.holderIdentity, binding.Operation.OperationID, binding.Operation.Epoch, func(op *coord.ActiveOperation) {
		op.MachineUID = machineUID
		op.NodeUID = nodeUID
		op.Phase = coord.PhaseVerifying
	}, h.now())
	if err != nil {
		return err
	}
	_, err = wrc.CreateOrUpdateLockLease(ctx, updated)
	return err
}

func (h *hook) CheckVerificationAndRelease(ctx context.Context, cluster *clusterv1.Cluster, op coord.ActiveOperation, machine *clusterv1.Machine, nodeUID string, wrc WorkloadRuntimeClient) (bool, ctrl.Result, error) {
	if wrc == nil || machine == nil {
		return false, ctrl.Result{}, fmt.Errorf("workload runtime client and machine are required")
	}
	state, err := wrc.GetClusterState(ctx)
	if err != nil {
		return false, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, err
	}
	if state.LastVerification == nil {
		return false, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, nil
	}
	if nodeUID == "" {
		return false, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, fmt.Errorf("workload Node UID is required before verification")
	}
	if err := coord.MatchesBootstrapVerification(state.LastVerification, op, nodeUID); err != nil {
		if state.LastVerification.Result != "Verified" {
			return false, ctrl.Result{Requeue: true, RequeueAfter: 5 * time.Second}, nil
		}
		return false, ctrl.Result{}, err
	}
	if err := wrc.DeleteBootstrapIdentity(ctx, machine.Name); err != nil {
		return false, ctrl.Result{}, err
	}
	lease, err := wrc.GetLockLease(ctx)
	if err != nil {
		return false, ctrl.Result{}, err
	}
	updated, err := coord.PrepareRelease(lease, h.holderIdentity, op.OperationID, op.Epoch, h.now())
	if err != nil {
		return false, ctrl.Result{}, err
	}
	if _, err := wrc.CreateOrUpdateLockLease(ctx, updated); err != nil {
		return false, ctrl.Result{}, err
	}
	return true, ctrl.Result{}, nil
}

var _ Hook = (*hook)(nil)
