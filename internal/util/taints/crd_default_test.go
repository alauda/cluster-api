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

package taints

import (
	"os"
	"path/filepath"
	"testing"

	. "github.com/onsi/gomega"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"
)

// TestCRDMachineTaintPropagationDefault verifies that every MachineTaint in the generated CRDs
// defaults propagation to Always in all API versions, so that existing objects and manifests
// written without propagation keep working.
func TestCRDMachineTaintPropagationDefault(t *testing.T) {
	// Expected number of taints fields per CRD and version.
	expected := map[string]int{
		"../../../config/crd/bases/cluster.x-k8s.io_machines.yaml":                                                       1,
		"../../../config/crd/bases/cluster.x-k8s.io_machinesets.yaml":                                                    1,
		"../../../config/crd/bases/cluster.x-k8s.io_machinedeployments.yaml":                                             1,
		"../../../config/crd/bases/cluster.x-k8s.io_machinepools.yaml":                                                   1,
		"../../../config/crd/bases/cluster.x-k8s.io_clusters.yaml":                                                       3,
		"../../../config/crd/bases/cluster.x-k8s.io_clusterclasses.yaml":                                                 3,
		"../../../controlplane/kubeadm/config/crd/bases/controlplane.cluster.x-k8s.io_kubeadmcontrolplanes.yaml":         1,
		"../../../controlplane/kubeadm/config/crd/bases/controlplane.cluster.x-k8s.io_kubeadmcontrolplanetemplates.yaml": 1,
	}

	for file, expectedTaintsFields := range expected {
		t.Run(filepath.Base(file), func(t *testing.T) {
			g := NewWithT(t)

			data, err := os.ReadFile(file) //nolint:gosec // test only reads files from the repository.
			g.Expect(err).ToNot(HaveOccurred())
			crd := &apiextensionsv1.CustomResourceDefinition{}
			g.Expect(yaml.Unmarshal(data, crd)).To(Succeed())

			for _, version := range crd.Spec.Versions {
				if version.Name != "v1beta1" && version.Name != "v1beta2" {
					continue
				}
				g.Expect(version.Schema).ToNot(BeNil())

				var defaults []string
				collectTaintPropagationDefaults(version.Schema.OpenAPIV3Schema, &defaults)
				g.Expect(defaults).To(HaveLen(expectedTaintsFields), "version %s", version.Name)
				for _, d := range defaults {
					g.Expect(d).To(Equal(`"Always"`), "version %s", version.Name)
				}
			}
		})
	}
}

// collectTaintPropagationDefaults collects the default of propagation for every taints field in the schema.
func collectTaintPropagationDefaults(s *apiextensionsv1.JSONSchemaProps, defaults *[]string) {
	if s == nil {
		return
	}
	for name, prop := range s.Properties {
		if name == "taints" && prop.Items != nil && prop.Items.Schema != nil {
			if propagation, ok := prop.Items.Schema.Properties["propagation"]; ok {
				d := ""
				if propagation.Default != nil {
					d = string(propagation.Default.Raw)
				}
				*defaults = append(*defaults, d)
				continue
			}
		}
		collectTaintPropagationDefaults(&prop, defaults)
	}
	if s.Items != nil {
		collectTaintPropagationDefaults(s.Items.Schema, defaults)
	}
	if s.AdditionalProperties != nil {
		collectTaintPropagationDefaults(s.AdditionalProperties.Schema, defaults)
	}
}
