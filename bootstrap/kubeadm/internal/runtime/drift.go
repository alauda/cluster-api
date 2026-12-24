package runtime

import (
	"fmt"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	kubeadmlib "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/kubeadm"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
)

type LockBinding struct {
	OperationID  string
	Epoch        int32
	RevisionName string
	RevisionUID  string
	RevisionHash string
	MaterialUID  string
	ClusterUID   string
	OwnerKind    coord.OwnerKind
	Phase        coord.LockPhase
}

// ValidateLockBinding checks the immutable identity tuple before any TokenRequest is issued.
// A failed check must happen before rendering a Bootstrap Secret; otherwise a delayed join could
// consume materials from a newer operation.
func ValidateLockBinding(binding LockBinding, op *coord.ActiveOperation, revision *cpv1alpha1.ControlPlaneRevision, actualArgs []kubeadmlib.Arg) error {
	if binding.ClusterUID == "" {
		return fmt.Errorf("cluster UID is required")
	}
	checks := []struct{ name, got, want string }{
		{"operationID", op.OperationID, binding.OperationID},
		{"revisionName", op.TargetRevision, binding.RevisionName},
		{"revisionUID", op.RevisionUID, binding.RevisionUID},
		{"revisionHash", op.RevisionHash, binding.RevisionHash},
		{"materialUID", op.MaterialUID, binding.MaterialUID},
		{"clusterUID", op.ClusterUID, binding.ClusterUID},
		{"ownerKind", string(op.OwnerKind), string(binding.OwnerKind)},
	}
	for _, check := range checks {
		if check.got != check.want {
			return fmt.Errorf("lock %s drift: got %q, want %q", check.name, check.got, check.want)
		}
	}
	if op.OwnerKind != coord.OwnerGlobalKCP || (op.Phase != coord.PhaseBootstrap && op.Phase != coord.PhaseVerifying) {
		return fmt.Errorf("lock is not an active Global KCP bootstrap operation")
	}
	if op.Phase != binding.Phase {
		return fmt.Errorf("lock phase drift: got %q, want %q", op.Phase, binding.Phase)
	}
	if op.Epoch != binding.Epoch {
		return fmt.Errorf("lock epoch drift: got %d, want %d", op.Epoch, binding.Epoch)
	}
	if revision == nil {
		return fmt.Errorf("ControlPlaneRevision is required")
	}
	if revision.Name != binding.RevisionName || string(revision.UID) != binding.RevisionUID || revision.Spec.Digest.Hash != binding.RevisionHash {
		return fmt.Errorf("ControlPlaneRevision identity drift")
	}
	ref := revision.Spec.APIServer.MaterialRef
	if (ref == nil) != (binding.MaterialUID == "") || (ref != nil && ref.UID != binding.MaterialUID) {
		return fmt.Errorf("material reference drift")
	}
	{
		if err := kubeadmlib.VerifyMatchesRevision(actualArgs, revision.Spec); err != nil {
			return fmt.Errorf("kubeadm-config managed arguments drift: %w", err)
		}
	}
	return nil
}
