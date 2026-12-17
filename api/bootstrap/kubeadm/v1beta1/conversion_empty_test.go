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
	corev1 "k8s.io/api/core/v1"

	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
	clusterv1beta1 "sigs.k8s.io/cluster-api/api/core/v1beta1"
)

// emptyCollectionsKubeadmConfigSpec has every empty map or list that used to become {} in v1beta2
// and is rejected by the minProperties / minItems validation of the v1beta2 CRDs.
func emptyCollectionsKubeadmConfigSpec() KubeadmConfigSpec {
	return KubeadmConfigSpec{
		ClusterConfiguration: &ClusterConfiguration{
			APIServer: APIServer{
				ControlPlaneComponent: ControlPlaneComponent{ExtraArgs: map[string]string{}, ExtraEnvs: []EnvVar{}},
				CertSANs:              []string{},
			},
			ControllerManager: ControlPlaneComponent{ExtraArgs: map[string]string{}, ExtraEnvs: []EnvVar{}},
			Scheduler:         ControlPlaneComponent{ExtraArgs: map[string]string{}, ExtraEnvs: []EnvVar{}},
			Etcd: Etcd{Local: &LocalEtcd{
				ExtraArgs: map[string]string{}, ExtraEnvs: []EnvVar{}, ServerCertSANs: []string{}, PeerCertSANs: []string{},
			}},
			FeatureGates: map[string]bool{},
		},
		InitConfiguration: &InitConfiguration{
			BootstrapTokens:  []BootstrapToken{},
			NodeRegistration: NodeRegistrationOptions{KubeletExtraArgs: map[string]string{}, IgnorePreflightErrors: []string{}},
			SkipPhases:       []string{},
		},
		JoinConfiguration: &JoinConfiguration{
			Discovery: Discovery{BootstrapToken: &BootstrapTokenDiscovery{CACertHashes: []string{}}},
			NodeRegistration: NodeRegistrationOptions{
				KubeletExtraArgs: map[string]string{}, IgnorePreflightErrors: []string{},
				// An explicit empty taint list means "no taints" and must survive.
				Taints: []corev1.Taint{},
			},
			SkipPhases: []string{},
		},
		Files:     []File{},
		NTP:       &NTP{Servers: []string{}},
		DiskSetup: &DiskSetup{Partitions: []Partition{}, Filesystems: []Filesystem{}},
	}
}

func TestConvertToDropsEmptyCollections(t *testing.T) {
	t.Run("KubeadmConfigTemplate", func(t *testing.T) {
		g := NewWithT(t)
		src := &KubeadmConfigTemplate{Spec: KubeadmConfigTemplateSpec{Template: KubeadmConfigTemplateResource{
			ObjectMeta: clusterv1beta1.ObjectMeta{Labels: map[string]string{}, Annotations: map[string]string{}},
			Spec:       emptyCollectionsKubeadmConfigSpec(),
		}}}
		dst := &bootstrapv1.KubeadmConfigTemplate{}
		g.Expect(src.ConvertTo(dst)).To(Succeed())
		got, err := json.Marshal(dst.Spec)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(string(got)).To(Equal(`{"template":{"spec":{"joinConfiguration":{"nodeRegistration":{"taints":[]}}}}}`))
	})
	t.Run("KubeadmConfig", func(t *testing.T) {
		g := NewWithT(t)
		src := &KubeadmConfig{Spec: emptyCollectionsKubeadmConfigSpec()}
		dst := &bootstrapv1.KubeadmConfig{}
		g.Expect(src.ConvertTo(dst)).To(Succeed())
		got, err := json.Marshal(dst.Spec)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(string(got)).To(Equal(`{"joinConfiguration":{"nodeRegistration":{"taints":[]}}}`))
	})
}
