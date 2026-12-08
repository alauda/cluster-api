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
	corev1 "k8s.io/api/core/v1"
	utilfeature "k8s.io/component-base/featuregate/testing"
	"sigs.k8s.io/controller-runtime/pkg/client"

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/feature"
	"sigs.k8s.io/cluster-api/util/test/builder"
)

// TestMachineTaintPropagationDefault verifies that taints created without propagation
// are defaulted to Always by the CRD schema, so that existing manifests without the field keep working.
func TestMachineTaintPropagationDefault(t *testing.T) {
	utilfeature.SetFeatureGateDuringTest(t, feature.Gates, feature.MachineTaintPropagation, true)

	taintWithoutPropagation := clusterv1.MachineTaint{Key: "example.com/no-propagation", Value: "v", Effect: corev1.TaintEffectNoSchedule}
	taintOnInitialization := clusterv1.MachineTaint{Key: "example.com/on-initialization", Effect: corev1.TaintEffectNoExecute, Propagation: clusterv1.MachineTaintPropagationOnInitialization}

	t.Run("Machine", func(t *testing.T) {
		g := NewWithT(t)
		ns, err := env.CreateNamespace(ctx, "machine-taint-default")
		g.Expect(err).ToNot(HaveOccurred())

		infraMachine := builder.InfrastructureMachine(ns.Name, "infrastructure-machine1").Build()
		machine := builder.Machine(ns.Name, "m").
			WithClusterName("cluster1").
			WithBootstrapTemplate(builder.BootstrapTemplate(ns.Name, "bootstrap-template").Build()).
			WithInfrastructureMachine(infraMachine).
			WithTaints(taintWithoutPropagation, taintOnInitialization).
			Build()
		g.Expect(env.CreateAndWait(ctx, machine)).To(Succeed())

		got := &clusterv1.Machine{}
		g.Expect(env.Get(ctx, client.ObjectKeyFromObject(machine), got)).To(Succeed())
		g.Expect(got.Spec.Taints).To(ConsistOf(
			clusterv1.MachineTaint{Key: taintWithoutPropagation.Key, Value: "v", Effect: corev1.TaintEffectNoSchedule, Propagation: clusterv1.MachineTaintPropagationAlways},
			taintOnInitialization,
		))
	})

	t.Run("MachineDeployment", func(t *testing.T) {
		g := NewWithT(t)
		ns, err := env.CreateNamespace(ctx, "md-taint-default")
		g.Expect(err).ToNot(HaveOccurred())

		md := builder.MachineDeployment(ns.Name, "md").
			WithClusterName("cluster1").
			WithBootstrapTemplate(builder.BootstrapTemplate(ns.Name, "bootstrap-template").Build()).
			WithInfrastructureTemplate(builder.InfrastructureMachineTemplate(ns.Name, "infrastructure-template").Build()).
			WithTaints(taintWithoutPropagation).
			Build()
		g.Expect(env.CreateAndWait(ctx, md)).To(Succeed())

		got := &clusterv1.MachineDeployment{}
		g.Expect(env.Get(ctx, client.ObjectKeyFromObject(md), got)).To(Succeed())
		g.Expect(got.Spec.Template.Spec.Taints).To(ConsistOf(
			clusterv1.MachineTaint{Key: taintWithoutPropagation.Key, Value: "v", Effect: corev1.TaintEffectNoSchedule, Propagation: clusterv1.MachineTaintPropagationAlways},
		))
	})
}
