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
	"encoding/json"
	"testing"

	. "github.com/onsi/gomega"

	bootstrapv1beta1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta1"
	controlplanev1 "sigs.k8s.io/cluster-api/api/controlplane/kubeadm/v1beta2"
	clusterv1beta1 "sigs.k8s.io/cluster-api/api/core/v1beta1"
)

func TestConvertToDropsEmptyCollections(t *testing.T) {
	g := NewWithT(t)
	src := &KubeadmControlPlane{Spec: KubeadmControlPlaneSpec{
		MachineTemplate: KubeadmControlPlaneMachineTemplate{
			ObjectMeta: clusterv1beta1.ObjectMeta{Labels: map[string]string{}},
		},
		KubeadmConfigSpec: bootstrapv1beta1.KubeadmConfigSpec{
			ClusterConfiguration: &bootstrapv1beta1.ClusterConfiguration{
				APIServer: bootstrapv1beta1.APIServer{CertSANs: []string{}},
			},
			JoinConfiguration: &bootstrapv1beta1.JoinConfiguration{
				NodeRegistration: bootstrapv1beta1.NodeRegistrationOptions{KubeletExtraArgs: map[string]string{}},
			},
			Files: []bootstrapv1beta1.File{},
		},
	}}
	dst := &controlplanev1.KubeadmControlPlane{}
	g.Expect(src.ConvertTo(dst)).To(Succeed())

	got, err := json.Marshal(dst.Spec.MachineTemplate)
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(string(got)).ToNot(ContainSubstring(`"metadata":{}`))
	got, err = json.Marshal(dst.Spec.KubeadmConfigSpec)
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(string(got)).To(Equal(`{}`))
}
