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

package test

import (
	"testing"

	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

// TestClusterWithoutReferences verifies that Clusters without controlPlaneRef, infrastructureRef and topology,
// as created by cluster-api-provider-alauda for imported clusters, can be created and updated.
func TestClusterWithoutReferences(t *testing.T) {
	g := NewWithT(t)
	ns, err := env.CreateNamespace(ctx, "cluster-without-refs")
	g.Expect(err).ToNot(HaveOccurred())

	cluster := &clusterv1.Cluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "imported",
			Namespace: ns.Name,
			Labels:    map[string]string{"capi.cpaas.io/imported": ""},
		},
		Spec: clusterv1.ClusterSpec{
			ControlPlaneEndpoint: clusterv1.APIEndpoint{Host: "10.0.0.1", Port: 6443},
		},
	}
	g.Expect(env.CreateAndWait(ctx, cluster)).To(Succeed())

	g.Expect(env.Get(ctx, client.ObjectKeyFromObject(cluster), cluster)).To(Succeed())
	cluster.Labels["foo"] = "bar"
	g.Expect(env.Update(ctx, cluster)).To(Succeed())
}
