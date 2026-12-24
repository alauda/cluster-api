package runtime

import (
	"fmt"
	"strconv"

	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
)

const (
	AnnBootstrapOperationID  = "controlplane.alauda.io/bootstrap-operation-id"
	AnnBootstrapEpoch        = "controlplane.alauda.io/bootstrap-epoch"
	AnnBootstrapRevisionName = "controlplane.alauda.io/bootstrap-revision-name"
	AnnBootstrapRevisionUID  = "controlplane.alauda.io/bootstrap-revision-uid"
	AnnBootstrapRevisionHash = "controlplane.alauda.io/bootstrap-revision-hash"
	AnnBootstrapPhase        = "controlplane.alauda.io/bootstrap-phase"
)

func InitBindingPhase(config *bootstrapv1.KubeadmConfig) (string, error) {
	if config == nil {
		return "", fmt.Errorf("kubeadm config must not be nil")
	}
	phase := config.GetAnnotations()[AnnBootstrapPhase]
	if phase != "" && phase != "InitUnadopted" {
		return phase, fmt.Errorf("unexpected init bootstrap phase %q", phase)
	}
	return phase, nil
}

func ReadLockBinding(config *bootstrapv1.KubeadmConfig) (LockBinding, bool, error) {
	if config == nil || len(config.GetAnnotations()) == 0 {
		return LockBinding{}, false, nil
	}
	a := config.GetAnnotations()
	if a[AnnBootstrapOperationID] == "" {
		return LockBinding{}, false, nil
	}
	epoch, err := strconv.ParseInt(a[AnnBootstrapEpoch], 10, 32)
	if err != nil || epoch < 1 {
		return LockBinding{}, false, fmt.Errorf("invalid bootstrap epoch %q", a[AnnBootstrapEpoch])
	}
	for _, key := range []string{AnnBootstrapRevisionName, AnnBootstrapRevisionUID, AnnBootstrapRevisionHash} {
		if a[key] == "" {
			return LockBinding{}, false, fmt.Errorf("missing %s", key)
		}
	}
	return LockBinding{OperationID: a[AnnBootstrapOperationID], Epoch: int32(epoch), RevisionName: a[AnnBootstrapRevisionName], RevisionUID: a[AnnBootstrapRevisionUID], RevisionHash: a[AnnBootstrapRevisionHash]}, true, nil
}

var _ = cpv1alpha1.ControlPlaneRevision{}
