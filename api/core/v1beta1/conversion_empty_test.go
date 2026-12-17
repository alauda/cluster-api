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

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

func TestConvertToDropsEmptyCollections(t *testing.T) {
	g := NewWithT(t)
	src := &MachineDeployment{Spec: MachineDeploymentSpec{
		Template: MachineTemplateSpec{ObjectMeta: ObjectMeta{Labels: map[string]string{}, Annotations: map[string]string{}}},
	}}
	dst := &clusterv1.MachineDeployment{}
	g.Expect(src.ConvertTo(dst)).To(Succeed())
	got, err := json.Marshal(dst.Spec.Template)
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(string(got)).ToNot(ContainSubstring(`"metadata":{}`))
}
