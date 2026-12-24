package runtime

import (
	"context"
	"fmt"

	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
)

type InjectedBootstrap struct {
	Files              []bootstrapv1.File
	PreKubeadmCommands []string
	Cleanup            func(context.Context) error
}

// BuildMaterialInjection creates only the final-render input. It does not mutate the KubeadmConfig spec
// and it returns nil when the revision has no managed material.
func BuildMaterialInjection(materialRef *cpv1alpha1.MaterialSecretRef, files []cpv1alpha1.ManagedFileSpec, _ string) (*InjectedBootstrap, error) {
	if materialRef == nil {
		return nil, nil
	}
	if materialRef.Name == "" || materialRef.UID == "" {
		return nil, fmt.Errorf("material reference name and UID are required")
	}
	script, command, err := RenderFetchScript(FetchSpec{SecretName: materialRef.Name, SecretUID: materialRef.UID, Files: files})
	if err != nil {
		return nil, err
	}
	return &InjectedBootstrap{Files: []bootstrapv1.File{script}, PreKubeadmCommands: []string{command}}, nil
}
