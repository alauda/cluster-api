/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1beta1

import (
	"errors"
	"testing"

	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	controlplanev1 "sigs.k8s.io/cluster-api/api/controlplane/kubeadm/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

func TestKubeadmControlPlaneConvertToInfersAPIGroupFromKind(t *testing.T) {
	old := apiGroupGetter
	t.Cleanup(func() { SetAPIGroupGetter(old) })

	tests := []struct {
		name             string
		getter           func(kind string) (string, error)
		ref              corev1.ObjectReference
		expectedAPIGroup string
	}{
		{
			name:             "apiVersion is set: apiGroup comes from apiVersion",
			getter:           func(string) (string, error) { return "", errors.New("must not be called") },
			ref:              corev1.ObjectReference{APIVersion: "infrastructure.example.com/v1beta1", Kind: "DockerMachineTemplate", Name: "tmpl"},
			expectedAPIGroup: "infrastructure.example.com",
		},
		{
			name: "apiVersion is empty: apiGroup is inferred from kind",
			getter: func(kind string) (string, error) {
				if kind == "DockerMachineTemplate" {
					return "infrastructure.cluster.x-k8s.io", nil
				}
				return "", errors.New("unknown kind")
			},
			ref:              corev1.ObjectReference{Kind: "DockerMachineTemplate", Name: "tmpl"},
			expectedAPIGroup: "infrastructure.cluster.x-k8s.io",
		},
		{
			name:             "apiVersion is empty and apiGroup cannot be inferred: apiGroup stays empty and conversion does not fail",
			getter:           func(string) (string, error) { return "", errors.New("unknown kind") },
			ref:              corev1.ObjectReference{Kind: "DockerMachineTemplate", Name: "tmpl"},
			expectedAPIGroup: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			SetAPIGroupGetter(tt.getter)

			src := &KubeadmControlPlane{
				ObjectMeta: metav1.ObjectMeta{Name: "kcp", Namespace: "default"},
				Spec: KubeadmControlPlaneSpec{
					Version:         "v1.37.3",
					MachineTemplate: KubeadmControlPlaneMachineTemplate{InfrastructureRef: tt.ref},
				},
			}
			dst := &controlplanev1.KubeadmControlPlane{}
			g.Expect(src.ConvertTo(dst)).To(Succeed())
			g.Expect(dst.Spec.MachineTemplate.Spec.InfrastructureRef).To(Equal(clusterv1.ContractVersionedObjectReference{
				APIGroup: tt.expectedAPIGroup,
				Kind:     tt.ref.Kind,
				Name:     tt.ref.Name,
			}))
		})
	}
}
