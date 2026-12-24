package runtime

import (
	"fmt"
	"strconv"

	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
)

const (
	AnnBootstrapOperationID  = "controlplane.alauda.io/bootstrap-operation-id"
	AnnBootstrapEpoch        = "controlplane.alauda.io/bootstrap-epoch"
	AnnBootstrapRevisionName = "controlplane.alauda.io/bootstrap-revision-name"
	AnnBootstrapRevisionUID  = "controlplane.alauda.io/bootstrap-revision-uid"
	AnnBootstrapRevisionHash = "controlplane.alauda.io/bootstrap-revision-hash"
	AnnBootstrapPhase        = "controlplane.alauda.io/bootstrap-phase"
)

type BootstrapPhase string

const (
	PhaseInitUnadopted  BootstrapPhase = "InitUnadopted"
	PhaseScaleUnadopted BootstrapPhase = "ScaleUnadopted"
	PhaseAdoptedManaged BootstrapPhase = "AdoptedManaged"
)

type LockBinding struct {
	Phase       BootstrapPhase
	Operation   coord.ActiveOperation
	Revision    *cpv1alpha1.ControlPlaneRevision
	ManagedArgs []cpv1alpha1.ManagedArg
}

// WriteLockBinding writes only non-sensitive metadata onto a freshly created KubeadmConfig.
// The annotation boundary is deliberate: the durable KCP and KubeadmConfig specs remain immutable.
func WriteLockBinding(config *bootstrapv1.KubeadmConfig, binding LockBinding) error {
	if config == nil {
		return fmt.Errorf("kubeadm config must not be nil")
	}
	if binding.Phase == "" {
		return fmt.Errorf("bootstrap phase must not be empty")
	}
	if binding.Phase == PhaseAdoptedManaged {
		if binding.Operation.OperationID == "" || binding.Operation.Epoch < 1 || binding.Operation.TargetRevision == "" || binding.Operation.RevisionUID == "" || binding.Operation.RevisionHash == "" {
			return fmt.Errorf("managed bootstrap binding is incomplete")
		}
	}
	annotations := config.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[AnnBootstrapPhase] = string(binding.Phase)
	if binding.Operation.OperationID != "" {
		annotations[AnnBootstrapOperationID] = binding.Operation.OperationID
		annotations[AnnBootstrapEpoch] = strconv.FormatInt(int64(binding.Operation.Epoch), 10)
		annotations[AnnBootstrapRevisionName] = binding.Operation.TargetRevision
		annotations[AnnBootstrapRevisionUID] = binding.Operation.RevisionUID
		annotations[AnnBootstrapRevisionHash] = binding.Operation.RevisionHash
	} else {
		for _, key := range []string{AnnBootstrapOperationID, AnnBootstrapEpoch, AnnBootstrapRevisionName, AnnBootstrapRevisionUID, AnnBootstrapRevisionHash} {
			delete(annotations, key)
		}
	}
	config.SetAnnotations(annotations)
	return nil
}

func ReadLockBinding(config *bootstrapv1.KubeadmConfig) (LockBinding, bool, error) {
	if config == nil || len(config.GetAnnotations()) == 0 {
		return LockBinding{}, false, nil
	}
	a := config.GetAnnotations()
	phase := BootstrapPhase(a[AnnBootstrapPhase])
	if phase == "" {
		if a[AnnBootstrapOperationID] == "" {
			return LockBinding{}, false, nil
		}
		return LockBinding{}, false, fmt.Errorf("bootstrap operation annotation has no phase")
	}
	if a[AnnBootstrapOperationID] == "" {
		return LockBinding{Phase: phase}, true, nil
	}
	epoch, err := strconv.ParseInt(a[AnnBootstrapEpoch], 10, 32)
	if err != nil || epoch < 1 {
		return LockBinding{}, false, fmt.Errorf("invalid bootstrap epoch %q", a[AnnBootstrapEpoch])
	}
	for _, item := range []struct{ key, value string }{
		{AnnBootstrapRevisionName, a[AnnBootstrapRevisionName]},
		{AnnBootstrapRevisionUID, a[AnnBootstrapRevisionUID]},
		{AnnBootstrapRevisionHash, a[AnnBootstrapRevisionHash]},
	} {
		if item.value == "" {
			return LockBinding{}, false, fmt.Errorf("missing %s", item.key)
		}
	}
	return LockBinding{Phase: phase, Operation: coord.ActiveOperation{
		OperationID: a[AnnBootstrapOperationID], Epoch: int32(epoch), TargetRevision: a[AnnBootstrapRevisionName], RevisionUID: a[AnnBootstrapRevisionUID], RevisionHash: a[AnnBootstrapRevisionHash],
	}}, true, nil
}
