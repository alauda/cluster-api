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

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

func setTestAPIGroupGetter(t *testing.T, f func(kind string) (string, error)) {
	t.Helper()
	old := apiGroupGetter
	SetAPIGroupGetter(f)
	t.Cleanup(func() { SetAPIGroupGetter(old) })
}

func TestConvertToContractVersionedObjectReferenceInfersAPIGroup(t *testing.T) {
	getterCalls := 0
	inferringGetter := func(kind string) (string, error) {
		getterCalls++
		if kind == "DockerCluster" {
			return "infrastructure.cluster.x-k8s.io", nil
		}
		return "", errors.New("unknown kind")
	}

	tests := []struct {
		name             string
		ref              corev1.ObjectReference
		expectedAPIGroup string
		expectGetterCall bool
	}{
		{
			name:             "apiVersion is set: apiGroup comes from apiVersion",
			ref:              corev1.ObjectReference{APIVersion: "infrastructure.example.com/v1beta1", Kind: "DockerCluster", Name: "foo"},
			expectedAPIGroup: "infrastructure.example.com",
		},
		{
			name:             "apiVersion is empty: apiGroup is inferred from kind",
			ref:              corev1.ObjectReference{Kind: "DockerCluster", Name: "foo"},
			expectedAPIGroup: "infrastructure.cluster.x-k8s.io",
			expectGetterCall: true,
		},
		{
			name:             "apiVersion is empty and apiGroup cannot be inferred: apiGroup stays empty and conversion does not fail",
			ref:              corev1.ObjectReference{Kind: "UnknownKind", Name: "foo"},
			expectedAPIGroup: "",
			expectGetterCall: true,
		},
		{
			name:             "apiVersion and kind are empty: getter is not called",
			ref:              corev1.ObjectReference{Name: "foo"},
			expectedAPIGroup: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			getterCalls = 0
			setTestAPIGroupGetter(t, inferringGetter)

			got, err := convertToContractVersionedObjectReference(&tt.ref)
			g.Expect(err).ToNot(HaveOccurred())
			g.Expect(got).To(Equal(clusterv1.ContractVersionedObjectReference{
				APIGroup: tt.expectedAPIGroup,
				Kind:     tt.ref.Kind,
				Name:     tt.ref.Name,
			}))
			g.Expect(getterCalls > 0).To(Equal(tt.expectGetterCall))
		})
	}
}

func TestClusterConvertToInfersAPIGroupFromKind(t *testing.T) {
	g := NewWithT(t)
	setTestAPIGroupGetter(t, func(kind string) (string, error) {
		switch kind {
		case "DockerCluster":
			return "infrastructure.cluster.x-k8s.io", nil
		case "KubeadmControlPlane":
			return "controlplane.cluster.x-k8s.io", nil
		}
		return "", errors.New("unknown kind")
	})

	src := &Cluster{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster-1", Namespace: "default"},
		Spec: ClusterSpec{
			InfrastructureRef: &corev1.ObjectReference{Kind: "DockerCluster", Name: "infra-1"},
			ControlPlaneRef:   &corev1.ObjectReference{Kind: "KubeadmControlPlane", Name: "cp-1"},
		},
	}
	dst := &clusterv1.Cluster{}
	g.Expect(src.ConvertTo(dst)).To(Succeed())

	g.Expect(dst.Spec.InfrastructureRef).To(Equal(clusterv1.ContractVersionedObjectReference{
		APIGroup: "infrastructure.cluster.x-k8s.io", Kind: "DockerCluster", Name: "infra-1",
	}))
	g.Expect(dst.Spec.ControlPlaneRef).To(Equal(clusterv1.ContractVersionedObjectReference{
		APIGroup: "controlplane.cluster.x-k8s.io", Kind: "KubeadmControlPlane", Name: "cp-1",
	}))
}

func TestMachineConvertToInfersAPIGroupFromKind(t *testing.T) {
	g := NewWithT(t)
	setTestAPIGroupGetter(t, func(kind string) (string, error) {
		switch kind {
		case "DockerMachine":
			return "infrastructure.cluster.x-k8s.io", nil
		case "KubeadmConfig":
			return "bootstrap.cluster.x-k8s.io", nil
		}
		return "", errors.New("unknown kind")
	})

	src := &Machine{
		ObjectMeta: metav1.ObjectMeta{Name: "machine-1", Namespace: "default"},
		Spec: MachineSpec{
			ClusterName:       "cluster-1",
			InfrastructureRef: corev1.ObjectReference{Kind: "DockerMachine", Name: "infra-1"},
			Bootstrap: Bootstrap{
				ConfigRef: &corev1.ObjectReference{Kind: "KubeadmConfig", Name: "bootstrap-1"},
			},
		},
	}
	dst := &clusterv1.Machine{}
	g.Expect(src.ConvertTo(dst)).To(Succeed())

	g.Expect(dst.Spec.InfrastructureRef).To(Equal(clusterv1.ContractVersionedObjectReference{
		APIGroup: "infrastructure.cluster.x-k8s.io", Kind: "DockerMachine", Name: "infra-1",
	}))
	g.Expect(dst.Spec.Bootstrap.ConfigRef).To(Equal(clusterv1.ContractVersionedObjectReference{
		APIGroup: "bootstrap.cluster.x-k8s.io", Kind: "KubeadmConfig", Name: "bootstrap-1",
	}))
}
